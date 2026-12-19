<script setup lang="ts">
import { computed, h, onMounted, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import { NButton, NSpin, useDialog, useMessage } from 'naive-ui'
import { deleteGroupLlmUpstream, listGroupLlmUpstreams, setLlmUpstreamDelegation, testGroupLlmUpstream, updateGroupLlmUpstream } from '../api/gen/sdk.gen'
import type { LlmUpstreamTestResult, GroupLlmUpstream, GroupLlmUpstreamsBody, UpdateGroupLlmUpstreamInputBody } from '../api/gen/types.gen'
import { HttpError, REASON_HEADER, statusOf, unwrap } from '../api/result'
import { describeError, protocolKey, type ErrorText } from '../channels'
import { useGroup } from '../composables/useGroup'
import AppIcon from '../components/AppIcon.vue'
import PageHead from '../components/PageHead.vue'
import TestResult from '../components/TestResult.vue'
import GroupChannelCreate from '../components/channels/GroupChannelCreate.vue'

type Notice = { tone: 'tone-red' | 'tone-warning'; text: string; lines?: string[] }
type Editing = { id: number; mode: 'rename' | 'key' }

const MANAGE = 'group.llm_upstreams.manage'
const DELEGATE = 'group.llm_upstreams.delegate'

const { t } = useI18n()
const dialog = useDialog()
const message = useMessage()
const { group, reload } = useGroup()

const data = ref<GroupLlmUpstreamsBody | null>(null)
const loadError = ref<number | null>(null)
const loading = ref(false)
const notice = ref<Notice | null>(null)
const creating = ref(false)
const editing = ref<Editing | null>(null)
const editValue = ref('')
const editError = ref<ErrorText | null>(null)
const saving = ref(false)
const testing = ref<number | null>(null)
const results = ref<Record<number, LlmUpstreamTestResult | string>>({})
const delegating = ref(false)

const actions = computed(() => group.value.allowed_actions ?? [])
const canManage = computed(() => actions.value.includes(MANAGE))
const canDelegate = computed(() => actions.value.includes(DELEGATE))
const groupId = computed(() => group.value.id)
const platform = computed(() => data.value?.platform_llm_upstreams ?? [])
const own = computed(() => data.value?.group_llm_upstreams ?? [])
const atLimit = computed(() => !!data.value && data.value.group_llm_upstream_count >= data.value.group_llm_upstream_limit)
const usage = computed(() => (data.value ? Math.min(100, (data.value.group_llm_upstream_count / Math.max(1, data.value.group_llm_upstream_limit)) * 100) : 0))

async function load() {
  loading.value = true
  try {
    data.value = unwrap(await listGroupLlmUpstreams({ path: { group_id: groupId.value } }))
    loadError.value = null
  } catch (err) {
    loadError.value = statusOf(err)
  } finally {
    loading.value = false
  }
}

function mask(last4: string | null) {
  return last4 ? `••••${last4}` : '••••••••'
}

function onCreated(ch: GroupLlmUpstream) {
  creating.value = false
  message.success(t('groupChannels.created', { name: ch.name }))
  void load()
}

function startEdit(ch: GroupLlmUpstream, mode: Editing['mode']) {
  editing.value = { id: ch.id, mode }
  editValue.value = mode === 'rename' ? ch.name : ''
  editError.value = null
}

async function saveEdit(ch: GroupLlmUpstream) {
  const e = editing.value
  if (!e) return
  const body: UpdateGroupLlmUpstreamInputBody = e.mode === 'rename' ? { name: editValue.value } : { key: editValue.value }
  editError.value = null
  saving.value = true
  try {
    unwrap(await updateGroupLlmUpstream({ path: { group_id: groupId.value, group_llm_upstream_id: ch.id }, body }))
    message.success(t(e.mode === 'rename' ? 'groupChannels.renamed' : 'groupChannels.keyReplaced'))
    editing.value = null
    delete results.value[ch.id]
    void load()
  } catch (err) {
    editError.value = describeError(t, err, ['name', 'key'])
    if (statusOf(err) === 404) void load()
  } finally {
    saving.value = false
  }
}

async function runTest(ch: GroupLlmUpstream) {
  testing.value = ch.id
  try {
    results.value[ch.id] = unwrap(await testGroupLlmUpstream({ path: { group_id: groupId.value, group_llm_upstream_id: ch.id } }))
  } catch (err) {
    results.value[ch.id] = describeError(t, err).summary
    if (err instanceof HttpError && (err.reason === 'template_disabled' || err.status === 404)) void load()
  } finally {
    testing.value = null
  }
}

function askDelete(ch: GroupLlmUpstream) {
  dialog.error({
    title: t('groupChannels.deleteTitle'),
    content: () =>
      h('div', { class: 'dialog-body' }, [
        h('p', t('groupChannels.deleteConfirm')),
        h('div', { class: 'dialog-target' }, `${ch.name} · ${ch.template.name}`),
      ]),
    positiveText: t('channels.delete'),
    negativeText: t('common.cancel'),
    onPositiveClick: () => remove(ch),
  })
}

async function remove(ch: GroupLlmUpstream) {
  notice.value = null
  const { response, error } = await deleteGroupLlmUpstream({ path: { group_id: groupId.value, group_llm_upstream_id: ch.id } })
  if (response?.status === 204) {
    message.success(t('groupChannels.deleted'))
  } else {
    const reason = response?.headers.get(REASON_HEADER) ?? null
    const errors = Array.isArray((error as { errors?: unknown })?.errors)
      ? ((error as { errors: { location?: string; message?: string }[] }).errors.map((e) => ({ location: e.location ?? '', message: e.message ?? '' })))
      : []
    const e = describeError(t, new HttpError(response?.status ?? 0, reason, errors))
    notice.value = { tone: reason === 'in_use' ? 'tone-warning' : 'tone-red', text: e.summary, lines: e.extra }
  }
  void load()
}

async function toggleDelegation(enabled: boolean) {
  notice.value = null
  delegating.value = true
  try {
    unwrap(await setLlmUpstreamDelegation({ path: { group_id: groupId.value }, body: { enabled } }))
    message.success(t(enabled ? 'groupChannels.delegationOn' : 'groupChannels.delegationOff'))
  } catch (err) {
    notice.value = { tone: 'tone-red', text: describeError(t, err).summary }
  } finally {
    delegating.value = false
  }
  await reload()
  await load()
}

onMounted(load)
</script>

<template>
  <PageHead index="04" :section="group.title || t('groupTerms.untitled')" :title="t('groupChannels.title')">
    {{ t('groupChannels.desc') }}
  </PageHead>

  <section v-if="loadError === 404 || loadError === 403" class="rg-state" data-testid="channels-not-found">
    <AppIcon name="search" :size="22" />
    <h2>{{ t('common.notFound') }}</h2>
    <p>{{ t('group.notFoundDesc') }}</p>
  </section>

  <section v-else-if="loadError !== null" class="rg-state tone-red" role="alert" data-testid="channels-load-error">
    <AppIcon name="warn" :size="22" />
    <h2>{{ loadError === 503 ? t('common.unavailable') : t('groupChannels.loadFailed') }}</h2>
    <NButton size="small" :loading="loading" @click="load">{{ t('common.retry') }}</NButton>
  </section>

  <section v-else-if="!data" class="rg-state" :aria-busy="true"><NSpin size="small" /></section>

  <template v-else>
    <section class="rg-panel" data-testid="platform-panel">
      <div class="rg-panel-head">
        <div>
          <h2 class="rg-panel-title"><AppIcon name="plug" :size="16" />{{ t('channels.platformTitle') }}</h2>
          <p class="rg-panel-desc">{{ t('groupChannels.platformDesc') }}</p>
        </div>
      </div>
      <div class="rg-table-wrap">
        <table class="rg-table">
          <thead>
            <tr>
              <th scope="col">{{ t('channels.name') }}</th>
              <th scope="col">{{ t('channels.protocol') }}</th>
              <th scope="col">{{ t('channels.presetsTitle') }}</th>
              <th scope="col">{{ t('groupChannels.status') }}</th>
            </tr>
          </thead>
          <tbody>
            <tr v-for="c in platform" :key="c.id" :class="{ off: !c.usable }" :data-testid="`platform-${c.id}`">
              <td class="lead"><span class="title">{{ c.name }}</span></td>
              <td :data-label="t('channels.protocol')"><span class="badge proto">{{ t(`protocols.${protocolKey(c.protocol)}`) }}</span></td>
              <td :data-label="t('channels.presetsTitle')">
                <span v-if="c.models?.length" class="presets">
                  <span v-for="m in c.models" :key="m.id" class="preset" :title="m.model_id">
                    {{ m.display_name }}<small class="mono">{{ m.model_id }}</small>
                  </span>
                </span>
                <span v-else class="muted">{{ t('channels.presetsEmpty') }}</span>
              </td>
              <td :data-label="t('groupChannels.status')">
                <span v-if="c.usable" class="badge tone-good"><i class="dot" />{{ t('groupChannels.usable') }}</span>
                <span v-else class="badge tone-warning" :data-testid="`platform-reason-${c.id}`">
                  <AppIcon name="warn" :size="11" />{{ t(`groupChannels.unusable.${c.unusable_reason ?? 'unknown'}`) }}
                </span>
              </td>
            </tr>
            <tr v-if="platform.length === 0" class="placeholder">
              <td colspan="4">{{ t('groupChannels.platformEmpty') }}</td>
            </tr>
          </tbody>
        </table>
      </div>
    </section>

    <section class="rg-panel" data-testid="own-panel" :aria-busy="loading">
      <div class="rg-panel-head">
        <div>
          <h2 class="rg-panel-title">
            <AppIcon name="key" :size="16" />{{ t('groupChannels.ownTitle') }}
            <span class="badge compact tone-accent">BYOK</span>
          </h2>
          <p class="rg-panel-desc">{{ t('groupChannels.ownDesc') }}</p>
        </div>
        <div class="rg-panel-tools">
          <div class="quota" :class="{ full: atLimit }" data-testid="quota">
            <span>{{ t('groupChannels.quota', { n: data.group_llm_upstream_count, limit: data.group_llm_upstream_limit }) }}</span>
            <span class="meter" aria-hidden="true"><i :style="{ width: `${usage}%` }" /></span>
          </div>
          <NButton
            v-if="canManage"
            type="primary"
            :disabled="creating || atLimit"
            :title="atLimit ? t('groupChannels.limitReached', { limit: data.group_llm_upstream_limit }) : undefined"
            data-testid="create"
            @click="creating = true"
          >
            <template #icon><AppIcon name="plus" :size="14" /></template>
            {{ t('groupChannels.create') }}
          </NButton>
        </div>
      </div>

      <div class="delegation" data-testid="delegation">
        <label v-if="canDelegate" class="toggle">
          <input
            type="checkbox"
            role="switch"
            class="rg-switch"
            :checked="data.delegation"
            :disabled="delegating"
            data-testid="delegation-toggle"
            @change="toggleDelegation(($event.target as HTMLInputElement).checked)"
          />
          <span>
            <b>{{ t('groupChannels.delegation') }}</b>
            <small>{{ t('groupChannels.delegationDesc') }}</small>
          </span>
        </label>
        <p v-else class="muted" data-testid="delegation-state">
          <AppIcon :name="data.delegation ? 'check' : 'lock'" :size="13" />
          {{ t(data.delegation ? 'groupChannels.delegationStateOn' : 'groupChannels.delegationStateOff') }}
        </p>
      </div>

      <div v-if="atLimit && canManage" class="rg-notice tone-warning" data-testid="limit-hint">
        <AppIcon name="warn" :size="16" /><span>{{ t('groupChannels.limitReached', { limit: data.group_llm_upstream_limit }) }}</span>
      </div>
      <div v-if="notice" class="rg-notice" :class="notice.tone" role="alert" data-testid="own-notice">
        <AppIcon name="warn" :size="16" />
        <span>
          {{ notice.text }}
          <template v-for="line in notice.lines ?? []" :key="line"><br /><span class="mono">{{ line }}</span></template>
        </span>
      </div>

      <GroupChannelCreate
        v-if="creating && canManage"
        :group-id="groupId"
        :templates="data.templates ?? []"
        :limit="data.group_llm_upstream_limit"
        @created="onCreated"
        @refresh="load"
        @close="creating = false"
      />

      <div class="rg-table-wrap">
        <table class="rg-table">
          <thead>
            <tr>
              <th scope="col">{{ t('channels.name') }}</th>
              <th scope="col">{{ t('groupChannels.template') }}</th>
              <th scope="col">{{ t('groupChannels.host') }}</th>
              <th scope="col">{{ t('groupChannels.key') }}</th>
              <th scope="col">{{ t('groupChannels.status') }}</th>
              <th v-if="canManage" scope="col" class="end"><span class="sr-only">{{ t('channels.actions') }}</span></th>
            </tr>
          </thead>
          <tbody>
            <template v-for="ch in own" :key="ch.id">
              <tr :class="{ off: !ch.usable, selected: editing?.id === ch.id }" :data-testid="`own-${ch.id}`">
                <td class="lead">
                  <span class="title"><span class="badge compact tone-accent byok">BYOK</span>{{ ch.name }}</span>
                  <small>{{ t('groupChannels.createdBy', { name: ch.created_by.display_name || ch.created_by.telegram_id }) }}</small>
                </td>
                <td :data-label="t('groupChannels.template')">
                  {{ ch.template.name }}
                  <small>{{ t(`protocols.${protocolKey(ch.protocol)}`) }}</small>
                </td>
                <td class="mono host" :data-label="t('groupChannels.host')">{{ ch.host }}</td>
                <td :data-label="t('groupChannels.key')">
                  <span class="mono key" :data-testid="`own-key-${ch.id}`">{{ mask(ch.key_last4) }}</span>
                  <small v-if="!ch.key_last4">{{ t('groupChannels.keyHidden') }}</small>
                </td>
                <td :data-label="t('groupChannels.status')">
                  <span v-if="ch.usable" class="badge tone-good"><i class="dot" />{{ t('groupChannels.usable') }}</span>
                  <span v-else class="badge tone-warning"><AppIcon name="warn" :size="11" />{{ t(`groupChannels.unusable.${ch.unusable_reason ?? 'unknown'}`) }}</span>
                </td>
                <td v-if="canManage" class="end">
                  <span class="rg-actions">
                    <NButton
                      size="small"
                      :disabled="ch.unusable_reason === 'template_disabled' || testing === ch.id"
                      :loading="testing === ch.id"
                      :title="ch.unusable_reason === 'template_disabled' ? t('channels.reason.template_disabled') : undefined"
                      :data-testid="`own-test-${ch.id}`"
                      @click="runTest(ch)"
                    >
                      {{ t('channels.test') }}
                    </NButton>
                    <NButton size="small" class="rg-subtle" :data-testid="`own-rename-${ch.id}`" @click="startEdit(ch, 'rename')">{{ t('groupChannels.rename') }}</NButton>
                    <NButton size="small" class="rg-subtle" :data-testid="`own-rekey-${ch.id}`" @click="startEdit(ch, 'key')">{{ t('groupChannels.replaceKey') }}</NButton>
                    <NButton size="small" class="rg-danger" :data-testid="`own-delete-${ch.id}`" @click="askDelete(ch)">{{ t('channels.delete') }}</NButton>
                  </span>
                </td>
              </tr>
              <tr v-if="canManage && (editing?.id === ch.id || results[ch.id])" class="detail-row">
                <td :colspan="6">
                  <form v-if="editing?.id === ch.id" class="inline-edit" :data-testid="`own-edit-${ch.id}`" @submit.prevent="saveEdit(ch)">
                    <label class="rg-field">
                      <span class="label">{{ t(editing.mode === 'rename' ? 'channels.name' : 'groupChannels.newKey') }}</span>
                      <input
                        v-model="editValue"
                        class="rg-input"
                        :class="{ mono: editing.mode === 'key' }"
                        :type="editing.mode === 'key' ? 'password' : 'text'"
                        :autocomplete="editing.mode === 'key' ? 'new-password' : 'off'"
                        :aria-invalid="!!editError"
                        data-testid="edit-input"
                      />
                      <span v-if="editError" class="error">{{ editError.fields.name ?? editError.fields.key ?? editError.summary }}</span>
                    </label>
                    <NButton class="rg-subtle" :disabled="saving" @click="editing = null">{{ t('common.cancel') }}</NButton>
                    <NButton attr-type="submit" type="primary" :loading="saving" :disabled="saving || !editValue" data-testid="edit-save">{{ t('channels.save') }}</NButton>
                  </form>
                  <template v-if="results[ch.id]">
                    <div v-if="typeof results[ch.id] === 'string'" class="rg-notice tone-red flush" role="alert" :data-testid="`own-test-error-${ch.id}`">
                      <AppIcon name="warn" :size="16" /><span>{{ results[ch.id] }}</span>
                    </div>
                    <TestResult v-else :result="results[ch.id] as LlmUpstreamTestResult" />
                  </template>
                </td>
              </tr>
            </template>
            <tr v-if="own.length === 0" class="placeholder" data-testid="own-empty">
              <td :colspan="canManage ? 6 : 5">{{ t('groupChannels.ownEmpty') }}</td>
            </tr>
          </tbody>
        </table>
      </div>
    </section>
  </template>
</template>

<style scoped>
.proto {
  font-family: var(--sans);
}
.rg-table tr.off .title {
  color: var(--muted);
}
.rg-table tr.selected,
.rg-table tr.selected + .detail-row {
  background: color-mix(in srgb, var(--accent-soft) 58%, var(--surface));
}
.rg-table tr.selected {
  box-shadow: inset 2px 0 var(--accent);
}
.presets {
  display: flex;
  flex-wrap: wrap;
  gap: 4px;
}
.preset {
  display: inline-flex;
  align-items: baseline;
  gap: 5px;
  padding: 1px 6px;
  border: 1px solid var(--edge);
  border-radius: 4px;
  background: var(--surface-2);
  color: var(--soft);
  font-size: 11px;
}
.rg-table td .preset small {
  display: inline;
  margin: 0;
  font-size: 10px;
}
.byok {
  margin-right: 6px;
  vertical-align: 1px;
}
.host {
  color: var(--soft);
  overflow-wrap: anywhere;
}
.key {
  letter-spacing: 0.04em;
}
.quota {
  display: grid;
  gap: 4px;
  min-width: 130px;
  color: var(--soft);
  font: 11px var(--mono);
  font-variant-numeric: tabular-nums;
}
.meter {
  display: block;
  height: 4px;
  border-radius: 2px;
  background: var(--surface-2);
  border: 1px solid var(--edge);
  overflow: hidden;
}
.meter i {
  display: block;
  height: 100%;
  background: var(--accent);
  transition: width 0.16s;
}
.quota.full {
  color: var(--warning);
}
.quota.full .meter i {
  background: var(--warning);
}
.delegation {
  padding: 10px 15px;
  border-bottom: 1px solid var(--edge);
  background: var(--surface-2);
  font-size: 12px;
}
.delegation p {
  display: flex;
  align-items: center;
  gap: 6px;
}
.toggle {
  display: inline-flex;
  align-items: flex-start;
  gap: 10px;
  cursor: pointer;
}
.toggle .rg-switch {
  margin-top: 2px;
}
.toggle b {
  display: block;
  font-weight: 600;
}
.toggle small {
  color: var(--muted);
  font-size: 11px;
}
.detail-row td {
  height: auto;
  padding-top: 0;
}
.detail-row:hover {
  background: inherit;
}
.inline-edit {
  display: flex;
  align-items: flex-end;
  gap: 8px;
  margin-bottom: 10px;
}
.inline-edit .rg-field {
  width: min(100%, 380px);
}
.rg-notice.flush {
  margin: 0;
}
@media (prefers-reduced-motion: reduce) {
  .meter i {
    transition: none;
  }
}
@media (max-width: 650px) {
  .rg-table .detail-row td {
    grid-column: 1 / -1;
  }
  .delegation {
    padding: 9px;
  }
  .inline-edit {
    flex-wrap: wrap;
  }
}
</style>
