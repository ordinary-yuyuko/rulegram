<script setup lang="ts">
import { computed, nextTick, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { useRouter } from 'vue-router'
import { NModal } from 'naive-ui'
import AppIcon from './AppIcon.vue'
import { visibleNavGroups } from '../nav'
import { useAuthStore } from '../stores/auth'

const show = defineModel<boolean>('show', { required: true })

const { t } = useI18n()
const router = useRouter()
const auth = useAuthStore()
const query = ref('')
const active = ref(0)
const input = ref<HTMLInputElement | null>(null)

const rows = computed(() => {
  const q = query.value.trim().toLowerCase()
  return visibleNavGroups(auth.me?.is_root ?? false, auth.scope)
    .flatMap((g) => g.items)
    .filter((item) => `${t(`nav.${item.name}`)} ${item.path} ${item.name}`.toLowerCase().includes(q))
})

watch(show, (open) => {
  if (!open) return
  query.value = ''
  active.value = 0
  void nextTick(() => input.value?.focus())
})
watch(query, () => (active.value = 0))

function go(path: string) {
  show.value = false
  void router.push(path)
}

function onKeydown(e: KeyboardEvent) {
  const n = rows.value.length
  if (e.key === 'ArrowDown' || e.key === 'ArrowUp') {
    e.preventDefault()
    if (n) active.value = (active.value + n + (e.key === 'ArrowDown' ? 1 : -1)) % n
  } else if (e.key === 'Enter') {
    e.preventDefault()
    const row = rows.value[active.value]
    if (row) go(row.path)
  }
}
</script>

<template>
  <NModal v-model:show="show" :auto-focus="false" transform-origin="center">
    <div class="palette" role="dialog" aria-modal="true" :aria-label="t('command.label')" data-testid="command-palette">
      <div class="search">
        <AppIcon name="search" :size="18" />
        <input
          ref="input"
          v-model="query"
          :aria-label="t('command.label')"
          :placeholder="t('command.open')"
          autocomplete="off"
          role="combobox"
          aria-controls="command-list"
          :aria-expanded="true"
          @keydown="onKeydown"
        />
        <button type="button" class="close" :aria-label="t('command.close')" @click="show = false"><kbd>Esc</kbd></button>
      </div>
      <div id="command-list" class="list" role="listbox">
        <button
          v-for="(row, i) in rows"
          :key="row.path"
          type="button"
          role="option"
          class="row"
          :aria-selected="i === active"
          @click="go(row.path)"
          @mousemove="active = i"
        >
          <AppIcon :name="row.icon" :size="17" />
          <span>{{ t(`nav.${row.name}`) }}</span>
          <span class="mono path">{{ row.path }}</span>
        </button>
        <p v-if="rows.length === 0" class="empty">{{ t('command.empty') }}</p>
      </div>
      <div class="foot">
        <span><kbd>↑</kbd> <kbd>↓</kbd> {{ t('command.select') }}</span>
        <span><kbd>↵</kbd> {{ t('command.go') }}</span>
      </div>
    </div>
  </NModal>
</template>

<style scoped>
.palette {
  width: min(510px, calc(100vw - 30px));
  margin: 13vh auto auto;
  align-self: flex-start;
  border: 1px solid var(--edge-strong);
  border-radius: 11px;
  background: var(--surface);
  color: var(--ink);
  box-shadow: var(--shadow);
  animation: appear 0.15s ease-out both;
}
.search {
  display: flex;
  align-items: center;
  gap: 9px;
  padding: 10px 13px;
  border-bottom: 1px solid var(--edge);
  color: var(--accent);
}
.search input {
  padding: 7px 0;
  background: none;
  border: none;
  outline: none;
  min-width: 0;
  flex: 1;
  font-size: 14px;
  color: var(--ink);
}
.search input::placeholder {
  color: var(--muted);
}
.close {
  display: grid;
  place-items: center;
  width: 35px;
  height: 30px;
  padding: 0;
  border: 0;
  background: none;
  cursor: pointer;
}
.list {
  padding: 7px;
  max-height: 50vh;
  overflow: auto;
}
.row {
  display: flex;
  align-items: center;
  gap: 10px;
  width: 100%;
  padding: 8px 9px;
  border: 1px solid transparent;
  border-radius: 5px;
  min-height: 37px;
  background: none;
  text-align: left;
  color: var(--soft);
  font-size: 13px;
  cursor: pointer;
}
.row[aria-selected='true'] {
  background: var(--accent-soft);
  color: var(--accent);
  border-color: color-mix(in srgb, var(--accent) 25%, var(--edge));
}
.path {
  margin-left: auto;
  color: var(--muted);
  font-size: 10px;
}
.empty {
  padding: 10px;
  color: var(--muted);
  font-size: 13px;
}
.foot {
  display: flex;
  gap: 12px;
  justify-content: flex-end;
  padding: 7px 12px;
  border-top: 1px solid var(--edge);
  color: var(--muted);
  font-size: 10px;
}
@keyframes appear {
  from {
    opacity: 0;
    transform: translateY(-5px);
  }
  to {
    opacity: 1;
    transform: translateY(0);
  }
}
</style>
