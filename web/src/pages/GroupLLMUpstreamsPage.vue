<script setup lang="ts">
import { computed, h, onMounted, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import { RouterLink } from 'vue-router'
import { NButton, NSpin, useDialog, useMessage } from 'naive-ui'
import { deleteGroupLlmUpstream, listGroupLlmUpstreams, setLlmUpstreamDelegation, testGroupLlmUpstream, updateGroupLlmUpstream } from '../api/gen/sdk.gen'
import type { LlmUpstreamTestResult, GroupLlmUpstream, GroupLlmUpstreamsBody, GroupPlatformLlmUpstream, GroupQuota, UpdateGroupLlmUpstreamInputBody } from '../api/gen/types.gen'
import { HttpError, REASON_HEADER, statusOf, unwrap } from '../api/result'
import { describeError, parseRetry, protocolKey, retryChanged, retryDraft, retryErrors, type ErrorText, type RetryErrors } from '../llmUpstreams'
import { useGroup } from '../composables/useGroup'
import { dateTime, relativeTime } from '../format'
import AppIcon from '../components/AppIcon.vue'
import PageHead from '../components/PageHead.vue'
import TestResult from '../components/TestResult.vue'
import GroupLLMUpstreamCreate from '../components/llm-upstreams/GroupLLMUpstreamCreate.vue'
import RetryFields from '../components/llm-upstreams/RetryFields.vue'

type Notice = { tone: 'tone-red' | 'tone-warning'; text: string; lines?: string[] }
type Editing = { id: number; mode: 'rename' | 'key' | 'retry' }

const MANAGE = 'group.llm_upstreams.manage'
const DELEGATE = 'group.llm_upstreams.delegate'

const { t, locale } = useI18n()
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
const editRetry = ref(retryDraft())
const editRetryError = ref<RetryErrors | null>(null)
const saving = ref(false)
const testing = ref<number | null>(null)
const results = ref<Record<number, LlmUpstreamTestResult | string>>({})
const delegating = ref(false)
const imaging = ref<number | null>(null)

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

const number = computed(() => new Intl.NumberFormat(locale.value))

function quotaOf(c: GroupPlatformLlmUpstream): GroupQuota | null {
  return c.quota ?? null
}

const TOKEN_KINDS = ['input_tokens', 'output_tokens', 'cache_tokens'] as const

function meters(q: GroupQuota) {
  return TOKEN_KINDS.flatMap((k) => (q[k] ? [{ kind: k, ...q[k]! }] : []))
}

function quotaText(q: GroupQuota) {
  const n = number.value
  if (q.unit === 'tokens') {
    const kinds = meters(q)
      .map((m) =>
        t('groupLLMUpstreams.quotaKind', {
          kind: t(`llmUpstreams.quota.kinds.${m.kind}`),
          used: n.format(m.used),
          limit: m.limit === -1 ? t('llmUpstreams.quota.unlimited') : n.format(m.limit),
        }),
      )
      .join(' · ')
    return t('groupLLMUpstreams.quotaTokensUsed', { kinds, period: t(`llmUpstreams.quota.per.${q.period}`) })
  }
  return t('groupLLMUpstreams.quotaUsed', {
    used: n.format(q.used),
    limit: n.format(q.limit ?? 0),
    unit: t(`groupLLMUpstreams.quotaUnit.${q.unit}`),
    period: t(`llmUpstreams.quota.per.${q.period}`),
  })
}

function fill(used: number, limit: number) {
  return limit > 0 ? Math.min(100, (used / limit) * 100) : 100
}

function quotaLeft(q: GroupQuota) {
  const used = q.unit === 'tokens' ? Math.max(0, ...meters(q).filter((m) => m.limit !== -1).map((m) => fill(m.used, m.limit))) : fill(q.used, q.limit ?? 0)
  return Math.floor(100 - used)
}

function quotaFull(q: GroupQuota) {
  if (q.unit === 'tokens') return meters(q).some((m) => m.limit !== -1 && m.used >= m.limit)
  return q.used >= (q.limit ?? 0)
}

function mask(last4: string | null) {
  return last4 ? `••••${last4}` : '••••••••'
}

function onCreated(ch: GroupLlmUpstream) {
  creating.value = false
  message.success(t('groupLLMUpstreams.created', { name: ch.name }))
  void load()
}

function startEdit(ch: GroupLlmUpstream, mode: Editing['mode']) {
  editing.value = { id: ch.id, mode }
  editValue.value = mode === 'rename' ? ch.name : ''
  editRetry.value = retryDraft(ch.retry)
  editError.value = null
  editRetryError.value = null
}

function hasRetryWarning(ch: GroupLlmUpstream) {
  return ch.warnings?.includes('retries_exceed_task_timeout') ?? false
}

async function saveRetry(ch: GroupLlmUpstream) {
  editError.value = null
  editRetryError.value = null
  const parsed = parseRetry(t, editRetry.value)
  if (parsed.errors) {
    editRetryError.value = parsed.errors
    return
  }
  saving.value = true
  try {
    const saved = unwrap(await updateGroupLlmUpstream({ path: { group_id: groupId.value, group_llm_upstream_id: ch.id }, body: { retry: parsed.retry } }))
    message.success(t('groupLLMUpstreams.retrySaved'))
    editRetry.value = retryDraft(saved.retry)
    if (!hasRetryWarning(saved)) editing.value = null
    await load()
  } catch (err) {
    editError.value = describeError(t, err, ['retry'])
    editRetryError.value = retryErrors(t, err)
    if (statusOf(err) === 404) void load()
  } finally {
    saving.value = false
  }
}

async function saveEdit(ch: GroupLlmUpstream) {
  const e = editing.value
  if (!e) return
  if (e.mode === 'retry') return saveRetry(ch)
  const body: UpdateGroupLlmUpstreamInputBody = e.mode === 'rename' ? { name: editValue.value } : { key: editValue.value }
  editError.value = null
  saving.value = true
  try {
    unwrap(await updateGroupLlmUpstream({ path: { group_id: groupId.value, group_llm_upstream_id: ch.id }, body }))
    message.success(t(e.mode === 'rename' ? 'groupLLMUpstreams.renamed' : 'groupLLMUpstreams.keyReplaced'))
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
    title: t('groupLLMUpstreams.deleteTitle'),
    content: () =>
      h('div', { class: 'dialog-body' }, [
        h('p', t('groupLLMUpstreams.deleteConfirm')),
        h('div', { class: 'dialog-target' }, `${ch.name} · ${ch.template.name}`),
      ]),
    positiveText: t('llmUpstreams.delete'),
    negativeText: t('common.cancel'),
    onPositiveClick: () => remove(ch),
  })
}

async function remove(ch: GroupLlmUpstream) {
  notice.value = null
  const { response, error } = await deleteGroupLlmUpstream({ path: { group_id: groupId.value, group_llm_upstream_id: ch.id } })
  if (response?.status === 204) {
    message.success(t('groupLLMUpstreams.deleted'))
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

async function toggleImages(ch: GroupLlmUpstream, input: HTMLInputElement) {
  const allow = input.checked
  notice.value = null
  imaging.value = ch.id
  try {
    unwrap(await updateGroupLlmUpstream({ path: { group_id: groupId.value, group_llm_upstream_id: ch.id }, body: { allow_images: allow } }))
    message.success(t(allow ? 'groupLLMUpstreams.allowImagesOn' : 'groupLLMUpstreams.allowImagesOff', { name: ch.name }))
    await load()
  } catch (err) {
    input.checked = ch.allow_images
    notice.value = { tone: 'tone-red', text: describeError(t, err).summary }
    if (statusOf(err) === 404) void load()
  } finally {
    imaging.value = null
  }
}

async function toggleDelegation(enabled: boolean) {
  notice.value = null
  delegating.value = true
  try {
    unwrap(await setLlmUpstreamDelegation({ path: { group_id: groupId.value }, body: { enabled } }))
    message.success(t(enabled ? 'groupLLMUpstreams.delegationOn' : 'groupLLMUpstreams.delegationOff'))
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
  <PageHead index="04" :section="group.title || t('groupTerms.untitled')" :title="t('groupLLMUpstreams.title')">
    {{ t('groupLLMUpstreams.desc') }}
    <template #actions>
      <RouterLink :to="`/groups/${groupId}/usage`" class="rg-link" data-testid="usage-link">
        <AppIcon name="usage" :size="14" />{{ t('groupLLMUpstreams.usageLink') }}<AppIcon name="arrow" :size="13" />
      </RouterLink>
    </template>
  </PageHead>

  <section v-if="loadError === 404 || loadError === 403" class="rg-state" data-testid="llm-upstreams-not-found">
    <AppIcon name="search" :size="22" />
    <h2>{{ t('common.notFound') }}</h2>
    <p>{{ t('group.notFoundDesc') }}</p>
  </section>

  <section v-else-if="loadError !== null" class="rg-state tone-red" role="alert" data-testid="llm-upstreams-load-error">
    <AppIcon name="warn" :size="22" />
    <h2>{{ loadError === 503 ? t('common.unavailable') : t('groupLLMUpstreams.loadFailed') }}</h2>
    <NButton size="small" :loading="loading" @click="load">{{ t('common.retry') }}</NButton>
  </section>

  <section v-else-if="!data" class="rg-state" :aria-busy="true"><NSpin size="small" /></section>

  <template v-else>
    <section class="rg-panel" data-testid="platform-panel">
      <div class="rg-panel-head">
        <div>
          <h2 class="rg-panel-title"><AppIcon name="plug" :size="16" />{{ t('llmUpstreams.platformTitle') }}</h2>
          <p class="rg-panel-desc">{{ t('groupLLMUpstreams.platformDesc') }}</p>
        </div>
      </div>
      <div class="rg-table-wrap">
        <table class="rg-table">
          <thead>
            <tr>
              <th scope="col">{{ t('llmUpstreams.name') }}</th>
              <th scope="col">{{ t('llmUpstreams.protocol') }}</th>
              <th scope="col">{{ t('llmUpstreams.presetsTitle') }}</th>
              <th scope="col">{{ t('groupLLMUpstreams.quotaTitle') }}</th>
              <th scope="col">{{ t('groupLLMUpstreams.status') }}</th>
            </tr>
          </thead>
          <tbody>
            <tr v-for="c in platform" :key="c.id" :class="{ off: !c.usable }" :data-testid="`platform-${c.id}`">
              <td class="lead">
                <span class="title">
                  {{ c.name }}
                  <span v-if="c.allow_images" class="badge compact tone-accent images-mark" :data-testid="`platform-images-${c.id}`">{{ t('groupLLMUpstreams.imagesAllowed') }}</span>
                </span>
              </td>
              <td :data-label="t('llmUpstreams.protocol')"><span class="badge proto">{{ t(`protocols.${protocolKey(c.protocol)}`) }}</span></td>
              <td :data-label="t('llmUpstreams.presetsTitle')">
                <span v-if="c.presets?.length" class="presets">
                  <span v-for="m in c.presets" :key="m.id" class="preset" :title="m.model_id">
                    {{ m.display_name }}<small class="mono">{{ m.model_id }}</small>
                  </span>
                </span>
                <span v-else class="muted">{{ t('llmUpstreams.presetsEmpty') }}</span>
              </td>
              <td :data-label="t('groupLLMUpstreams.quotaTitle')">
                <div v-if="quotaOf(c)" class="pq" :class="{ full: quotaFull(quotaOf(c)!) }" :data-testid="`platform-quota-${c.id}`">
                  <span class="pq-head">
                    <b class="pq-left" :data-testid="`platform-quota-left-${c.id}`">{{ t('groupLLMUpstreams.quotaLeft', { pct: quotaLeft(quotaOf(c)!) }) }}</b>
                    <time class="pq-reset" :datetime="quotaOf(c)!.reset_at" :title="dateTime(quotaOf(c)!.reset_at)" :data-testid="`platform-quota-reset-${c.id}`">
                      {{ t('groupLLMUpstreams.quotaReset', { time: relativeTime(quotaOf(c)!.reset_at, locale) }) }}
                    </time>
                  </span>
                  <span class="meter" aria-hidden="true"><i :style="{ width: `${quotaLeft(quotaOf(c)!)}%` }" /></span>
                  <span class="pq-used">{{ quotaText(quotaOf(c)!) }}</span>
                  <small v-if="quotaOf(c)!.unit === 'tokens' && quotaOf(c)!.no_token_requests > 0" :data-testid="`platform-quota-notoken-${c.id}`">
                    {{ t('usage.noTokens', { n: quotaOf(c)!.no_token_requests }) }}
                  </small>
                </div>
                <span v-else class="muted" :data-testid="`platform-quota-${c.id}`">{{
                  c.unusable_reason === 'quota_zero' ? t('llmUpstreams.quota.zero') : t('llmUpstreams.quota.unlimited')
                }}</span>
              </td>
              <td :data-label="t('groupLLMUpstreams.status')">
                <span v-if="c.usable" class="badge tone-good"><i class="dot" />{{ t('groupLLMUpstreams.usable') }}</span>
                <span v-else class="badge tone-warning" :data-testid="`platform-reason-${c.id}`">
                  <AppIcon name="warn" :size="11" />{{ t(`groupLLMUpstreams.unusable.${c.unusable_reason ?? 'unknown'}`) }}
                </span>
              </td>
            </tr>
            <tr v-if="platform.length === 0" class="placeholder">
              <td colspan="5">{{ t('groupLLMUpstreams.platformEmpty') }}</td>
            </tr>
          </tbody>
        </table>
      </div>
    </section>

    <section class="rg-panel" data-testid="own-panel" :aria-busy="loading">
      <div class="rg-panel-head">
        <div>
          <h2 class="rg-panel-title">
            <AppIcon name="key" :size="16" />{{ t('groupLLMUpstreams.ownTitle') }}
            <span class="badge compact tone-accent">BYOK</span>
          </h2>
          <p class="rg-panel-desc">{{ t('groupLLMUpstreams.ownDesc') }}</p>
        </div>
        <div class="rg-panel-tools">
          <div class="quota" :class="{ full: atLimit }" data-testid="quota">
            <span>{{ t('groupLLMUpstreams.quota', { n: data.group_llm_upstream_count, limit: data.group_llm_upstream_limit }) }}</span>
            <span class="meter" aria-hidden="true"><i :style="{ width: `${usage}%` }" /></span>
          </div>
          <NButton
            v-if="canManage"
            type="primary"
            :disabled="creating || atLimit"
            :title="atLimit ? t('groupLLMUpstreams.limitReached', { limit: data.group_llm_upstream_limit }) : undefined"
            data-testid="create"
            @click="creating = true"
          >
            <template #icon><AppIcon name="plus" :size="14" /></template>
            {{ t('groupLLMUpstreams.create') }}
          </NButton>
        </div>
      </div>

      <div class="delegation" data-testid="delegation">
        <label v-if="canDelegate" class="rg-toggle toggle">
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
            <b>{{ t('groupLLMUpstreams.delegation') }}</b>
            <small>{{ t('groupLLMUpstreams.delegationDesc') }}</small>
          </span>
        </label>
        <p v-else class="muted" data-testid="delegation-state">
          <AppIcon :name="data.delegation ? 'check' : 'lock'" :size="13" />
          {{ t(data.delegation ? 'groupLLMUpstreams.delegationStateOn' : 'groupLLMUpstreams.delegationStateOff') }}
        </p>
      </div>

      <div v-if="atLimit && canManage" class="rg-notice tone-warning" data-testid="limit-hint">
        <AppIcon name="warn" :size="16" /><span>{{ t('groupLLMUpstreams.limitReached', { limit: data.group_llm_upstream_limit }) }}</span>
      </div>
      <div v-if="notice" class="rg-notice" :class="notice.tone" role="alert" data-testid="own-notice">
        <AppIcon name="warn" :size="16" />
        <span>
          {{ notice.text }}
          <template v-for="line in notice.lines ?? []" :key="line"><br /><span class="mono">{{ line }}</span></template>
        </span>
      </div>

      <p v-if="canManage && own.length" class="images-hint" data-testid="own-images-hint">
        <b>{{ t('groupLLMUpstreams.allowImages') }}</b>{{ t('groupLLMUpstreams.allowImagesHint') }}
      </p>

      <GroupLLMUpstreamCreate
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
              <th scope="col">{{ t('llmUpstreams.name') }}</th>
              <th scope="col">{{ t('groupLLMUpstreams.template') }}</th>
              <th scope="col">{{ t('groupLLMUpstreams.host') }}</th>
              <th scope="col">{{ t('groupLLMUpstreams.key') }}</th>
              <th scope="col">{{ t('groupLLMUpstreams.status') }}</th>
              <th v-if="canManage" scope="col">{{ t('groupLLMUpstreams.images') }}</th>
              <th v-if="canManage" scope="col" class="end"><span class="sr-only">{{ t('llmUpstreams.actions') }}</span></th>
            </tr>
          </thead>
          <tbody>
            <template v-for="ch in own" :key="ch.id">
              <tr :class="{ off: !ch.usable, selected: editing?.id === ch.id }" :data-testid="`own-${ch.id}`">
                <td class="lead">
                  <span class="title">
                    <span class="badge compact tone-accent byok">BYOK</span>{{ ch.name }}
                    <span v-if="ch.allow_images" class="badge compact tone-accent images-mark" :data-testid="`own-images-${ch.id}`">{{ t('groupLLMUpstreams.imagesAllowed') }}</span>
                    <span
                      v-if="hasRetryWarning(ch)"
                      class="badge compact tone-warning images-mark warn-mark"
                      :title="t('llmUpstreams.retry.exceeds')"
                      :data-testid="`own-warn-${ch.id}`"
                    >
                      <AppIcon name="warn" :size="10" />{{ t('llmUpstreams.retry.warnMark') }}
                    </span>
                  </span>
                  <small>{{ t('groupLLMUpstreams.createdBy', { name: ch.created_by.display_name || ch.created_by.telegram_id }) }}</small>
                </td>
                <td :data-label="t('groupLLMUpstreams.template')">
                  {{ ch.template.name }}
                  <small>{{ t(`protocols.${protocolKey(ch.protocol)}`) }}</small>
                </td>
                <td class="mono host" :data-label="t('groupLLMUpstreams.host')">{{ ch.host }}</td>
                <td :data-label="t('groupLLMUpstreams.key')">
                  <span class="mono key" :data-testid="`own-key-${ch.id}`">{{ mask(ch.key_last4) }}</span>
                  <small v-if="!ch.key_last4">{{ t('groupLLMUpstreams.keyHidden') }}</small>
                </td>
                <td :data-label="t('groupLLMUpstreams.status')">
                  <span v-if="ch.usable" class="badge tone-good"><i class="dot" />{{ t('groupLLMUpstreams.usable') }}</span>
                  <span v-else class="badge tone-warning"><AppIcon name="warn" :size="11" />{{ t(`groupLLMUpstreams.unusable.${ch.unusable_reason ?? 'unknown'}`) }}</span>
                </td>
                <td v-if="canManage" :data-label="t('groupLLMUpstreams.images')">
                  <input
                    type="checkbox"
                    role="switch"
                    class="rg-switch"
                    :checked="ch.allow_images"
                    :disabled="imaging === ch.id"
                    :aria-label="t('groupLLMUpstreams.allowImagesToggle', { name: ch.name })"
                    :title="t('groupLLMUpstreams.allowImagesHint')"
                    :data-testid="`own-images-toggle-${ch.id}`"
                    @change="toggleImages(ch, $event.target as HTMLInputElement)"
                  />
                </td>
                <td v-if="canManage" class="end">
                  <span class="rg-actions">
                    <NButton
                      size="small"
                      class="rg-subtle"
                      :disabled="ch.unusable_reason === 'template_disabled' || testing === ch.id"
                      :loading="testing === ch.id"
                      :title="ch.unusable_reason === 'template_disabled' ? t('llmUpstreams.reason.template_disabled') : undefined"
                      :data-testid="`own-test-${ch.id}`"
                      @click="runTest(ch)"
                    >
                      {{ t('llmUpstreams.test') }}
                    </NButton>
                    <NButton size="small" class="rg-subtle" :data-testid="`own-rename-${ch.id}`" @click="startEdit(ch, 'rename')">{{ t('groupLLMUpstreams.rename') }}</NButton>
                    <NButton size="small" class="rg-subtle" :data-testid="`own-rekey-${ch.id}`" @click="startEdit(ch, 'key')">{{ t('groupLLMUpstreams.replaceKey') }}</NButton>
                    <NButton size="small" class="rg-subtle" :data-testid="`own-retry-${ch.id}`" @click="startEdit(ch, 'retry')">{{ t('groupLLMUpstreams.editRetry') }}</NButton>
                    <NButton size="small" class="rg-danger" :data-testid="`own-delete-${ch.id}`" @click="askDelete(ch)">{{ t('llmUpstreams.delete') }}</NButton>
                  </span>
                </td>
              </tr>
              <tr v-if="canManage && (editing?.id === ch.id || results[ch.id])" class="detail-row">
                <td :colspan="7">
                  <form
                    v-if="editing?.id === ch.id && editing.mode === 'retry'"
                    class="retry-edit"
                    :data-testid="`own-edit-${ch.id}`"
                    @submit.prevent="saveEdit(ch)"
                  >
                    <RetryFields v-model="editRetry" :effective="ch.effective" :warnings="ch.warnings" :errors="editRetryError" />
                    <div class="rg-form-actions">
                      <span v-if="editError && !Object.keys(editRetryError ?? {}).length" class="grow error" role="alert">{{ editError.summary }}</span>
                      <NButton class="rg-subtle" :disabled="saving" @click="editing = null">{{ t('common.cancel') }}</NButton>
                      <NButton attr-type="submit" type="primary" :loading="saving" :disabled="saving || !retryChanged(editRetry, ch.retry)" data-testid="edit-save">
                        {{ t('llmUpstreams.save') }}
                      </NButton>
                    </div>
                  </form>
                  <form v-else-if="editing?.id === ch.id" class="inline-edit" :data-testid="`own-edit-${ch.id}`" @submit.prevent="saveEdit(ch)">
                    <label class="rg-field">
                      <span class="label">{{ t(editing.mode === 'rename' ? 'llmUpstreams.name' : 'groupLLMUpstreams.newKey') }}</span>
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
                    <NButton attr-type="submit" type="primary" :loading="saving" :disabled="saving || !editValue" data-testid="edit-save">{{ t('llmUpstreams.save') }}</NButton>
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
              <td :colspan="canManage ? 7 : 5">{{ t('groupLLMUpstreams.ownEmpty') }}</td>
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
.images-mark {
  margin-left: 6px;
  vertical-align: 1px;
}
.images-hint {
  margin: 0;
  padding: 8px 15px;
  border-bottom: 1px solid var(--edge);
  color: var(--muted);
  font-size: 11px;
}
.images-hint b {
  margin-right: 6px;
  color: var(--soft);
  font-weight: 600;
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
.pq {
  display: grid;
  gap: 4px;
  min-width: 150px;
  max-width: 220px;
}
.pq-head {
  display: flex;
  align-items: baseline;
  justify-content: space-between;
  gap: 8px;
}
.pq-left {
  color: var(--ink);
  font: 600 12px var(--mono);
  font-variant-numeric: tabular-nums;
}
.pq-used {
  color: var(--muted);
  font: 11px var(--mono);
  font-variant-numeric: tabular-nums;
}
.pq-reset {
  color: var(--muted);
  font-size: 11px;
  cursor: help;
}
.rg-table td .pq small {
  margin: 0;
}
.pq.full .pq-left {
  color: var(--warning);
}
.pq.full .meter i {
  background: var(--warning);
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
.retry-edit {
  display: grid;
  gap: 10px;
  max-width: 620px;
  margin-bottom: 10px;
}
.rg-form-actions .error {
  color: var(--red);
}
.warn-mark {
  cursor: help;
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
