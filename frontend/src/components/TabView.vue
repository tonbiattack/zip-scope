<script setup lang="ts">
// One tab: a small file browser with its own location, history and selection.
//
// The window shell (App.vue) owns the tab list and the window-wide chrome
// (settings panel, toast, drag-and-drop). Everything that belongs to a location
// lives here, so switching tabs never disturbs the other tabs' scans.
import { computed, nextTick, onBeforeUnmount, onMounted, ref, shallowRef, watch } from 'vue'
import AddressBar from './AddressBar.vue'
import CommandBar from './CommandBar.vue'
import FileList, { type ViewMode } from './FileList.vue'
import ImageViewer from './ImageViewer.vue'
import ArchiveMenu from './ArchiveMenu.vue'
import ArchiveListing from './ArchiveListing.vue'
import PromptDialog from './PromptDialog.vue'
import { backend, Priority } from '../lib/backend'
import type {
  ArchiveDetail,
  ArchiveListing as ArchiveListingData,
  ArchiveSummary,
  EntryInfo,
  OrganizeCapabilities,
  ScanResult,
  Settings,
} from '../lib/types'
import { formatDuration, statusLabel } from '../lib/format'
import { beginScan, scanState, subscribeScan } from '../lib/scanbus'

const props = defineProps<{
  settings: Settings
  initialTarget: string
  active: boolean
  organizeCaps: OrganizeCapabilities | null
}>()

const emit = defineEmits<{
  (e: 'patch-settings', patch: Partial<Settings>): void
  (e: 'notify', message: string): void
  (e: 'update:title', title: string): void
  (e: 'update:location', loc: { folder: string; archivePath: string | null; title: string }): void
  (e: 'open-settings'): void
}>()

// --- state ----------------------------------------------------------------

const archives = ref<ArchiveSummary[]>([])
const detail = shallowRef<ArchiveDetail | null>(null)
const detailLoading = ref(false)
const viewerIndex = ref<number | null>(null)
const scanning = ref(false)
const scanInfo = ref<ScanResult | null>(null)
const skips = ref<string[]>([])
const menu = ref<{ archive: ArchiveSummary; x: number; y: number } | null>(null)

// Read-only file list for archives that contain few or no images. It is opened
// automatically when an archive has no images so ZipScope remains usable as a
// ZIP viewer even when it is the default handler for .zip.
const listing = shallowRef<ArchiveListingData | null>(null)
const listingOpen = ref(false)
const listingDismissed = ref(false)

// Navigation: the current folder, and the chain of archives we are inside.
// chain[0] is the archive on disk; later entries are archives nested in it.
const currentFolder = ref('')
const chain = ref<ArchiveSummary[]>([])
const openArchive = computed<ArchiveSummary | null>(
  () => chain.value[chain.value.length - 1] ?? null,
)
const nested = computed(() => chain.value.length > 1)
const selectedKeys = ref<string[]>([])

// History stacks hold the location, not the selection.
interface Location {
  folder: string
  archivePath?: string | null
  /** Archive chain to restore; null means the folder itself. */
  chain?: ArchiveSummary[] | null
}
const history = ref<Location[]>([])
const historyIndex = ref(-1)

// Organize state.
type DialogKind = 'rename' | 'move' | 'delete'
const dialog = ref<{ kind: DialogKind; archive: ArchiveSummary } | null>(null)

const listRef = ref<InstanceType<typeof FileList> | null>(null)

// The generation number of this tab's scan. Events for other generations are
// other tabs' scans and are ignored.
const myGen = ref(0)
// scanFolder is the folder this tab has already scanned; activation uses it to
// avoid rescanning a tab whose data is still current.
const scanFolder = ref('')

let initialized = false
let pendingInit = false
let pendingRestore = false
let stopScan: (() => void) | null = null

function notify(msg: string) {
  emit('notify', msg)
}

function patchSettings(patch: Partial<Settings>) {
  emit('patch-settings', patch)
}

// --- derived --------------------------------------------------------------

const sortMode = computed(() => props.settings.sortMode ?? 'name')
const sortDesc = computed(() => props.settings.sortDesc ?? false)
const search = computed(() => props.settings.search ?? '')
const viewMode = computed<ViewMode>(() => props.settings.viewMode ?? 'details')
const iconSize = computed(() => props.settings.iconSize ?? 128)

const insideArchive = computed(() => openArchive.value != null)
const entries = computed<EntryInfo[]>(() => detail.value?.entries ?? [])
const imageEntries = computed<EntryInfo[]>(() => entries.value.filter((e) => e.kind !== 'archive'))
const nestedCount = computed(() => entries.value.length - imageEntries.value.length)

const currentPath = computed(() =>
  openArchive.value ? openArchive.value.path : currentFolder.value,
)

// The selected archive, when exactly one archive is selected in a folder.
const selectedArchive = computed<ArchiveSummary | null>(() => {
  if (insideArchive.value) return openArchive.value
  if (selectedKeys.value.length !== 1) return null
  const key = selectedKeys.value[0]
  if (!key.startsWith('a:')) return null
  return archives.value.find((a) => `a:${a.id || a.path}` === key) ?? null
})

const canBack = computed(() => historyIndex.value > 0)
const canForward = computed(() => historyIndex.value < history.value.length - 1)
const canUp = computed(() => insideArchive.value || parentOf(currentFolder.value) !== '')

// The tab label: the archive name while inside one, otherwise the folder name.
const title = computed(() => openArchive.value?.name || basename(currentFolder.value) || 'ZipScope')

watch(title, (v) => emit('update:title', v), { immediate: true })
watch(
  [currentFolder, () => openArchive.value?.path],
  () =>
    emit('update:location', {
      folder: currentFolder.value,
      archivePath: openArchive.value?.path ?? null,
      title: title.value,
    }),
  { immediate: true },
)

// --- file list (read-only listing of every entry) -------------------------

async function showListing() {
  const arc = openArchive.value
  if (!arc) return
  try {
    listing.value = await backend.getArchiveListing(arc.id)
    listingOpen.value = true
  } catch (e) {
    notify(`一覧を読み込めませんでした: ${String(e)}`)
  }
}

function closeListing() {
  listingOpen.value = false
  listingDismissed.value = true
}

function openArchiveInExplorer() {
  const arc = openArchive.value
  if (!arc) return
  void backend.openArchiveInExplorer(arc.id).catch((e) => notify(String(e)))
}

// Follow the archive: a new location starts with the list closed and the
// automatic "no images" behaviour enabled again.
watch(currentPath, () => {
  listingOpen.value = false
  listing.value = null
  listingDismissed.value = false
})

// An archive with no images opens the file list instead of a dead end. This is
// what keeps non-image ZIPs usable when ZipScope is the default handler.
watch(
  () => [insideArchive.value, detailLoading.value, detail.value?.status] as const,
  () => {
    if (!insideArchive.value || detailLoading.value) return
    if (detail.value?.status !== 'empty') return
    if (listingDismissed.value || listingOpen.value) return
    void showListing()
  },
)

// --- path helpers ---------------------------------------------------------

function basename(path: string): string {
  if (!path) return ''
  const trimmed = path.replace(/[\\/]+$/, '')
  const idx = Math.max(trimmed.lastIndexOf('\\'), trimmed.lastIndexOf('/'))
  return idx >= 0 ? trimmed.slice(idx + 1) : trimmed
}

function parentOf(path: string): string {
  if (!path) return ''
  const trimmed = path.replace(/[\\/]+$/, '')
  const idx = Math.max(trimmed.lastIndexOf('\\'), trimmed.lastIndexOf('/'))
  if (idx <= 0) return ''
  const parent = trimmed.slice(0, idx)
  // "C:" alone is the drive root; keep the trailing separator.
  return parent.endsWith(':') ? parent + '\\' : parent
}

// --- navigation -----------------------------------------------------------

// pushLocation records a new location in the history, dropping any forward
// entries the way a browser does.
function sameChain(a: ArchiveSummary[] | null | undefined, b: ArchiveSummary[] | null | undefined) {
  const left = a ?? []
  const right = b ?? []
  if (left.length !== right.length) return false
  return left.every((x, i) => x.id === right[i].id && x.path === right[i].path)
}

function pushLocation(loc: Location) {
  const cur = history.value[historyIndex.value]
  if (
    cur &&
    cur.folder === loc.folder &&
    sameChain(cur.chain, loc.chain) &&
    (cur.archivePath ?? null) === (loc.archivePath ?? null)
  ) {
    return
  }
  history.value = history.value.slice(0, historyIndex.value + 1)
  history.value.push(loc)
  historyIndex.value = history.value.length - 1
}

// pendingArchivePath is set when a location names an archive that the scan has
// not reported yet. The scan:file handler consumes it as soon as the archive
// appears, which is what makes "open this ZIP from Explorer" work even though
// the folder has to be scanned first.
const pendingArchivePath = ref<string | null>(null)

async function applyLocation(loc: Location, record = true) {
  if (record) pushLocation(loc)
  selectedKeys.value = []
  viewerIndex.value = null

  // Restoring a history entry that was inside (possibly nested) archives.
  if (loc.chain && loc.chain.length > 0) {
    pendingArchivePath.value = null
    currentFolder.value = loc.folder
    chain.value = [...loc.chain]
    await loadArchive(chain.value[chain.value.length - 1], false)
    return
  }

  if (loc.archivePath) {
    let found = archives.value.find((a) => a.path === loc.archivePath)
    if (!found) {
      // Indexing the archive directly means the tab does not have to wait for
      // the folder scan, and it works even if another tab cancels that scan.
      try {
        const sum = await backend.indexArchive(loc.archivePath)
        if (sum && sum.id !== 0) {
          upsertArchive(sum)
          found = sum
        }
      } catch {
        // Fall through to the scan-and-wait path.
      }
    }
    if (found) {
      pendingArchivePath.value = null
      currentFolder.value = loc.folder
      await enterArchive(found, false)
      return
    }
    // The archive is not in the list yet (a fresh scan); remember it and let
    // the scan:file handler open it when it arrives.
    pendingArchivePath.value = loc.archivePath
    chain.value = []
    detail.value = null
    currentFolder.value = loc.folder
    if (loc.folder) await startScan(loc.folder, false)
    return
  }

  pendingArchivePath.value = null
  chain.value = []
  detail.value = null
  currentFolder.value = loc.folder
  if (loc.folder) await startScan(loc.folder, false)
}

async function goBack() {
  if (!canBack.value) return
  historyIndex.value--
  await applyLocation(history.value[historyIndex.value], false)
}

async function goForward() {
  if (!canForward.value) return
  historyIndex.value++
  await applyLocation(history.value[historyIndex.value], false)
}

async function goUp() {
  if (nested.value) {
    const next = chain.value.slice(0, -1)
    chain.value = next
    pushLocation({ folder: currentFolder.value, chain: [...next] })
    await loadArchive(next[next.length - 1], false)
    return
  }
  if (insideArchive.value) {
    await applyLocation({ folder: currentFolder.value, archivePath: null })
    return
  }
  const parent = parentOf(currentFolder.value)
  if (parent) await applyLocation({ folder: parent, archivePath: null })
}

// jumpToLevel restores a shallower level from the breadcrumb.
async function jumpToLevel(index: number) {
  if (index < 0 || index >= chain.value.length - 1) return
  const next = chain.value.slice(0, index + 1)
  chain.value = next
  pushLocation({ folder: currentFolder.value, chain: [...next] })
  await loadArchive(next[next.length - 1], false)
}

async function navigateTo(path: string) {
  await applyLocation({ folder: path, archivePath: null })
}

async function refresh() {
  if (insideArchive.value && openArchive.value) {
    const arc = openArchive.value
    if (nested.value) {
      await loadArchive(arc, false)
      return
    }
    await enterArchive(arc, true)
    return
  }
  if (currentFolder.value) await startScan(currentFolder.value, true)
}

// --- scanning -------------------------------------------------------------

async function startScan(root: string, keepSelection = false) {
  if (!root) return
  if (!keepSelection) {
    archives.value = []
    skips.value = []
  }
  scanning.value = true
  scanInfo.value = null
  scanFolder.value = root
  try {
    const gen = await backend.startScan(root)
    myGen.value = gen
    beginScan(root, gen)
    patchSettings({ root })
  } catch (err) {
    scanning.value = false
    notify(`走査を開始できません: ${String(err)}`)
  }
}

async function pickFolder() {
  try {
    const dir = await backend.pickFolder()
    if (dir) await applyLocation({ folder: dir, archivePath: null })
  } catch (err) {
    notify(`フォルダを選択できません: ${String(err)}`)
  }
}

async function cancelScan() {
  await backend.cancelScan()
}

function upsertArchive(summary: ArchiveSummary) {
  const idx = archives.value.findIndex((a) => a.path === summary.path)
  if (idx >= 0) archives.value[idx] = summary
  else archives.value.push(summary)
}

// --- entering an archive --------------------------------------------------

async function enterArchive(summary: ArchiveSummary, record = true) {
  if (summary.id === 0) {
    notify(`この ZIP は開けません: ${summary.error ?? summary.status}`)
    return
  }
  chain.value = [summary]
  await finishEnter(summary, record)
}

// enterNested descends into an archive stored inside the current one. The
// backend keeps the inner archive in memory and hands back a negative id.
async function enterNested(summary: ArchiveSummary) {
  chain.value = [...chain.value, summary]
  await finishEnter(summary, true)
}

async function finishEnter(summary: ArchiveSummary, record: boolean) {
  if (record) {
    pushLocation({ folder: currentFolder.value, chain: [...chain.value] })
  }
  await loadArchive(summary, true)
}

async function loadArchive(summary: ArchiveSummary, restoreSaved: boolean) {
  detailLoading.value = true
  await backend.bumpSelection()
  try {
    const d = await backend.getArchiveEntries(summary.id)
    detail.value = d
    // Restore the saved image when this is the archive the user left off in.
    const saved = props.settings
    if (
      restoreSaved &&
      chain.value.length === 1 &&
      saved &&
      saved.selectedArchive === summary.path &&
      d.entries.length > 0
    ) {
      const found = d.entries.find((e) => e.ordinal === saved.selectedEntry)
      selectedKeys.value = [`e:${found ? found.ordinal : d.entries[0].ordinal}`]
    } else if (d.entries.length > 0) {
      selectedKeys.value = [`e:${d.entries[0].ordinal}`]
    }
    await nextTick()
    listRef.value?.measure()
    void backend.warmArchive(summary.id, 24, iconSize.value)
    if (props.active) patchSettings({ selectedArchive: chain.value[0]?.path })
  } catch (err) {
    detail.value = {
      id: summary.id,
      path: summary.path,
      name: summary.name,
      status: 'error',
      error: String(err),
      entries: [],
    }
    notify(`ZIP を開けません: ${String(err)}`)
  } finally {
    detailLoading.value = false
  }
}

// --- selection and opening ------------------------------------------------

function onSelect(keys: string[], anchor: string) {
  selectedKeys.value = keys
  if (insideArchive.value && keys.length === 1 && keys[0].startsWith('e:')) {
    const ord = Number(keys[0].slice(2))
    const entry = entries.value.find((e) => e.ordinal === ord)
    if (!entry || entry.kind === 'archive') return
    patchSettings({ selectedEntry: ord })
    void backend.bumpSelection()
    const id = openArchive.value?.id ?? 0
    void backend.prefetchImage(id, ord, iconSize.value, Priority.Selected)
    const idx = imageEntries.value.indexOf(entry)
    const ahead = props.settings.prefetchAhead ?? 2
    for (let d = 1; d <= ahead; d++) {
      for (const j of [idx - d, idx + d]) {
        const e = imageEntries.value[j]
        if (!e) continue
        void backend.prefetchImage(id, e.ordinal, iconSize.value, Priority.Neighbour)
      }
    }
  }
  void anchor
}

async function onOpen(key: string) {
  if (key.startsWith('a:')) {
    const arc = archives.value.find((a) => `a:${a.id || a.path}` === key)
    if (arc) await enterArchive(arc)
    return
  }
  if (key.startsWith('e:')) {
    const ord = Number(key.slice(2))
    const entry = entries.value.find((e) => e.ordinal === ord)
    if (!entry) return
    if (entry.kind === 'archive') {
      await openNested(ord)
      return
    }
    const idx = imageEntries.value.indexOf(entry)
    if (idx >= 0) openViewer(idx)
  }
}

// openNested asks the backend to open the archive stored at ordinal and shows
// its contents as the next level.
async function openNested(ordinal: number) {
  const id = openArchive.value?.id
  if (id == null) return
  try {
    const sum = await backend.enterNested(id, ordinal)
    if (!sum || sum.id === 0) {
      notify(`この ZIP は開けません: ${sum?.error ?? '不明なエラー'}`)
      return
    }
    await enterNested(sum)
  } catch (err) {
    notify(`入れ子の ZIP を開けません: ${String(err)}`)
  }
}

function openViewer(index: number) {
  const e = imageEntries.value[index]
  if (!e) return
  viewerIndex.value = index
  selectedKeys.value = [`e:${e.ordinal}`]
  patchSettings({ selectedEntry: e.ordinal })
  void backend.prefetchFull(openArchive.value?.id ?? 0, e.ordinal, Priority.Selected)
}

function closeViewer() {
  viewerIndex.value = null
}

function navigateViewer(index: number) {
  const e = imageEntries.value[index]
  if (!e) return
  viewerIndex.value = index
  selectedKeys.value = [`e:${e.ordinal}`]
  patchSettings({ selectedEntry: e.ordinal })
  const id = openArchive.value?.id ?? 0
  void backend.prefetchFull(id, e.ordinal, Priority.Selected)
  const ahead = props.settings.prefetchAhead ?? 2
  for (let d = 1; d <= ahead; d++) {
    for (const j of [index - d, index + d]) {
      const n = imageEntries.value[j]
      if (!n) continue
      void backend.prefetchFull(id, n.ordinal, Priority.Neighbour)
    }
  }
}

// Ctrl+Left/Right moves between archives while the viewer is open.
async function navigateArchive(delta: number) {
  const list = sortedArchives.value
  const cur = list.findIndex((a) => a.path === openArchive.value?.path)
  if (cur < 0) return
  const next = cur + delta
  if (next < 0 || next >= list.length) return
  await enterArchive(list[next], false)
  if (imageEntries.value.length > 0) {
    viewerIndex.value = 0
    selectedKeys.value = [`e:${imageEntries.value[0].ordinal}`]
  }
}

const sortedArchives = computed(() => {
  const q = search.value.trim().toLowerCase()
  let list = archives.value
  if (q) list = list.filter((a) => a.name.toLowerCase().includes(q))
  const sorted = [...list]
  const dir = sortDesc.value ? -1 : 1
  sorted.sort((a, b) => {
    if (sortMode.value === 'mtime' && a.modTime !== b.modTime) return (a.modTime - b.modTime) * dir
    if (sortMode.value === 'size' && a.size !== b.size) return (a.size - b.size) * dir
    return a.name.localeCompare(b.name, 'ja', { numeric: true }) * dir
  })
  return sorted
})

// --- organize -------------------------------------------------------------

function openMenu(key: string, x: number, y: number) {
  const arc = archives.value.find((a) => `a:${a.id || a.path}` === key)
  if (!arc) return
  menu.value = { archive: arc, x, y }
}

function startDialog(kind: DialogKind) {
  const target = menu.value?.archive ?? selectedArchive.value
  if (!target) return
  dialog.value = { kind, archive: target }
  menu.value = null
}

async function confirmDialog(value: string) {
  const d = dialog.value
  if (!d) return
  dialog.value = null
  const { archive, kind } = d
  try {
    if (kind === 'rename') {
      const res = await backend.renameArchive(archive.id, value)
      notify(`名前を変更しました: ${res.destination ?? value}`)
      await rescanAfterOrganize(archive.path, res.destination ?? archive.path)
    } else if (kind === 'move') {
      const dir = await backend.pickFolder()
      if (!dir) return
      const res = await backend.moveArchive(archive.id, dir)
      notify(`移動しました: ${res.destination ?? dir}`)
      await rescanAfterOrganize(archive.path, res.destination ?? archive.path)
    } else if (kind === 'delete') {
      await backend.deleteToRecycleBin(archive.id)
      notify(`ごみ箱へ移動しました: ${archive.name}`)
      removeArchive(archive.path)
    }
  } catch (err) {
    notify(`操作に失敗しました: ${String(err)}`)
  }
}

function removeArchive(path: string) {
  const before = archives.value.length
  archives.value = archives.value.filter((a) => a.path !== path)
  if (scanInfo.value && archives.value.length < before) {
    scanInfo.value = { ...scanInfo.value, files: Math.max(0, scanInfo.value.files - 1) }
  }
  if (openArchive.value?.path === path) {
    chain.value = []
    detail.value = null
    selectedKeys.value = []
    viewerIndex.value = null
  }
}

async function rescanAfterOrganize(oldPath: string, newPath: string) {
  const wasOpen = openArchive.value?.path === oldPath
  try {
    const sum = await backend.refreshArchive(newPath)
    archives.value = archives.value.filter((a) => a.path !== oldPath && a.path !== newPath)
    archives.value.push(sum)
    if (wasOpen) {
      await enterArchive(sum, false)
    }
  } catch (err) {
    removeArchive(oldPath)
    notify(`再読み込みに失敗しました: ${String(err)}`)
  }
}

// --- keyboard -------------------------------------------------------------

function onKeydown(e: KeyboardEvent) {
  if (!props.active) return
  if (viewerIndex.value != null) return // the viewer owns the keyboard
  const target = e.target as HTMLElement | null
  const typing = target && (target.tagName === 'INPUT' || target.tagName === 'TEXTAREA')

  if ((e.ctrlKey || e.metaKey) && e.key.toLowerCase() === 'o') {
    e.preventDefault()
    void pickFolder()
    return
  }
  if (typing) return

  if (e.altKey && e.key === 'ArrowLeft') {
    e.preventDefault()
    void goBack()
    return
  }
  if (e.altKey && e.key === 'ArrowRight') {
    e.preventDefault()
    void goForward()
    return
  }
  if (e.altKey && e.key === 'ArrowUp') {
    e.preventDefault()
    void goUp()
    return
  }
  if (e.key === 'Backspace') {
    e.preventDefault()
    void goUp()
    return
  }
  if (e.key === 'F5') {
    e.preventDefault()
    void refresh()
    return
  }
  if (e.key === 'Enter' && selectedKeys.value.length === 1) {
    e.preventDefault()
    void onOpen(selectedKeys.value[0])
    return
  }
  if (e.key === 'ArrowDown' || e.key === 'ArrowUp') {
    e.preventDefault()
    moveSelection(e.key === 'ArrowDown' ? 1 : -1)
  }
}

// moveSelection walks the visible list, which is what the arrow keys do in
// Explorer's details view.
function moveSelection(delta: number) {
  const list = insideArchive.value
    ? entries.value.map((e) => `e:${e.ordinal}`)
    : sortedArchives.value.map((a) => `a:${a.id || a.path}`)
  if (list.length === 0) return
  const cur = selectedKeys.value.length === 1 ? list.indexOf(selectedKeys.value[0]) : -1
  const next = Math.min(list.length - 1, Math.max(0, cur + delta))
  selectedKeys.value = [list[next]]
  if (insideArchive.value) {
    const ord = Number(list[next].slice(2))
    patchSettings({ selectedEntry: ord })
  }
}

// --- lifecycle ------------------------------------------------------------

onMounted(async () => {
  if (!backend.available()) {
    notify('バックエンドに接続できません')
    return
  }

  stopScan = subscribeScan({
    onStart(e) {
      // If the event beats the StartScan response, adopt its generation so the
      // files that follow are not dropped.
      if (e.gen != null && myGen.value === 0 && e.root === currentFolder.value) myGen.value = e.gen
      if (e.gen != null && myGen.value !== 0 && e.gen !== myGen.value) return
      scanning.value = true
    },
    onFile(e) {
      if (e.gen != null && myGen.value !== 0 && e.gen !== myGen.value) return
      upsertArchive(e.archive)
      // A location that named this archive can now be completed.
      if (pendingArchivePath.value && e.archive.path === pendingArchivePath.value) {
        const target = e.archive
        pendingArchivePath.value = null
        void enterArchive(target, false)
      }
    },
    onSkip(e) {
      if (e.gen != null && myGen.value !== 0 && e.gen !== myGen.value) return
      if (skips.value.length < 200) skips.value.push(`${e.path}: ${e.err}`)
    },
    onDone(e) {
      if (e.gen != null && myGen.value !== 0 && e.gen !== myGen.value) return
      scanning.value = false
      scanInfo.value = e.result
      if (e.error) notify(`走査エラー: ${e.error}`)
      else if (e.result.cancelled) notify('走査を中止しました')
      else notify(`${e.result.files} 件の ZIP を ${formatDuration(e.result.durationMs)} で検出しました`)

      // The archive may be missing or unreadable: do not leave the tab waiting
      // on a pending path forever.
      if (pendingArchivePath.value) {
        const target = pendingArchivePath.value
        pendingArchivePath.value = null
        const found = archives.value.find((a) => a.path === target)
        if (found) void enterArchive(found, false)
        else notify(`ZIP が見つかりません: ${target}`)
      }
      if (props.active) void restoreSelection()
      else pendingRestore = true
    },
  })

  window.addEventListener('keydown', onKeydown)

  if (props.active) await init()
  else pendingInit = true
})

onBeforeUnmount(() => {
  stopScan?.()
  window.removeEventListener('keydown', onKeydown)
})

// init loads the location this tab was created for: an archive, a folder, or
// the restored session.
async function init() {
  if (initialized) return
  initialized = true
  const target = props.initialTarget.trim()
  if (target) {
    await openTarget(target)
    return
  }
  if (props.settings.root) await applyLocation({ folder: props.settings.root, archivePath: null })
}

// openTarget opens a path that came from Explorer, a drop, or an existing
// command line argument.
async function openTarget(path: string) {
  const p = path.trim()
  if (!p) return
  if (/\.(zip|cbz)$/i.test(p)) {
    const dir = parentOf(p)
    try {
      const sum = await backend.indexArchive(p)
      if (sum && sum.id !== 0) {
        upsertArchive(sum)
        currentFolder.value = dir
        pushLocation({ folder: dir, archivePath: p })
        await enterArchive(sum, false)
        if (props.active) patchSettings({ root: dir })
        // Keep the folder list live in the background. The archive stays open
        // even if this scan is cancelled by another tab.
        if (dir) void startScan(dir, true)
        return
      }
    } catch {
      // Fall back to the scan, which reports the reason.
    }
    await applyLocation({ folder: dir, archivePath: p })
    return
  }
  await applyLocation({ folder: p, archivePath: null })
}

// Activation: a tab that was created in the background has not loaded anything
// yet. A tab that is already loaded only needs a re-measure, and a rescan when
// another tab has since replaced the global scan and this tab has no data.
async function onActivate() {
  if (pendingInit) {
    pendingInit = false
    await init()
    return
  }
  await nextTick()
  listRef.value?.measure()
  if (!insideArchive.value && !scanning.value) {
    const folder = currentFolder.value || props.settings.root
    const st = scanState()
    if (folder && archives.value.length === 0 && (st.root !== folder || st.gen !== myGen.value)) {
      if (scanFolder.value !== folder) await startScan(folder, false)
    }
  }
  if (pendingRestore) {
    pendingRestore = false
    await restoreSelection()
  }
}

watch(
  () => props.active,
  (active) => {
    if (active) void onActivate()
  },
)

// After a scan finishes, reopen the archive the user was in.
async function restoreSelection() {
  const s = props.settings
  if (!s?.selectedArchive || openArchive.value) return
  const target = archives.value.find((a) => a.path === s.selectedArchive)
  if (target) {
    await enterArchive(target, false)
  }
}

const viewerEntry = computed(() =>
  viewerIndex.value != null ? imageEntries.value[viewerIndex.value] : null,
)
</script>

<template>
  <div class="tabview">
    <AddressBar
      :path="currentFolder"
      :inside-archive="insideArchive"
      :archive-chain="chain"
      :can-back="canBack"
      :can-forward="canForward"
      :can-up="canUp"
      :scanning="scanning"
      @back="goBack"
      @forward="goForward"
      @up="goUp"
      @refresh="refresh"
      @navigate="navigateTo"
      @navigate-archive="jumpToLevel"
      @pick-folder="pickFolder"
    />

    <CommandBar
      :inside-archive="insideArchive"
      :has-selection="selectedKeys.length > 0"
      :selection-count="selectedKeys.length"
      :view-mode="viewMode"
      :icon-size="iconSize"
      :scanning="scanning"
      :can-recycle="organizeCaps?.recycleBin ?? false"
      @pick-folder="pickFolder"
      @open="selectedKeys.length === 1 && onOpen(selectedKeys[0])"
      @reveal="selectedArchive && backend.reveal(selectedArchive.path)"
      @rename="startDialog('rename')"
      @move="startDialog('move')"
      @delete="startDialog('delete')"
      @cancel-scan="cancelScan"
      @update:view-mode="(v) => patchSettings({ viewMode: v })"
      @update:icon-size="(v) => patchSettings({ iconSize: v })"
      @settings="emit('open-settings')"
    />

    <ArchiveListing
      v-if="listingOpen && listing"
      :listing="listing"
      :can-open-explorer="!listing.nested"
      @close="closeListing"
      @open-explorer="openArchiveInExplorer"
      @reveal="selectedArchive && backend.reveal(selectedArchive.path)"
    />

    <FileList
      v-else
      ref="listRef"
      :archives="sortedArchives"
      :entries="entries"
      :inside-archive="insideArchive"
      :archive-id="openArchive?.id ?? null"
      :location-key="currentPath"
      :view-mode="viewMode"
      :icon-size="iconSize"
      :sort-mode="sortMode"
      :sort-desc="sortDesc"
      :search="search"
      :loading="detailLoading"
      :status="detail?.status ?? 'ok'"
      :error="detail?.error"
      :selected="selectedKeys"
      @select="onSelect"
      @open="onOpen"
      @context-menu="openMenu"
      @update:sort-mode="(v) => patchSettings({ sortMode: v })"
      @update:sort-desc="(v) => patchSettings({ sortDesc: v })"
      @update:view-mode="(v) => patchSettings({ viewMode: v })"
      @update:icon-size="(v) => patchSettings({ iconSize: v })"
      @prefetch="(ord) => backend.prefetchImage(openArchive?.id ?? 0, ord, iconSize, Priority.Visible)"
    />

    <footer class="statusbar">
      <span v-if="scanning" class="pulse">走査中…</span>
      <span v-else-if="insideArchive">
        {{ imageEntries.length }} 枚
        <template v-if="nestedCount > 0"> · ZIP {{ nestedCount }}</template>
        <template v-if="detail?.status !== 'ok'"> · {{ statusLabel(detail?.status ?? '') }}</template>
      </span>
      <span v-else-if="scanInfo">
        {{ scanInfo.files }} ZIP / {{ scanInfo.dirs }} フォルダ
        <template v-if="scanInfo.skipped"> · スキップ {{ scanInfo.skipped }}</template>
        · {{ formatDuration(scanInfo.durationMs) }}
      </span>
      <span v-else>準備完了</span>
      <span class="spacer" />
      <input
        class="search"
        type="search"
        :placeholder="insideArchive ? '画像を検索' : 'ZIP を検索'"
        :value="search"
        @input="patchSettings({ search: ($event.target as HTMLInputElement).value })"
      />
    </footer>

    <ImageViewer
      v-if="viewerIndex != null && openArchive && viewerEntry"
      :archive-id="openArchive.id"
      :archive-name="openArchive.name"
      :entries="imageEntries"
      :index="viewerIndex"
      @close="closeViewer"
      @navigate="navigateViewer"
      @navigate-archive="navigateArchive"
    />

    <ArchiveMenu
      v-if="menu"
      :x="menu.x"
      :y="menu.y"
      :archive-name="menu.archive.name"
      :can-recycle="organizeCaps?.recycleBin ?? false"
      @close="menu = null"
      @reveal="backend.reveal(menu.archive.path)"
      @rename="startDialog('rename')"
      @move="startDialog('move')"
      @delete="startDialog('delete')"
    />

    <PromptDialog
      v-if="dialog && dialog.kind === 'rename'"
      title="名前を変更"
      :message="`${dialog.archive.name} の新しい名前を入力してください。`"
      :value="dialog.archive.name"
      prompt
      placeholder="新しいファイル名"
      confirm-label="変更"
      @confirm="confirmDialog"
      @cancel="dialog = null"
    />

    <PromptDialog
      v-if="dialog && dialog.kind === 'move'"
      title="別のフォルダへ移動"
      :message="`${dialog.archive.name} を移動します。移動先のフォルダを選択してください。`"
      confirm-label="フォルダを選択"
      @confirm="confirmDialog"
      @cancel="dialog = null"
    />

    <PromptDialog
      v-if="dialog && dialog.kind === 'delete'"
      title="ごみ箱へ移動"
      :message="`${dialog.archive.name} をごみ箱へ移動します。あとから復元できます。`"
      confirm-label="ごみ箱へ移動"
      danger
      @confirm="confirmDialog"
      @cancel="dialog = null"
    />

  </div>
</template>

<style scoped>
.tabview {
  display: flex;
  flex-direction: column;
  height: 100%;
  min-height: 0;
  overflow: hidden;
}
.statusbar {
  display: flex;
  align-items: center;
  gap: 10px;
  padding: 3px 10px;
  border-top: 1px solid var(--border);
  background: var(--panel);
  font-size: 11px;
  color: var(--fg-dim);
  min-height: 28px;
  flex: 0 0 auto;
}
.spacer {
  flex: 1;
}
.pulse {
  color: var(--accent);
}
.search {
  width: 200px;
  padding: 3px 8px;
  border-radius: 5px;
  border: 1px solid var(--border);
  background: var(--bg);
  color: var(--fg);
  font-size: 11px;
}
</style>
