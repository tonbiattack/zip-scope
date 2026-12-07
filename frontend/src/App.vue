<script setup lang="ts">
// The window shell. It owns the tab list and the window-wide chrome (settings,
// toast, drag-and-drop). Each tab is a TabView with its own location, history
// and selection, so opening another ZIP from Explorer adds a tab instead of a
// second window.
import { computed, onBeforeUnmount, onMounted, ref } from 'vue'
import TabStrip from './components/TabStrip.vue'
import TabView from './components/TabView.vue'
import SettingsPanel from './components/SettingsPanel.vue'
import { backend } from './lib/backend'
import type { CacheStats, OrganizeCapabilities, PrefetchStats, Settings } from './lib/types'

interface TabState {
  id: number
  // The path this tab should open first (an archive, a folder, or empty for the
  // restored session).
  initialTarget: string
  title: string
  folder: string
  archivePath: string | null
}

const tabs = ref<TabState[]>([])
const activeId = ref(0)
const settings = ref<Settings | null>(null)
const showSettings = ref(false)
const cacheStats = ref<CacheStats | null>(null)
const prefetchStats = ref<PrefetchStats | null>(null)
const organizeCaps = ref<OrganizeCapabilities | null>(null)
const toast = ref('')
const dragging = ref(false)

let nextTabId = 1
let toastTimer = 0
let saveTimer = 0
let statsTimer = 0
let initialized = false

const activeTab = computed(() => tabs.value.find((t) => t.id === activeId.value) ?? null)

// --- tabs ----------------------------------------------------------------

function newTab(target = '', title = ''): TabState {
  const tab: TabState = {
    id: nextTabId++,
    initialTarget: target,
    title: title || '新しいタブ',
    folder: '',
    archivePath: null,
  }
  tabs.value.push(tab)
  activate(tab.id)
  return tab
}

function activate(id: number) {
  const tab = tabs.value.find((t) => t.id === id)
  if (!tab) return
  activeId.value = id
  updateWindowTitle()
  if (tab.folder || tab.archivePath) {
    patchSettings({ root: tab.folder || settings.value?.root, selectedArchive: tab.archivePath ?? undefined })
  }
}

function closeTab(id: number) {
  const idx = tabs.value.findIndex((t) => t.id === id)
  if (idx < 0) return
  const closingActive = activeId.value === id
  tabs.value.splice(idx, 1)
  if (tabs.value.length === 0) {
    newTab('')
    return
  }
  if (closingActive) {
    const next = tabs.value[Math.min(idx, tabs.value.length - 1)]
    activate(next.id)
  }
}

// openInTab reuses a tab that already shows the same folder or archive, so
// Explorer's "ZipScopeで開く" does not pile up duplicate tabs.
function openInTab(path: string) {
  const p = (path ?? '').trim()
  if (!p) {
    newTab('')
    return
  }
  const isArchive = /\.(zip|cbz)$/i.test(p)
  const key = p.toLowerCase()
  const existing = tabs.value.find((t) => {
    if (isArchive) return (t.archivePath ?? '').toLowerCase() === key
    return (t.folder ?? '').toLowerCase() === key && !t.archivePath
  })
  if (existing) {
    activate(existing.id)
    return
  }
  newTab(p, isArchive ? p.replace(/^.*[\\/]/, '') : p.replace(/^.*[\\/]/, ''))
}

function onTabTitle(id: number, title: string) {
  const tab = tabs.value.find((t) => t.id === id)
  if (!tab) return
  tab.title = title || 'ZipScope'
  if (id === activeId.value) updateWindowTitle()
}

function onTabLocation(id: number, loc: { folder: string; archivePath: string | null; title: string }) {
  const tab = tabs.value.find((t) => t.id === id)
  if (!tab) return
  tab.folder = loc.folder
  tab.archivePath = loc.archivePath
  if (loc.title) tab.title = loc.title
  if (id === activeId.value) {
    updateWindowTitle()
    patchSettings({ root: loc.folder || settings.value?.root, selectedArchive: loc.archivePath ?? undefined })
  }
}

function updateWindowTitle() {
  const name = activeTab.value?.title
  document.title = name && name !== 'ZipScope' ? `${name} — ZipScope` : 'ZipScope'
  window.runtime?.WindowSetTitle?.(document.title)
}

// --- settings ------------------------------------------------------------

// patchSettings merges a change, keeps the window wide setting for the closed
// tab, and saves with a short debounce so slider drags do not write per pixel.
function patchSettings(patch: Partial<Settings>) {
  if (!settings.value) return
  settings.value = { ...settings.value, ...patch }
  window.clearTimeout(saveTimer)
  saveTimer = window.setTimeout(saveSettings, 250)
}

async function saveSettings() {
  if (!settings.value) return
  try {
    await backend.updateSettings(settings.value)
  } catch (err) {
    notify(`設定を保存できません: ${String(err)}`)
  }
}

function notify(message: string) {
  toast.value = message
  window.clearTimeout(toastTimer)
  toastTimer = window.setTimeout(() => (toast.value = ''), 3200)
}

// --- cache panel ---------------------------------------------------------

async function refreshStats() {
  try {
    cacheStats.value = await backend.getCacheStats()
  } catch {
    /* the panel shows what it has */
  }
  try {
    prefetchStats.value = await backend.getPrefetchStats()
  } catch {
    /* optional */
  }
}

async function clearCache() {
  try {
    await backend.clearCache()
    await refreshStats()
    notify('サムネイルキャッシュを削除しました')
  } catch (err) {
    notify(`削除できません: ${String(err)}`)
  }
}

async function clearThumbs() {
  try {
    await backend.clearThumbnails()
    await refreshStats()
    notify('古いサムネイルを削除しました')
  } catch (err) {
    notify(`削除できません: ${String(err)}`)
  }
}

async function evictCache() {
  try {
    await backend.evictCache()
    await refreshStats()
    notify('上限を超えたキャッシュを削除しました')
  } catch (err) {
    notify(`削除できません: ${String(err)}`)
  }
}

// --- drag and drop -------------------------------------------------------

function onDragOver(e: DragEvent) {
  e.preventDefault()
  dragging.value = true
}

function onDragLeave(e: DragEvent) {
  // relatedTarget is null when the pointer really leaves the window.
  if (e.relatedTarget === null) dragging.value = false
}

function onDrop(e: DragEvent) {
  e.preventDefault()
  dragging.value = false
  const files = e.dataTransfer?.files
  if (files && files.length > 0) {
    for (let i = 0; i < Math.min(files.length, 8); i++) {
      const path = (files[i] as File & { path?: string }).path
      if (path) openInTab(path)
    }
    return
  }
  const text = e.dataTransfer?.getData('text/plain')?.trim()
  if (text && /^[A-Za-z]:[\\/]|^\\\\/.test(text)) openInTab(text)
}

// --- keyboard ------------------------------------------------------------

function onKeydown(e: KeyboardEvent) {
  if ((e.ctrlKey || e.metaKey) && e.key.toLowerCase() === 't') {
    e.preventDefault()
    newTab('')
    return
  }
  if ((e.ctrlKey || e.metaKey) && e.key.toLowerCase() === 'w') {
    e.preventDefault()
    if (activeId.value) closeTab(activeId.value)
    return
  }
  if (e.key === 'Escape' && showSettings.value) {
    showSettings.value = false
    return
  }
  if (e.ctrlKey && e.key === 'Tab') {
    e.preventDefault()
    const idx = tabs.value.findIndex((t) => t.id === activeId.value)
    if (idx >= 0 && tabs.value.length > 1) {
      const next = (idx + (e.shiftKey ? -1 : 1) + tabs.value.length) % tabs.value.length
      activate(tabs.value[next].id)
    }
    return
  }
  if ((e.ctrlKey || e.metaKey) && /^[1-9]$/.test(e.key)) {
    const idx = Number(e.key) - 1
    if (idx < tabs.value.length) {
      e.preventDefault()
      activate(tabs.value[idx].id)
    }
  }
}

// --- lifecycle -----------------------------------------------------------

onMounted(async () => {
  if (!backend.available()) {
    notify('バックエンドに接続できません')
    return
  }
  try {
    settings.value = await backend.getSettings()
  } catch (err) {
    notify(`設定を読み込めません: ${String(err)}`)
    settings.value = null
  }
  if (!settings.value) return
  initialized = true
  document.title = 'ZipScope'

  window.addEventListener('keydown', onKeydown)
  try {
    organizeCaps.value = await backend.organizeCapabilities()
  } catch {
    organizeCaps.value = null
  }
  void refreshStats()
  statsTimer = window.setInterval(refreshStats, 4000)

  // Another "ZipScopeで開く" (or a command-line launch that reached this
  // window) arrives here; open it as a tab.
  window.runtime?.EventsOn('app:open-tab', (payload: unknown) => {
    // A plain second launch forwards an empty path; the backend has already
    // raised the window, so there is nothing to open.
    const path = String(payload ?? '').trim()
    if (path) openInTab(path)
  })

  // A launch that arrived before the webview finished loading was queued in the
  // backend; drain it now and mark the UI ready for live events.
  try {
    const pending = await backend.takePendingOpens()
    for (const p of pending) openInTab(p)
  } catch {
    // Older backend without TakePendingOpens; live events still work.
  }

  let target = ''
  try {
    target = (await backend.startupTarget()) || ''
  } catch {
    target = ''
  }
  const initial = target || settings.value.root
  if (initial) openInTab(initial)
  else newTab('')
})

onBeforeUnmount(() => {
  window.clearTimeout(toastTimer)
  window.clearTimeout(saveTimer)
  window.clearInterval(statsTimer)
  window.removeEventListener('keydown', onKeydown)
  if (initialized) window.runtime?.EventsOff('app:open-tab')
})
</script>

<template>
  <div class="app" @dragover.prevent="onDragOver" @dragleave="onDragLeave" @drop.prevent="onDrop">
    <header class="titlebar">
      <div class="brand">
        <span class="logo">Z</span>
        <span class="name">ZipScope</span>
      </div>
      <TabStrip
        v-if="settings"
        :tabs="tabs"
        :active-id="activeId"
        @select="activate"
        @close="closeTab"
        @new="newTab('')"
      />

    </header>

    <main v-if="settings" class="workspace">
      <TabView
        v-for="tab in tabs"
        :key="tab.id"
        v-show="tab.id === activeId"
        :settings="settings"
        :initial-target="tab.initialTarget"
        :active="tab.id === activeId"
        :organize-caps="organizeCaps"
        @patch-settings="patchSettings"
        @notify="notify"
        @update:title="(t: string) => onTabTitle(tab.id, t)"
        @update:location="(loc: any) => onTabLocation(tab.id, loc)"
        @open-settings="showSettings = true"
      />
    </main>

    <div v-else class="boot">読み込み中…</div>

    <SettingsPanel
      v-if="showSettings && settings"
      :settings="settings"
      :stats="cacheStats"
      :prefetch="prefetchStats"
      @close="showSettings = false"
      @update="patchSettings"
      @clear-cache="clearCache"
      @clear-thumbs="clearThumbs"
      @evict="evictCache"
    />

    <div v-if="toast" class="toast">{{ toast }}</div>
    <div v-if="dragging" class="dropzone">
      ZIP またはフォルダをドロップ（新しいタブで開きます）
    </div>
  </div>
</template>

<style scoped>
.app {
  display: flex;
  flex-direction: column;
  height: 100vh;
  overflow: hidden;
  background: var(--bg);
  color: var(--fg);
}
.titlebar {
  display: flex;
  align-items: center;
  gap: 10px;
  padding: 4px 8px;
  border-bottom: 1px solid var(--border);
  background: var(--panel);
  flex: 0 0 auto;
  min-height: 40px;
}
.brand {
  display: flex;
  align-items: center;
  gap: 6px;
  padding: 0 6px 0 2px;
  flex: 0 0 auto;
}
.logo {
  width: 22px;
  height: 22px;
  border-radius: 5px;
  background: linear-gradient(135deg, #5a8cff, #8a5aff);
  color: #fff;
  font-weight: 700;
  font-size: 13px;
  display: flex;
  align-items: center;
  justify-content: center;
}
.name {
  font-size: 13px;
  font-weight: 600;
  letter-spacing: 0.2px;
}

.workspace {
  flex: 1;
  min-height: 0;
  display: flex;
  flex-direction: column;
  overflow: hidden;
}
.boot {
  flex: 1;
  display: flex;
  align-items: center;
  justify-content: center;
  color: var(--fg-dim);
  font-size: 13px;
}
.toast {
  position: fixed;
  left: 50%;
  bottom: 26px;
  transform: translateX(-50%);
  background: var(--panel-strong);
  border: 1px solid var(--border-strong);
  border-radius: 8px;
  padding: 8px 14px;
  font-size: 12px;
  color: var(--fg);
  box-shadow: 0 8px 24px rgba(0, 0, 0, 0.4);
  z-index: 60;
  max-width: 70vw;
  white-space: nowrap;
  overflow: hidden;
  text-overflow: ellipsis;
}
.dropzone {
  position: fixed;
  inset: 12px;
  border: 2px dashed var(--accent);
  border-radius: 12px;
  background: rgba(90, 140, 255, 0.08);
  display: flex;
  align-items: center;
  justify-content: center;
  font-size: 14px;
  color: var(--fg);
  pointer-events: none;
  z-index: 50;
}
</style>
