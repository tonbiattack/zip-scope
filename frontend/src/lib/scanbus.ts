// Scan event bus.
//
// The backend runs one scan at a time, but every tab wants the archives for its
// own folder. Tabs subscribe here instead of calling window.runtime.EventsOn
// themselves: one set of listeners is installed for the whole window, and each
// tab filters the events by the generation number StartScan returned.
import type { ArchiveSummary, ScanResult } from './types'

export interface ScanStarted {
  root: string
  gen: number
}

export interface ScanFile {
  archive: ArchiveSummary
  gen: number
}

export interface ScanSkip {
  path: string
  err: string
  gen: number
}

export interface ScanDone {
  result: ScanResult
  error?: string
  gen: number
}

export interface ScanHandlers {
  onStart?: (e: ScanStarted) => void
  onFile?: (e: ScanFile) => void
  onSkip?: (e: ScanSkip) => void
  onDone?: (e: ScanDone) => void
}

const handlers = new Set<ScanHandlers>()

// installedOn is the runtime object the listeners were attached to. Tests
// replace window.runtime between cases; comparing the object reinstalls.
let installedOn: unknown = null
let currentRoot = ''
let currentGen = 0
let finished = true
let cancelled = false

function dispatch<K extends keyof ScanHandlers>(
  kind: K,
  payload: Parameters<NonNullable<ScanHandlers[K]>>[0],
) {
  for (const h of handlers) {
    const fn = h[kind] as ((p: unknown) => void) | undefined
    if (!fn) continue
    try {
      fn(payload)
    } catch (err) {
      // One tab failing to handle an event must not starve the others.
      console.error('ZipScope: scan handler failed', err)
    }
  }
}

function install() {
  const rt = window.runtime
  if (!rt || rt === installedOn) return
  installedOn = rt

  rt.EventsOn('scan:started', (payload) => {
    const e = payload as ScanStarted
    if (!e || typeof e.gen !== 'number') return
    currentRoot = e.root
    currentGen = e.gen
    finished = false
    cancelled = false
    dispatch('onStart', e)
  })

  rt.EventsOn('scan:file', (payload) => {
    const e = payload as ScanFile
    if (!e?.archive) return
    dispatch('onFile', e)
  })

  rt.EventsOn('scan:skip', (payload) => {
    const e = payload as ScanSkip
    if (!e) return
    dispatch('onSkip', e)
  })

  rt.EventsOn('scan:done', (payload) => {
    const raw = payload as Partial<ScanDone> & { result?: ScanResult }
    if (!raw?.result) return
    const gen = typeof raw.gen === 'number' ? raw.gen : raw.result.gen
    const e: ScanDone = { result: raw.result, error: raw.error, gen }
    if (gen === currentGen) {
      finished = true
      cancelled = Boolean(raw.result.cancelled)
    }
    dispatch('onDone', e)
  })
}

export function subscribeScan(h: ScanHandlers): () => void {
  install()
  handlers.add(h)
  return () => {
    handlers.delete(h)
  }
}

// beginScan records that gen is now the scan whose events matter. It is called
// after StartScan resolves; events that raced ahead are still routed because
// subscribers filter on their own generation.
export function beginScan(root: string, gen: number) {
  currentRoot = root
  currentGen = gen
  finished = false
  cancelled = false
}

export function scanState(): { root: string; gen: number; finished: boolean; cancelled: boolean } {
  return { root: currentRoot, gen: currentGen, finished, cancelled }
}

export function scanRoot(): string {
  return currentRoot
}
