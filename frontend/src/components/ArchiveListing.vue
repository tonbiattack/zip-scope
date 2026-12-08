<script setup lang="ts">
import { computed } from 'vue'
import type { ArchiveListing } from '../lib/types'
import { formatBytes, formatDate } from '../lib/format'

const props = defineProps<{
  listing: ArchiveListing
  canOpenExplorer: boolean
}>()

const emit = defineEmits<{
  (e: 'close'): void
  (e: 'open-explorer'): void
  (e: 'reveal'): void
}>()

function kindLabel(kind: string, name: string): string {
  if (kind === 'image') return '画像'
  if (kind === 'archive') return 'ZIP'
  if (kind === 'dir') return 'フォルダ'
  const dot = name.lastIndexOf('.')
  if (dot < 0 || dot === name.length - 1) return 'ファイル'
  return name.slice(dot + 1).toUpperCase()
}

function modifiedMs(s: string): number {
  if (!s) return 0
  const t = Date.parse(s)
  return Number.isNaN(t) ? 0 : t
}

const totalSize = computed(() => props.listing.entries.reduce((n, e) => n + e.size, 0))
const dirCount = computed(() => props.listing.entries.filter((e) => e.kind === 'dir').length)
</script>

<template>
  <section class="listing">
    <header class="head">
      <div class="titles">
        <h2>{{ listing.name }} の中身</h2>
        <p class="meta">
          {{ listing.entries.length }} 件
          <template v-if="listing.images === 0"> · 画像なし</template>
          <template v-else> · 画像 {{ listing.images }}</template>
          <template v-if="dirCount > 0"> · フォルダ {{ dirCount }}</template>
          · 合計 {{ formatBytes(totalSize) }}
          <template v-if="listing.truncated"> · 先頭のみ表示</template>
        </p>
      </div>
      <div class="actions">
        <button v-if="canOpenExplorer" class="primary" @click="emit('open-explorer')">
          エクスプローラーで開く
        </button>
        <button v-if="canOpenExplorer" @click="emit('reveal')">フォルダーを開く</button>
        <button @click="emit('close')">閉じる</button>
      </div>
    </header>

    <p class="hint">
      ZipScope は閲覧専用です。展開・編集・実行はエクスプローラーで行ってください。
    </p>

    <div class="table">
      <div class="tr th">
        <span>名前</span>
        <span class="kind">種類</span>
        <span class="num">サイズ</span>
        <span class="date">更新日時</span>
      </div>
      <div
        v-for="entry in listing.entries"
        :key="entry.name + ':' + entry.size"
        class="tr"
        :class="{ dir: entry.kind === 'dir', image: entry.kind === 'image', nested: entry.kind === 'archive' }"
      >
        <span class="name" :title="entry.name">{{ entry.name }}</span>
        <span class="kind">{{ kindLabel(entry.kind, entry.name) }}</span>
        <span class="num">{{ entry.kind === 'dir' ? '—' : formatBytes(entry.size) }}</span>
        <span class="date">{{ formatDate(modifiedMs(entry.modified)) }}</span>
      </div>
      <div v-if="listing.entries.length === 0" class="tr empty">
        この ZIP は空です。
      </div>
    </div>
  </section>
</template>

<style scoped>
.listing {
  flex: 1;
  display: flex;
  flex-direction: column;
  min-width: 0;
  min-height: 0;
  background: var(--bg);
}

.head {
  display: flex;
  align-items: flex-start;
  gap: 16px;
  padding: 14px 16px 8px;
}

.titles {
  flex: 1;
  min-width: 0;
}

.titles h2 {
  margin: 0;
  font-size: 15px;
  font-weight: 600;
  color: var(--fg);
  white-space: nowrap;
  overflow: hidden;
  text-overflow: ellipsis;
}

.meta {
  margin: 4px 0 0;
  font-size: 11px;
  color: var(--fg-dim);
}

.actions {
  display: flex;
  gap: 6px;
  flex: 0 0 auto;
}

.actions button {
  padding: 5px 10px;
  border: 1px solid var(--border);
  border-radius: 5px;
  background: var(--panel);
  color: var(--fg);
  font-size: 12px;
  cursor: pointer;
}

.actions button:hover {
  border-color: var(--accent);
}

.actions button.primary {
  background: var(--accent);
  border-color: var(--accent);
  color: #fff;
}

.hint {
  margin: 0 16px 10px;
  font-size: 11px;
  color: var(--fg-dim);
}

.table {
  flex: 1;
  min-height: 0;
  overflow: auto;
  border-top: 1px solid var(--border);
}

.tr {
  display: grid;
  grid-template-columns: minmax(0, 1fr) 90px 90px 130px;
  gap: 10px;
  align-items: center;
  padding: 5px 16px;
  font-size: 12px;
  color: var(--fg);
  border-bottom: 1px solid color-mix(in srgb, var(--border) 45%, transparent);
}

.tr.th {
  position: sticky;
  top: 0;
  z-index: 1;
  background: var(--panel);
  color: var(--fg-dim);
  font-size: 11px;
  border-bottom: 1px solid var(--border);
}

.tr.dir .name,
.tr.dir .kind {
  color: var(--fg-dim);
}

.tr.nested .kind {
  color: var(--accent);
}

.tr.image .kind {
  color: var(--fg);
}

.tr.empty {
  display: block;
  padding: 20px 16px;
  color: var(--fg-dim);
}

.name {
  min-width: 0;
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}

.num,
.date {
  font-variant-numeric: tabular-nums;
  color: var(--fg-dim);
  text-align: right;
}

.th .num,
.th .date {
  text-align: right;
}
</style>
