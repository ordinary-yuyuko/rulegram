<script setup lang="ts">
import { computed, h, nextTick, onBeforeUnmount, onMounted, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { RouterLink, useRouter } from 'vue-router'
import { NButton, NModal, NSpin, useDialog, useMessage } from 'naive-ui'
import { createBlueprint, deleteBlueprint, listBlueprints, updateBlueprint } from '../api/gen/sdk.gen'
import type { BlueprintItem, BlueprintLayout, UpdateBlueprintInputBody } from '../api/gen/types.gen'
import { HttpError, statusOf, unwrap } from '../api/result'
import { useGroup } from '../composables/useGroup'
import { dateTime } from '../format'
import AppIcon from '../components/AppIcon.vue'
import PageHead from '../components/PageHead.vue'

type Notice = { tone: 'tone-red' | 'tone-warning'; text: string }
type EventKind = BlueprintItem['event']

const MANAGE = 'group.blueprints.manage'
const EVENTS: EventKind[] = ['message', 'member_join']

const { t, locale } = useI18n()
const router = useRouter()
const dialog = useDialog()
const message = useMessage()
const { group } = useGroup()

const layout = ref<BlueprintLayout | null>(null)
const loadError = ref<number | null>(null)
const loading = ref(false)
const notice = ref<Notice | null>(null)
const busy = ref<string | null>(null)
const now = ref(Date.now())

const creating = ref(false)
const newName = ref('')
const newEvent = ref<EventKind>('message')
const createError = ref<{ summary: string; name?: string; event?: string } | null>(null)
const submitting = ref(false)
const nameInput = ref<HTMLInputElement | null>(null)

const groupId = computed(() => group.value.id)
const canManage = computed(() => (group.value.allowed_actions ?? []).includes(MANAGE))
const folders = computed(() => layout.value?.folders ?? [])
const total = computed(() => folders.value.reduce((n, f) => n + (f.blueprints?.length ?? 0), 0))

async function load() {
  loading.value = true
  try {
    layout.value = unwrap(await listBlueprints({ path: { group_id: groupId.value } }))
    loadError.value = null
  } catch (err) {
    loadError.value = statusOf(err)
  } finally {
    loading.value = false
  }
}

function debugLeft(b: BlueprintItem) {
  const ms = b.debug_until ? Date.parse(b.debug_until) - now.value : 0
  if (ms <= 0) return null
  const mins = Math.max(1, Math.ceil(ms / 60_000))
  const hrs = Math.floor(mins / 60)
  return hrs ? t('blueprintTerms.hm', { h: hrs, m: mins % 60 }) : t('blueprintTerms.m', { m: mins })
}

function fieldText(code: string) {
  const known = ['required', 'too_long', 'invalid_chars', 'unknown_value']
  return t(`blueprints.field.${known.includes(code) ? code : 'invalid'}`)
}

function failure(err: unknown): string {
  if (err instanceof HttpError && err.reason && ['invalid_input', 'name_taken', 'limit_reached'].includes(err.reason)) {
    return t(`blueprints.reason.${err.reason}`)
  }
  if (statusOf(err) === 404) return t('blueprints.reason.gone')
  if (statusOf(err) === 503) return t('common.unavailable')
  return t('common.actionFailed')
}

function openCreate() {
  newName.value = ''
  newEvent.value = 'message'
  createError.value = null
  creating.value = true
  void nextTick(() => nameInput.value?.focus())
}

async function submitCreate() {
  createError.value = null
  submitting.value = true
  try {
    const d = unwrap(
      await createBlueprint({
        path: { group_id: groupId.value },
        body: { name: newName.value, event: newEvent.value, source_name: locale.value === 'zh-CN' ? '消息源' : 'Event source' },
      }),
    )
    creating.value = false
    message.success(t('blueprints.created', { name: d.name }))
    await router.push(`/groups/${groupId.value}/blueprints/${d.id}`)
  } catch (err) {
    const e: { summary: string; name?: string; event?: string } = { summary: failure(err) }
    for (const f of err instanceof HttpError ? err.errors : []) {
      const field = f.location.replace(/^body\./, '')
      if (field === 'name' || field === 'event') e[field] = fieldText(f.message)
    }
    createError.value = e
    if (err instanceof HttpError && err.reason === 'limit_reached') void load()
  } finally {
    submitting.value = false
  }
}

async function patch(b: BlueprintItem, body: UpdateBlueprintInputBody) {
  notice.value = null
  busy.value = `${Object.keys(body)[0]}:${b.id}`
  try {
    const next = unwrap(await updateBlueprint({ path: { group_id: groupId.value, blueprint_id: b.id }, body }))
    for (const f of folders.value) {
      const i = f.blueprints?.findIndex((x) => x.id === b.id) ?? -1
      if (i >= 0) f.blueprints![i] = { ...f.blueprints![i], ...next }
    }
    now.value = Date.now()
  } catch (err) {
    notice.value = { tone: 'tone-red', text: failure(err) }
    void load()
  } finally {
    busy.value = null
  }
}

function askDelete(b: BlueprintItem) {
  dialog.error({
    title: t('blueprints.deleteTitle'),
    content: () =>
      h('div', { class: 'dialog-body' }, [
        h('p', t('blueprints.deleteConfirm')),
        h('div', { class: 'dialog-target' }, `${b.name} · ${t(`blueprintTerms.event.${b.event}`)} · v${b.current_version}`),
      ]),
    positiveText: t('blueprints.delete'),
    negativeText: t('common.cancel'),
    onPositiveClick: () => {
      void remove(b)
    },
  })
}

async function remove(b: BlueprintItem) {
  notice.value = null
  const { response } = await deleteBlueprint({ path: { group_id: groupId.value, blueprint_id: b.id } })
  if (response?.status === 204) message.success(t('blueprints.deleted'))
  else notice.value = { tone: response?.status === 404 ? 'tone-warning' : 'tone-red', text: failure(new HttpError(response?.status ?? 0)) }
  void load()
}

let timer: ReturnType<typeof setInterval> | undefined
onMounted(() => (timer = setInterval(() => (now.value = Date.now()), 60_000)))
onBeforeUnmount(() => clearInterval(timer))

watch(groupId, () => void load(), { immediate: true })
</script>

<template>
  <PageHead index="04" :section="group.title || t('groupTerms.untitled')" :title="t('blueprints.title')">
    {{ t('blueprints.desc') }}
    <template v-if="canManage && layout" #actions>
      <NButton type="primary" data-testid="create" @click="openCreate">
        <AppIcon name="plus" :size="14" />{{ t('blueprints.create') }}
      </NButton>
    </template>
  </PageHead>

  <section v-if="loadError === 404 || loadError === 403" class="rg-state" data-testid="blueprints-not-found">
    <AppIcon name="search" :size="22" />
    <h2>{{ t('common.notFound') }}</h2>
    <p>{{ t('group.notFoundDesc') }}</p>
  </section>

  <section v-else-if="loadError !== null" class="rg-state tone-red" role="alert" data-testid="blueprints-load-error">
    <AppIcon name="warn" :size="22" />
    <h2>{{ loadError === 503 ? t('common.unavailable') : t('blueprints.loadFailed') }}</h2>
    <NButton size="small" :loading="loading" @click="load">{{ t('common.retry') }}</NButton>
  </section>

  <section v-else-if="!layout" class="rg-state" :aria-busy="true"><NSpin size="small" /></section>

  <template v-else>
    <div v-if="!canManage" class="rg-notice" role="status" data-testid="readonly-notice">
      <AppIcon name="lock" :size="16" /><span>{{ t('blueprints.readonly') }}</span>
    </div>
    <div v-if="notice" class="rg-notice" :class="notice.tone" role="alert" data-testid="blueprints-notice">
      <AppIcon name="warn" :size="16" /><span>{{ notice.text }}</span>
    </div>

    <section v-if="total === 0" class="rg-state" data-testid="blueprints-empty">
      <AppIcon name="blueprint" :size="22" />
      <h2>{{ t('blueprints.empty') }}</h2>
      <p>{{ t('blueprints.emptyHint') }}</p>
    </section>

    <section
      v-for="(f, fi) in folders"
      v-show="total > 0"
      :key="f.id"
      class="rg-panel folder"
      :class="{ off: !f.enabled }"
      :data-testid="`folder-${f.id}`"
    >
      <div class="rg-panel-head">
        <div>
          <h2 class="rg-panel-title">
            <span class="folder-index mono">{{ String(fi + 1).padStart(2, '0') }}</span>{{ f.name }}
            <span v-if="f.is_default" class="badge compact tone-accent">{{ t('blueprints.folderDefault') }}</span>
            <span v-if="!f.enabled" class="badge compact">{{ t('blueprints.folderDisabled') }}</span>
          </h2>
        </div>
        <span class="muted mono meta">{{ t('blueprints.count', { n: f.blueprints?.length ?? 0 }) }}</span>
      </div>
      <div class="rg-table-wrap">
        <table class="rg-table">
          <thead>
            <tr>
              <th scope="col">{{ t('blueprints.name') }}</th>
              <th scope="col">{{ t('blueprints.event') }}</th>
              <th scope="col">{{ t('blueprints.enabled') }}</th>
              <th scope="col">{{ t('blueprints.debug') }}</th>
              <th scope="col">{{ t('blueprints.onFailure') }}</th>
              <th scope="col">{{ t('blueprints.version') }}</th>
              <th scope="col">{{ t('blueprints.updated') }}</th>
              <th scope="col" class="end"><span class="sr-only">{{ t('llmUpstreams.actions') }}</span></th>
            </tr>
          </thead>
          <tbody>
            <tr v-for="b in f.blueprints ?? []" :key="b.id" :class="{ off: !b.enabled }" :data-testid="`blueprint-${b.id}`">
              <td class="lead">
                <RouterLink :to="`/groups/${groupId}/blueprints/${b.id}`" class="title bp-link" :data-testid="`open-${b.id}`">{{ b.name }}</RouterLink>
              </td>
              <td :data-label="t('blueprints.event')"><span class="badge">{{ t(`blueprintTerms.event.${b.event}`) }}</span></td>
              <td :data-label="t('blueprints.enabled')">
                <input
                  type="checkbox"
                  class="rg-switch"
                  :checked="b.enabled"
                  :disabled="!canManage || busy === `enabled:${b.id}`"
                  :aria-label="t('blueprints.toggle', { name: b.name })"
                  :data-testid="`toggle-${b.id}`"
                  @change="patch(b, { enabled: ($event.target as HTMLInputElement).checked })"
                />
              </td>
              <td :data-label="t('blueprints.debug')">
                <span v-if="debugLeft(b)" class="badge tone-warning mono" :data-testid="`debug-${b.id}`">{{ t('blueprints.debugOn', { time: debugLeft(b) }) }}</span>
                <span v-else class="muted" :data-testid="`debug-${b.id}`">{{ t('blueprints.debugOff') }}</span>
              </td>
              <td :data-label="t('blueprints.onFailure')">
                <span :data-testid="`on-failure-${b.id}`">{{ t(`blueprintTerms.onFailure.${b.on_failure}`) }}</span>
              </td>
              <td class="mono" :data-label="t('blueprints.version')">v{{ b.current_version }}</td>
              <td class="mono" :data-label="t('blueprints.updated')">{{ dateTime(b.updated_at) }}</td>
              <td class="end">
                <span class="rg-actions">
                  <RouterLink :to="`/groups/${groupId}/blueprints/${b.id}`" class="rg-link" :aria-label="t('blueprints.openNamed', { name: b.name })">
                    {{ t('blueprints.open') }}<AppIcon name="arrow" :size="13" />
                  </RouterLink>
                  <NButton v-if="canManage" size="small" class="rg-danger" :data-testid="`delete-${b.id}`" @click="askDelete(b)">
                    {{ t('blueprints.delete') }}
                  </NButton>
                </span>
              </td>
            </tr>
            <tr v-if="!f.blueprints?.length" class="placeholder">
              <td colspan="8">{{ t('blueprints.folderEmpty') }}</td>
            </tr>
          </tbody>
        </table>
      </div>
    </section>
  </template>

  <NModal v-model:show="creating" :auto-focus="false" :mask-closable="!submitting">
    <form class="create-dialog" role="dialog" aria-labelledby="create-title" data-testid="create-form" @submit.prevent="submitCreate">
      <h2 id="create-title">{{ t('blueprints.createTitle') }}</h2>
      <p class="create-desc">{{ t('blueprints.createDesc') }}</p>
      <div v-if="createError" class="rg-notice tone-red" role="alert" data-testid="create-error">
        <AppIcon name="warn" :size="16" /><span>{{ createError.summary }}</span>
      </div>
      <label class="rg-field">
        <span class="label">{{ t('blueprints.name') }}</span>
        <input
          ref="nameInput"
          v-model="newName"
          class="rg-input"
          maxlength="32"
          autocomplete="off"
          :aria-invalid="!!createError?.name"
          data-testid="create-name"
        />
        <span v-if="createError?.name" class="error">{{ createError.name }}</span>
        <span v-else class="hint">{{ t('blueprints.nameHint') }}</span>
      </label>
      <fieldset class="rg-field events">
        <legend class="label">{{ t('blueprints.event') }}</legend>
        <div class="rg-seg" role="radiogroup">
          <button
            v-for="e in EVENTS"
            :key="e"
            type="button"
            role="radio"
            :aria-checked="newEvent === e"
            :aria-pressed="newEvent === e"
            :data-testid="`create-event-${e}`"
            @click="newEvent = e"
          >
            {{ t(`blueprintTerms.event.${e}`) }}
          </button>
        </div>
        <span v-if="createError?.event" class="error">{{ createError.event }}</span>
        <span v-else class="hint">{{ t('blueprints.eventHint') }}</span>
      </fieldset>
      <div class="rg-form-actions">
        <NButton class="rg-subtle" :disabled="submitting" @click="creating = false">{{ t('common.cancel') }}</NButton>
        <NButton attr-type="submit" type="primary" :loading="submitting" :disabled="submitting || !newName" data-testid="create-submit">
          {{ t('blueprints.create') }}
        </NButton>
      </div>
    </form>
  </NModal>
</template>

<style scoped>
.meta {
  font-size: 11px;
}
.folder-index {
  color: var(--accent);
  font-size: 11px;
}
.folder.off .rg-panel-title {
  color: var(--muted);
}
.rg-table tr.off td {
  color: var(--muted);
}
.bp-link {
  color: var(--ink);
}
.bp-link:hover {
  color: var(--accent);
}
.create-dialog {
  display: grid;
  gap: 15px;
  width: min(430px, calc(100vw - 30px));
  padding: 17px 19px 19px;
  border: 1px solid var(--edge-strong);
  border-radius: 11px;
  background: var(--surface);
  box-shadow: var(--shadow);
}
.create-dialog h2 {
  font-size: 18px;
}
.create-desc {
  margin-top: -8px;
  color: var(--soft);
  font-size: 12px;
}
.create-dialog .rg-notice {
  margin: 0;
}
.events {
  margin: 0;
  padding: 0;
  border: 0;
}
.events .rg-seg {
  justify-self: start;
}
</style>
