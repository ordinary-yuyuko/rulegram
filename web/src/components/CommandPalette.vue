<script setup lang="ts">
import { computed, nextTick, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { useRoute, useRouter } from 'vue-router'
import { NModal } from 'naive-ui'
import AppIcon from './AppIcon.vue'
import type { IconName } from './icons'
import { listMyGroups } from '../api/gen/sdk.gen'
import type { MyGroupItem } from '../api/gen/types.gen'
import { unwrap } from '../api/result'
import { shellGroup } from '../composables/crumb'
import { allowedInScope, visibleNavGroups } from '../nav'
import { useAuthStore } from '../stores/auth'

interface Row {
  key: string
  label: string
  path: string
  icon: IconName
}

const GROUP_PAGES: { slug: string; label: string; icon: IconName; action?: string }[] = [
  { slug: '', label: 'groupNav.home', icon: 'home' },
  { slug: 'llm-upstreams', label: 'groupNav.llmUpstreams', icon: 'plug' },
  { slug: 'usage', label: 'groupNav.usage', icon: 'usage' },
  { slug: 'blueprints', label: 'groupNav.blueprints', icon: 'blueprint', action: 'group.blueprints.view' },
  { slug: 'records', label: 'groupNav.records', icon: 'record', action: 'group.records.view' },
  { slug: 'action-logs', label: 'groupNav.actionLogs', icon: 'history', action: 'group.actions.view' },
  { slug: 'kv', label: 'groupNav.kv', icon: 'box', action: 'group.kv.view' },
]

const show = defineModel<boolean>('show', { required: true })

const { t } = useI18n()
const route = useRoute()
const router = useRouter()
const auth = useAuthStore()
const query = ref('')
const active = ref(0)
const input = ref<HTMLInputElement | null>(null)
const list = ref<HTMLElement | null>(null)
const myGroups = ref<MyGroupItem[]>([])

const currentGroup = computed(() => {
  const g = shellGroup.value
  return g && route.params.groupId === String(g.id) ? g : null
})

const allRows = computed<Row[]>(() => {
  const pages: Row[] = visibleNavGroups(auth.me?.is_root ?? false, auth.scope)
    .flatMap((g) => g.items)
    .filter((item) => !item.external)
    .map((item) => ({ key: item.name, label: t(`nav.${item.name}`), path: item.path, icon: item.icon }))
  const g = currentGroup.value
  const groupPages: Row[] = g
    ? GROUP_PAGES.filter((p) => !p.action || g.actions.includes(p.action)).map((p) => ({
        key: `group-page-${p.slug}`,
        label: `${t(p.label)} · ${g.title}`,
        path: p.slug ? `/groups/${g.id}/${p.slug}` : `/groups/${g.id}`,
        icon: p.icon,
      }))
    : []
  const groups: Row[] = myGroups.value
    .filter((m) => m.bot_status !== 'left' && m.id !== g?.id)
    .map((m) => ({ key: `group-${m.id}`, label: m.title || t('groupTerms.untitled'), path: `/groups/${m.id}`, icon: 'groups' }))
  return [...pages, ...groupPages, ...groups]
})

const rows = computed(() => {
  const q = query.value.trim().toLowerCase()
  return allRows.value.filter((row) => `${row.label} ${row.path} ${row.key}`.toLowerCase().includes(q))
})

const optionId = (i: number) => `command-opt-${i}`

async function loadGroups() {
  if (!allowedInScope('groups', auth.scope)) {
    myGroups.value = []
    return
  }
  try {
    myGroups.value = unwrap(await listMyGroups()).items ?? []
  } catch {
    myGroups.value = []
  }
}

watch(show, (open) => {
  if (!open) return
  query.value = ''
  active.value = 0
  void loadGroups()
  void nextTick(() => input.value?.focus())
})
watch(query, () => (active.value = 0))
watch(active, (i) => void nextTick(() => list.value?.querySelector(`#${optionId(i)}`)?.scrollIntoView?.({ block: 'nearest' })))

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
    if (e.isComposing) return
    e.preventDefault()
    const row = rows.value[active.value]
    if (row) go(row.path)
  }
}
</script>

<template>
  <NModal
    v-model:show="show"
    :auto-focus="false"
    transform-origin="center"
  >
    <div
      class="palette"
      role="dialog"
      aria-modal="true"
      :aria-label="t('command.label')"
      data-testid="command-palette"
    >
      <div class="search">
        <AppIcon
          name="search"
          :size="18"
        />
        <input
          ref="input"
          v-model="query"
          :aria-label="t('command.label')"
          :placeholder="t('command.open')"
          autocomplete="off"
          role="combobox"
          aria-controls="command-list"
          aria-autocomplete="list"
          :aria-expanded="true"
          :aria-activedescendant="rows[active] ? optionId(active) : undefined"
          @keydown="onKeydown"
        >
        <button
          type="button"
          class="close"
          :aria-label="t('command.close')"
          @click="show = false"
        >
          <kbd>Esc</kbd>
        </button>
      </div>
      <div
        id="command-list"
        ref="list"
        class="list"
        role="listbox"
      >
        <button
          v-for="(row, i) in rows"
          :id="optionId(i)"
          :key="row.key"
          type="button"
          role="option"
          tabindex="-1"
          class="row"
          :aria-selected="i === active"
          @click="go(row.path)"
          @mousemove="active = i"
        >
          <AppIcon
            :name="row.icon"
            :size="17"
          />
          <span class="label">{{ row.label }}</span>
          <span class="mono path">{{ row.path }}</span>
        </button>
        <p
          v-if="rows.length === 0"
          class="empty"
        >
          {{ t('command.empty') }}
        </p>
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
.label {
  min-width: 0;
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}
.path {
  margin-left: auto;
  flex: none;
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
