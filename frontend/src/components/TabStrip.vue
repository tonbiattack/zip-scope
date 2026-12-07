<script setup lang="ts">
// Chrome-like tab strip. It is intentionally dumb: it renders the tab titles it
// is given and reports clicks. The window shell owns the tab list.
defineProps<{
  tabs: { id: number; title: string }[]
  activeId: number
}>()

const emit = defineEmits<{
  (e: 'select', id: number): void
  (e: 'close', id: number): void
  (e: 'new'): void
}>()
</script>

<template>
  <div class="tabstrip" role="tablist" aria-label="開いているタブ">
    <div
      v-for="tab in tabs"
      :key="tab.id"
      class="tab"
      :class="{ active: tab.id === activeId }"
      role="tab"
      :aria-selected="tab.id === activeId"
      :title="tab.title"
      @click="emit('select', tab.id)"
      @auxclick.middle.prevent="emit('close', tab.id)"
    >
      <span class="label">{{ tab.title }}</span>
      <button
        class="close"
        type="button"
        :aria-label="`${tab.title} を閉じる`"
        title="タブを閉じる (Ctrl+W)"
        @click.stop="emit('close', tab.id)"
      >
        ×
      </button>
    </div>

    <button class="new" type="button" title="新しいタブ (Ctrl+T)" aria-label="新しいタブ" @click="emit('new')">
      ＋
    </button>
  </div>
</template>

<style scoped>
.tabstrip {
  display: flex;
  align-items: flex-end;
  gap: 2px;
  padding: 6px 8px 0;
  background: var(--bg);
  border-bottom: 1px solid var(--border);
  flex: 0 0 auto;
  min-height: 37px;
  overflow-x: auto;
  overflow-y: hidden;
  scrollbar-width: none;
}
.tabstrip::-webkit-scrollbar {
  display: none;
}
.tab {
  display: flex;
  align-items: center;
  gap: 6px;
  min-width: 96px;
  max-width: 220px;
  height: 30px;
  padding: 0 4px 0 10px;
  border: 1px solid transparent;
  border-bottom: none;
  border-radius: 7px 7px 0 0;
  color: var(--fg-dim);
  cursor: default;
  user-select: none;
  flex: 0 1 auto;
}
.tab:hover {
  background: var(--panel);
  color: var(--fg);
}
.tab.active {
  background: var(--panel-strong);
  border-color: var(--border-strong);
  color: var(--fg);
}
.label {
  flex: 1;
  min-width: 0;
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
  font-size: 12px;
}
.close {
  flex: 0 0 auto;
  width: 18px;
  height: 18px;
  border: none;
  border-radius: 4px;
  background: transparent;
  color: inherit;
  font-size: 14px;
  line-height: 1;
  cursor: default;
  opacity: 0;
  padding: 0;
}
.tab:hover .close,
.tab.active .close {
  opacity: 0.75;
}
.close:hover {
  background: var(--border-strong);
  opacity: 1;
}
.new {
  flex: 0 0 auto;
  width: 26px;
  height: 26px;
  margin: 0 2px 2px;
  border: none;
  border-radius: 5px;
  background: transparent;
  color: var(--fg-dim);
  font-size: 16px;
  line-height: 1;
  cursor: default;
}
.new:hover {
  background: var(--panel);
  color: var(--fg);
}
</style>
