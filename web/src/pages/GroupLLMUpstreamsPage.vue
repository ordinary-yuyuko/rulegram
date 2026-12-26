<script setup lang="ts">
import { computed, h, nextTick, onBeforeUnmount, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { RouterLink } from 'vue-router'
import { NButton, NPopover, NSpin, useMessage } from 'naive-ui'
import { deleteGroupLlmUpstream, listGroupLlmUpstreams, setLlmUpstreamDelegation, testGroupLlmUpstream, updateGroupLlmUpstream } from '../api/gen/sdk.gen'
import type { LlmUpstreamTestResult, GroupLlmUpstream, GroupLlmUpstreamsBody, GroupPlatformLlmUpstream, GroupQuota, UpdateGroupLlmUpstreamInputBody } from '../api/gen/types.gen'
import { HttpError, REASON_HEADER, statusOf, unwrap } from '../api/result'
import { describeError, parseRetry, protocolKey, retryChanged, retryDraft, retryErrors, type ErrorText, type RetryErrors } from '../llmUpstreams'
import { useGroup } from '../composables/useGroup'
import { useConfirm } from '../composables/useConfirm'
import { applySwitch } from '../composables/switchRevert'
import { useUnsavedGuard } from '../composables/useUnsavedGuard'
import { dateTime, tokenCountToString } from '../format'
import AppIcon from '../components/AppIcon.vue'
import PageHead from '../components/PageHead.vue'
import TestResult from '../components/TestResult.vue'
import GroupLLMUpstreamCreate from '../components/llm-upstreams/GroupLLMUpstreamCreate.vue'
import RetryFields from '../components/llm-upstreams/RetryFields.vue'

type Notice = { tone: 'tone-red' | 'tone-warning'; text: string; lines?: string[] }
type Editing = { id: number; mode: 'rename' | 'key' | 'baseUrl' | 'retry' }

const MANAGE = 'group.llm_upstreams.manage'
const DELEGATE = 'group.llm_upstreams.delegate'

const { t, locale } = useI18n()
const { confirm } = useConfirm()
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
const testing = ref(new Set<number>())
const results = ref<Record<number, LlmUpstreamTestResult | string>>({})
const delegating = ref(false)
const imaging = ref<number | null>(null)

const actions = computed(() => group.value.allowed_actions ?? [])
const canManage = computed(() => actions.value.includes(MANAGE))
const canDelegate = computed(() => actions.value.includes(DELEGATE))
const groupId = computed(() => group.value.id)
const platform = computed(() => data.value?.platform_llm_upstreams ?? [])
const own = computed(() => data.value?.group_llm_upstreams ?? [])
const customAllowed = computed(() => !!data.value?.custom_base_url)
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

const now = ref(Date.now())
const clock = setInterval(() => (now.value = Date.now()), 30_000)
onBeforeUnmount(() => { clearInterval(clock); })

function countdown(iso: string) {
  const min = Math.floor((Date.parse(iso) - now.value) / 60_000)
  if (min < 1) return t('groupLLMUpstreams.countdown.soon')
  const d = Math.floor(min / 1440)
  const h = Math.floor((min % 1440) / 60)
  const m = min % 60
  if (d > 0) return t('groupLLMUpstreams.countdown.dh', { d, h })
  if (h > 0) return t('groupLLMUpstreams.countdown.hm', { h, m })
  return t('groupLLMUpstreams.countdown.m', { m })
}

const PRESETS_SHOWN = 2

const TOKEN_KINDS = ['input_tokens', 'output_tokens', 'cache_tokens'] as const

function quotaRows(q: GroupQuota) {
  const n = number.value
  const rows =
    q.unit === 'tokens'
      ? TOKEN_KINDS.flatMap((k) => {
          const m = q[k]
          return m && m.limit !== -1 ? [{ key: k, label: t(`llmUpstreams.quota.kinds.${k}`), used: m.used, limit: m.limit }] : []
        })
      : [{ key: 'calls', label: t('groupLLMUpstreams.quotaCalls'), used: q.used, limit: q.limit ?? 0 }]
  const short = (v: number) => (q.unit === 'tokens' ? tokenCountToString(v, locale.value) : n.format(v))
  return rows.map((r) => {
    const fill = r.limit > 0 ? Math.min(100, (r.used / r.limit) * 100) : 100
    return {
      ...r,
      left: Math.floor(100 - fill),
      full: r.used >= r.limit,
      amount: `${short(r.used)} / ${short(r.limit)}`,
      exact: `${n.format(r.used)} / ${n.format(r.limit)}`,
    }
  })
}

function mask(last4: string | null) {
  return last4 ? `••••${last4}` : '••••••••'
}

function onCreated(ch: GroupLlmUpstream) {
  creating.value = false
  message.success(t('groupLLMUpstreams.created', { name: ch.name }))
  void load()
}

const editDirty = computed(() => {
  const e = editing.value
  if (!e) return false
  const ch = own.value.find((x) => x.id === e.id)
  if (e.mode === 'retry') return !!ch && retryChanged(editRetry.value, ch.retry)
  if (e.mode === 'rename') return !!ch && editValue.value !== ch.name
  if (e.mode === 'baseUrl') return !!ch && editValue.value.trim() !== (ch.base_url ?? '')
  return editValue.value !== ''
})
const { confirmLeave } = useUnsavedGuard(editDirty)

async function startEdit(ch: GroupLlmUpstream, mode: Editing['mode']) {
  if (editing.value?.id === ch.id && editing.value.mode === mode) return
  if (editDirty.value && !(await confirmLeave())) return
  editing.value = { id: ch.id, mode }
  editValue.value = mode === 'rename' ? ch.name : mode === 'baseUrl' ? (ch.base_url ?? '') : ''
  editRetry.value = retryDraft(ch.retry)
  editError.value = null
  editRetryError.value = null
  await nextTick()
  const field = document.querySelector<HTMLElement>(`[data-testid="own-edit-${ch.id}"] input`)
  field?.focus()
  field?.scrollIntoView?.({ block: 'nearest' })
}

function canEditBaseUrl(ch: GroupLlmUpstream) {
  return customAllowed.value && !ch.template && !!ch.base_url
}

function cannotTest(ch: GroupLlmUpstream) {
  return ch.unusable_reason === 'template_disabled' || ch.unusable_reason === 'custom_base_url_disabled'
}

const EDIT_TEXT = {
  rename: { label: 'llmUpstreams.name', saved: 'groupLLMUpstreams.renamed' },
  key: { label: 'groupLLMUpstreams.newKey', saved: 'groupLLMUpstreams.keyReplaced' },
  baseUrl: { label: 'groupLLMUpstreams.newBaseUrl', saved: 'groupLLMUpstreams.baseUrlSaved' },
} as const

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
  const body: UpdateGroupLlmUpstreamInputBody =
    e.mode === 'rename' ? { name: editValue.value } : e.mode === 'baseUrl' ? { base_url: editValue.value.trim() } : { key: editValue.value }
  editError.value = null
  saving.value = true
  try {
    unwrap(await updateGroupLlmUpstream({ path: { group_id: groupId.value, group_llm_upstream_id: ch.id }, body }))
    message.success(t(EDIT_TEXT[e.mode].saved))
    editing.value = null
    results.value = Object.fromEntries(Object.entries(results.value).filter(([id]) => Number(id) !== ch.id))
    void load()
  } catch (err) {
    editError.value = describeError(t, err, ['name', 'key', 'base_url'])
    if (statusOf(err) === 404 || editError.value.fields.base_url) void load()
  } finally {
    saving.value = false
  }
}

async function runTest(ch: GroupLlmUpstream) {
  testing.value.add(ch.id)
  try {
    results.value[ch.id] = unwrap(await testGroupLlmUpstream({ path: { group_id: groupId.value, group_llm_upstream_id: ch.id } }))
  } catch (err) {
    results.value[ch.id] = describeError(t, err).summary
    if (err instanceof HttpError && (err.reason === 'template_disabled' || err.reason === 'custom_base_url_disabled' || err.status === 404)) void load()
  } finally {
    testing.value.delete(ch.id)
  }
}

async function askDelete(ch: GroupLlmUpstream) {
  try {
    await confirm({
      tone: 'danger',
      title: t('groupLLMUpstreams.deleteTitle'),
      content: () =>
        h('div', { class: 'dialog-body' }, [
          h('p', t('groupLLMUpstreams.deleteConfirm')),
          h('div', { class: 'dialog-target' }, `${ch.name} · ${ch.template?.name ?? t('groupLLMUpstreams.customMark')}`),
          h('p', { class: 'dialog-warn' }, t('groupLLMUpstreams.deleteIrreversible')),
        ]),
      positiveText: t('llmUpstreams.delete'),
      action: () => remove(ch),
    })
  } catch (err) {
    notice.value = { tone: 'tone-red', text: describeError(t, err).summary }
  }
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

function toggleImages(e: Event, ch: GroupLlmUpstream) {
  return applySwitch(e, () => own.value.find((x) => x.id === ch.id)?.allow_images ?? ch.allow_images, (allow) => saveImages(ch, allow))
}

async function saveImages(ch: GroupLlmUpstream, allow: boolean) {
  notice.value = null
  imaging.value = ch.id
  try {
    unwrap(await updateGroupLlmUpstream({ path: { group_id: groupId.value, group_llm_upstream_id: ch.id }, body: { allow_images: allow } }))
    message.success(t(allow ? 'groupLLMUpstreams.allowImagesOn' : 'groupLLMUpstreams.allowImagesOff', { name: ch.name }))
    await load()
  } catch (err) {
    notice.value = { tone: 'tone-red', text: describeError(t, err).summary }
    if (statusOf(err) === 404) void load()
  } finally {
    imaging.value = null
  }
}

function onDelegation(e: Event) {
  return applySwitch(e, () => !!data.value?.delegation, toggleDelegation)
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

watch(
  groupId,
  () => {
    editing.value = null
    creating.value = false
    notice.value = null
    results.value = {}
    data.value = null
    void load()
  },
  { immediate: true },
)
</script>

<template>
  <PageHead
    index="04"
    :section="group.title || t('groupTerms.untitled')"
    :title="t('groupLLMUpstreams.title')"
  >
    {{ t('groupLLMUpstreams.desc') }}
    <template #actions>
      <RouterLink
        :to="`/groups/${groupId}/usage`"
        class="rg-link"
        data-testid="usage-link"
      >
        <AppIcon
          name="usage"
          :size="14"
        />{{ t('groupLLMUpstreams.usageLink') }}<AppIcon
          name="arrow"
          :size="13"
        />
      </RouterLink>
    </template>
  </PageHead>

  <section
    v-if="loadError === 404 || loadError === 403"
    class="rg-state"
    data-testid="llm-upstreams-not-found"
  >
    <AppIcon
      name="search"
      :size="22"
    />
    <h2>{{ t('common.notFound') }}</h2>
    <p>{{ t('group.notFoundDesc') }}</p>
  </section>

  <section
    v-else-if="loadError !== null"
    class="rg-state tone-red"
    role="alert"
    data-testid="llm-upstreams-load-error"
  >
    <AppIcon
      name="warn"
      :size="22"
    />
    <h2>{{ loadError === 503 ? t('common.unavailable') : t('groupLLMUpstreams.loadFailed') }}</h2>
    <NButton
      size="small"
      :loading="loading"
      @click="load"
    >
      {{ t('common.retry') }}
    </NButton>
  </section>

  <section
    v-else-if="!data"
    class="rg-state"
    :aria-busy="true"
  >
    <NSpin size="small" />
  </section>

  <template v-else>
    <section
      class="rg-panel"
      data-testid="platform-panel"
    >
      <div class="rg-panel-head">
        <div>
          <h2 class="rg-panel-title">
            <AppIcon
              name="plug"
              :size="16"
            />{{ t('llmUpstreams.platformTitle') }}
          </h2>
          <p class="rg-panel-desc">
            {{ t('groupLLMUpstreams.platformDesc') }}
          </p>
        </div>
      </div>
      <div class="rg-table-wrap">
        <table class="rg-table platform-table">
          <thead>
            <tr>
              <th scope="col">
                {{ t('llmUpstreams.name') }}
              </th>
              <th scope="col">
                {{ t('llmUpstreams.protocol') }}
              </th>
              <th scope="col">
                {{ t('llmUpstreams.presetsTitle') }}
              </th>
              <th scope="col">
                {{ t('groupLLMUpstreams.quotaTitle') }}
              </th>
              <th scope="col">
                {{ t('groupLLMUpstreams.quotaResetTitle') }}
              </th>
              <th scope="col">
                {{ t('groupLLMUpstreams.status') }}
              </th>
            </tr>
          </thead>
          <tbody>
            <tr
              v-for="c in platform"
              :key="c.id"
              :class="{ off: !c.usable }"
              :data-testid="`platform-${c.id}`"
            >
              <td class="lead">
                <span class="title">
                  {{ c.name }}
                  <span
                    v-if="c.allow_images"
                    class="badge compact tone-accent images-mark"
                    :data-testid="`platform-images-${c.id}`"
                  >{{ t('groupLLMUpstreams.imagesAllowed') }}</span>
                </span>
              </td>
              <td :data-label="t('llmUpstreams.protocol')">
                <span class="badge proto">{{ t(`protocols.${protocolKey(c.protocol)}`) }}</span>
              </td>
              <td :data-label="t('llmUpstreams.presetsTitle')">
                <span
                  v-if="c.presets?.length"
                  class="presets"
                  :data-testid="`platform-presets-${c.id}`"
                >
                  <span
                    v-for="m in c.presets.slice(0, PRESETS_SHOWN)"
                    :key="m.id"
                    class="preset"
                    :title="m.model_id"
                  >{{ m.display_name }}</span>
                  <NPopover
                    v-if="c.presets.length > PRESETS_SHOWN"
                    trigger="click"
                    placement="bottom-start"
                    :show-arrow="false"
                  >
                    <template #trigger>
                      <button
                        type="button"
                        class="preset preset-more"
                        :aria-label="t('groupLLMUpstreams.presetsAll', { n: c.presets.length })"
                        :data-testid="`platform-presets-more-${c.id}`"
                      >
                        +{{ c.presets.length - PRESETS_SHOWN }}
                      </button>
                    </template>
                    <ul
                      class="preset-list"
                      :data-testid="`platform-presets-list-${c.id}`"
                    >
                      <li
                        v-for="m in c.presets"
                        :key="m.id"
                      >
                        <span>{{ m.display_name }}</span>
                        <small
                          v-if="m.model_id !== m.display_name"
                          class="mono"
                        >{{ m.model_id }}</small>
                      </li>
                    </ul>
                  </NPopover>
                </span>
                <span
                  v-else
                  class="muted"
                >{{ t('llmUpstreams.presetsEmpty') }}</span>
              </td>
              <td
                class="quota-cell"
                :data-label="t('groupLLMUpstreams.quotaTitle')"
              >
                <div
                  v-if="quotaOf(c)"
                  class="pq"
                  :style="{ '--pq-cols': quotaRows(quotaOf(c)!).length }"
                  :data-testid="`platform-quota-${c.id}`"
                >
                  <div
                    v-for="r in quotaRows(quotaOf(c)!)"
                    :key="r.key"
                    class="pq-row"
                    :class="{ full: r.full }"
                    :data-testid="`platform-quota-${c.id}-${r.key}`"
                  >
                    <span class="pq-head">
                      <span class="pq-kind">{{ r.label }}</span>
                      <b class="pq-left">{{ t('groupLLMUpstreams.quotaLeft', { pct: r.left }) }}</b>
                    </span>
                    <span
                      class="meter"
                      aria-hidden="true"
                    ><i :style="{ width: `${r.left}%` }" /></span>
                    <span
                      class="pq-used"
                      :title="r.exact"
                    >{{ r.amount }}</span>
                  </div>
                  <small
                    v-if="quotaOf(c)!.unit === 'tokens' && quotaOf(c)!.no_token_requests > 0"
                    :data-testid="`platform-quota-notoken-${c.id}`"
                  >
                    {{ t('usage.noTokens', { n: quotaOf(c)!.no_token_requests }) }}
                  </small>
                </div>
                <span
                  v-else
                  class="muted"
                  :data-testid="`platform-quota-${c.id}`"
                >{{
                  c.unusable_reason === 'quota_zero' ? t('llmUpstreams.quota.zero') : t('llmUpstreams.quota.unlimited')
                }}</span>
              </td>
              <td :data-label="t('groupLLMUpstreams.quotaResetTitle')">
                <time
                  v-if="quotaOf(c)"
                  class="pq-reset"
                  :datetime="quotaOf(c)!.reset_at"
                  :title="dateTime(quotaOf(c)!.reset_at)"
                  :data-testid="`platform-quota-reset-${c.id}`"
                >{{ countdown(quotaOf(c)!.reset_at) }}</time>
                <span
                  v-else
                  class="muted"
                >—</span>
              </td>
              <td :data-label="t('groupLLMUpstreams.status')">
                <span
                  v-if="c.usable"
                  class="badge tone-good"
                ><i class="dot" />{{ t('groupLLMUpstreams.usable') }}</span>
                <span
                  v-else
                  class="badge tone-warning"
                  :data-testid="`platform-reason-${c.id}`"
                >
                  <AppIcon
                    name="warn"
                    :size="11"
                  />{{ t(`groupLLMUpstreams.unusable.${c.unusable_reason ?? 'unknown'}`) }}
                </span>
              </td>
            </tr>
            <tr
              v-if="platform.length === 0"
              class="placeholder"
            >
              <td colspan="6">
                {{ t('groupLLMUpstreams.platformEmpty') }}
              </td>
            </tr>
          </tbody>
        </table>
      </div>
    </section>

    <section
      class="rg-panel"
      data-testid="own-panel"
      :aria-busy="loading"
    >
      <div class="rg-panel-head">
        <div>
          <h2 class="rg-panel-title">
            <AppIcon
              name="key"
              :size="16"
            />{{ t('groupLLMUpstreams.ownTitle') }}
            <span class="badge compact tone-accent">BYOK</span>
          </h2>
          <p class="rg-panel-desc">
            {{ t(customAllowed ? 'groupLLMUpstreams.ownDescCustom' : 'groupLLMUpstreams.ownDesc') }}
          </p>
        </div>
        <div class="rg-panel-tools">
          <div
            class="quota"
            :class="{ full: atLimit }"
            data-testid="quota"
          >
            <span>{{ t('groupLLMUpstreams.quota', { n: data.group_llm_upstream_count, limit: data.group_llm_upstream_limit }) }}</span>
            <span
              class="meter"
              aria-hidden="true"
            ><i :style="{ width: `${usage}%` }" /></span>
          </div>
          <NButton
            v-if="canManage"
            type="primary"
            :disabled="creating || atLimit"
            :title="atLimit ? t('groupLLMUpstreams.limitReached', { limit: data.group_llm_upstream_limit }) : undefined"
            data-testid="create"
            @click="creating = true"
          >
            <template #icon>
              <AppIcon
                name="plus"
                :size="14"
              />
            </template>
            {{ t('groupLLMUpstreams.create') }}
          </NButton>
        </div>
      </div>

      <div
        class="delegation"
        data-testid="delegation"
      >
        <label
          v-if="canDelegate"
          class="rg-toggle toggle"
        >
          <input
            type="checkbox"
            role="switch"
            class="rg-switch"
            :checked="data.delegation"
            :disabled="delegating"
            data-testid="delegation-toggle"
            @change="onDelegation"
          >
          <span>
            <b>{{ t('groupLLMUpstreams.delegation') }}</b>
            <small>{{ t('groupLLMUpstreams.delegationDesc') }}</small>
          </span>
        </label>
        <div
          v-else
          class="delegation-readonly"
        >
          <b>{{ t('groupLLMUpstreams.delegation') }}</b>
          <small>{{ t('groupLLMUpstreams.delegationDesc') }}</small>
          <p
            class="delegation-state"
            data-testid="delegation-state"
          >
            <AppIcon
              :name="data.delegation ? 'check' : 'lock'"
              :size="13"
            />
            <span>{{ t(data.delegation ? 'groupLLMUpstreams.delegationStateOn' : 'groupLLMUpstreams.delegationStateOff') }}</span>
            <span class="muted">· {{ t('groupLLMUpstreams.delegationReadonly') }}</span>
          </p>
        </div>
      </div>

      <div
        v-if="atLimit && canManage"
        class="rg-notice tone-warning"
        data-testid="limit-hint"
      >
        <AppIcon
          name="warn"
          :size="16"
        /><span>{{ t('groupLLMUpstreams.limitReached', { limit: data.group_llm_upstream_limit }) }}</span>
      </div>
      <div
        v-if="notice"
        class="rg-notice"
        :class="notice.tone"
        role="alert"
        data-testid="own-notice"
      >
        <AppIcon
          name="warn"
          :size="16"
        />
        <span>
          {{ notice.text }}
          <template
            v-for="line in notice.lines ?? []"
            :key="line"
          ><br><span class="mono">{{ line }}</span></template>
        </span>
        <NButton
          size="tiny"
          quaternary
          class="notice-close"
          :aria-label="t('common.close')"
          data-testid="own-notice-close"
          @click="notice = null"
        >
          <AppIcon
            name="cross"
            :size="12"
          />
        </NButton>
      </div>

      <p
        v-if="canManage && own.length"
        class="images-hint"
        data-testid="own-images-hint"
      >
        <b>{{ t('groupLLMUpstreams.allowImages') }}</b>{{ t('groupLLMUpstreams.allowImagesHint') }}
      </p>

      <GroupLLMUpstreamCreate
        v-if="creating && canManage"
        :group-id="groupId"
        :templates="data.templates ?? []"
        :custom="customAllowed"
        :limit="data.group_llm_upstream_limit"
        @created="onCreated"
        @refresh="load"
        @close="creating = false"
      />

      <div class="rg-table-wrap">
        <table class="rg-table">
          <thead>
            <tr>
              <th scope="col">
                {{ t('llmUpstreams.name') }}
              </th>
              <th scope="col">
                {{ t('groupLLMUpstreams.template') }}
              </th>
              <th scope="col">
                {{ t('groupLLMUpstreams.host') }}
              </th>
              <th scope="col">
                {{ t('groupLLMUpstreams.key') }}
              </th>
              <th scope="col">
                {{ t('groupLLMUpstreams.status') }}
              </th>
              <th
                v-if="canManage"
                scope="col"
              >
                {{ t('groupLLMUpstreams.images') }}
              </th>
              <th
                v-if="canManage"
                scope="col"
                class="end"
              >
                <span class="sr-only">{{ t('llmUpstreams.actions') }}</span>
              </th>
            </tr>
          </thead>
          <tbody>
            <template
              v-for="ch in own"
              :key="ch.id"
            >
              <tr
                :class="{ off: !ch.usable, selected: editing?.id === ch.id }"
                :data-testid="`own-${ch.id}`"
              >
                <td class="lead">
                  <span class="title">
                    <span class="badge compact tone-accent byok">BYOK</span>{{ ch.name }}
                    <span
                      v-if="ch.allow_images"
                      class="badge compact tone-accent images-mark"
                      :data-testid="`own-images-${ch.id}`"
                    >{{ t('groupLLMUpstreams.imagesAllowed') }}</span>
                    <span
                      v-if="hasRetryWarning(ch)"
                      class="badge compact tone-warning images-mark warn-mark"
                      :title="t('llmUpstreams.retry.exceeds')"
                      :data-testid="`own-warn-${ch.id}`"
                    >
                      <AppIcon
                        name="warn"
                        :size="10"
                      />{{ t('llmUpstreams.retry.warnMark') }}
                    </span>
                  </span>
                  <small>{{ t('groupLLMUpstreams.createdBy', { name: ch.created_by.display_name || ch.created_by.telegram_id }) }}</small>
                </td>
                <td :data-label="t('groupLLMUpstreams.template')">
                  <template v-if="ch.template">
                    {{ ch.template.name }}
                  </template>
                  <span
                    v-else
                    class="badge compact custom-mark"
                    :data-testid="`own-custom-${ch.id}`"
                  >{{ t('groupLLMUpstreams.customMark') }}</span>
                  <small>{{ t(`protocols.${protocolKey(ch.protocol)}`) }}</small>
                </td>
                <td
                  class="mono host"
                  :data-label="t('groupLLMUpstreams.host')"
                >
                  {{ ch.host }}
                </td>
                <td :data-label="t('groupLLMUpstreams.key')">
                  <span
                    class="mono key"
                    :data-testid="`own-key-${ch.id}`"
                  >{{ mask(ch.key_last4) }}</span>
                  <small v-if="!ch.key_last4">{{ t('groupLLMUpstreams.keyHidden') }}</small>
                </td>
                <td :data-label="t('groupLLMUpstreams.status')">
                  <span
                    v-if="ch.usable"
                    class="badge tone-good"
                  ><i class="dot" />{{ t('groupLLMUpstreams.usable') }}</span>
                  <span
                    v-else
                    class="badge tone-warning"
                  ><AppIcon
                    name="warn"
                    :size="11"
                  />{{ t(`groupLLMUpstreams.unusable.${ch.unusable_reason ?? 'unknown'}`) }}</span>
                </td>
                <td
                  v-if="canManage"
                  :data-label="t('groupLLMUpstreams.images')"
                >
                  <input
                    type="checkbox"
                    role="switch"
                    class="rg-switch"
                    :checked="ch.allow_images"
                    :disabled="imaging === ch.id"
                    :aria-label="t('groupLLMUpstreams.allowImagesToggle', { name: ch.name })"
                    :title="t('groupLLMUpstreams.allowImagesHint')"
                    :data-testid="`own-images-toggle-${ch.id}`"
                    @change="toggleImages($event, ch)"
                  >
                </td>
                <td
                  v-if="canManage"
                  class="end"
                >
                  <span class="rg-actions">
                    <NButton
                      size="small"
                      class="rg-subtle"
                      :disabled="cannotTest(ch) || testing.has(ch.id)"
                      :loading="testing.has(ch.id)"
                      :title="cannotTest(ch) ? t(`llmUpstreams.reason.${ch.unusable_reason}`) : undefined"
                      :data-testid="`own-test-${ch.id}`"
                      @click="runTest(ch)"
                    >
                      {{ t('llmUpstreams.test') }}
                    </NButton>
                    <NButton
                      size="small"
                      class="rg-subtle"
                      :data-testid="`own-rename-${ch.id}`"
                      @click="startEdit(ch, 'rename')"
                    >{{ t('groupLLMUpstreams.rename') }}</NButton>
                    <NButton
                      size="small"
                      class="rg-subtle"
                      :data-testid="`own-rekey-${ch.id}`"
                      @click="startEdit(ch, 'key')"
                    >{{ t('groupLLMUpstreams.replaceKey') }}</NButton>
                    <NButton
                      v-if="canEditBaseUrl(ch)"
                      size="small"
                      class="rg-subtle"
                      :data-testid="`own-base-url-${ch.id}`"
                      @click="startEdit(ch, 'baseUrl')"
                    >
                      {{ t('groupLLMUpstreams.editBaseUrl') }}
                    </NButton>
                    <NButton
                      size="small"
                      class="rg-subtle"
                      :data-testid="`own-retry-${ch.id}`"
                      @click="startEdit(ch, 'retry')"
                    >{{ t('groupLLMUpstreams.editRetry') }}</NButton>
                    <NButton
                      size="small"
                      class="rg-danger"
                      :data-testid="`own-delete-${ch.id}`"
                      @click="askDelete(ch)"
                    >{{ t('llmUpstreams.delete') }}</NButton>
                  </span>
                </td>
              </tr>
              <tr
                v-if="canManage && (editing?.id === ch.id || results[ch.id])"
                class="detail-row"
              >
                <td :colspan="7">
                  <form
                    v-if="editing?.id === ch.id && editing.mode === 'retry'"
                    class="retry-edit"
                    :data-testid="`own-edit-${ch.id}`"
                    @submit.prevent="saveEdit(ch)"
                  >
                    <RetryFields
                      v-model="editRetry"
                      :effective="ch.effective"
                      :warnings="ch.warnings"
                      :errors="editRetryError"
                    />
                    <div class="rg-form-actions">
                      <span
                        v-if="editError && !Object.keys(editRetryError ?? {}).length"
                        class="grow error"
                        role="alert"
                      >{{ editError.summary }}</span>
                      <NButton
                        class="rg-subtle"
                        :disabled="saving"
                        @click="editing = null"
                      >
                        {{ t('common.cancel') }}
                      </NButton>
                      <NButton
                        attr-type="submit"
                        type="primary"
                        :loading="saving"
                        :disabled="saving || !retryChanged(editRetry, ch.retry)"
                        data-testid="edit-save"
                      >
                        {{ t('llmUpstreams.save') }}
                      </NButton>
                    </div>
                  </form>
                  <form
                    v-else-if="editing?.id === ch.id"
                    class="inline-edit"
                    :data-testid="`own-edit-${ch.id}`"
                    @submit.prevent="saveEdit(ch)"
                  >
                    <label class="rg-field">
                      <span class="label">{{ t(editing.mode === 'retry' ? 'groupLLMUpstreams.editRetry' : EDIT_TEXT[editing.mode].label) }}</span>
                      <input
                        v-model="editValue"
                        class="rg-input"
                        :class="{ mono: editing.mode !== 'rename' }"
                        :type="editing.mode === 'key' ? 'password' : 'text'"
                        :inputmode="editing.mode === 'baseUrl' ? 'url' : undefined"
                        :spellcheck="editing.mode === 'rename' ? undefined : false"
                        :autocomplete="editing.mode === 'key' ? 'new-password' : 'off'"
                        :aria-invalid="!!editError"
                        data-testid="edit-input"
                      >
                      <span
                        v-if="editError"
                        class="error"
                        data-testid="edit-error"
                      >{{ editError.fields.name ?? editError.fields.key ?? editError.fields.base_url ?? editError.summary }}</span>
                    </label>
                    <NButton
                      class="rg-subtle"
                      :disabled="saving"
                      @click="editing = null"
                    >
                      {{ t('common.cancel') }}
                    </NButton>
                    <NButton
                      attr-type="submit"
                      type="primary"
                      :loading="saving"
                      :disabled="saving || !editValue || (editing.mode === 'baseUrl' && !editDirty)"
                      data-testid="edit-save"
                    >
                      {{ t('llmUpstreams.save') }}
                    </NButton>
                  </form>
                  <template v-if="results[ch.id]">
                    <div
                      v-if="typeof results[ch.id] === 'string'"
                      class="rg-notice tone-red flush"
                      role="alert"
                      :data-testid="`own-test-error-${ch.id}`"
                    >
                      <AppIcon
                        name="warn"
                        :size="16"
                      /><span>{{ results[ch.id] }}</span>
                    </div>
                    <TestResult
                      v-else
                      :result="results[ch.id] as LlmUpstreamTestResult"
                    />
                  </template>
                </td>
              </tr>
            </template>
            <tr
              v-if="own.length === 0"
              class="placeholder"
              data-testid="own-empty"
            >
              <td :colspan="canManage ? 7 : 5">
                {{ t('groupLLMUpstreams.ownEmpty') }}
              </td>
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
  align-items: center;
  gap: 4px;
  min-width: 0;
}
.preset {
  display: inline-block;
  max-width: 180px;
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
  padding: 1px 6px;
  border: 1px solid var(--edge);
  border-radius: 4px;
  background: var(--surface-2);
  color: var(--soft);
  font-size: 11px;
}
.preset-more {
  flex: none;
  font: 600 11px var(--mono);
  cursor: pointer;
}
.preset-more:hover {
  color: var(--ink);
  background: var(--hover);
}
.preset-list {
  display: grid;
  gap: 6px;
  max-height: 320px;
  margin: 0;
  padding: 2px 0;
  overflow-y: auto;
  list-style: none;
  font-size: 12px;
}
.preset-list li {
  display: grid;
}
.preset-list small {
  color: var(--muted);
  font-size: 11px;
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
.custom-mark {
  font-family: var(--sans);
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
  /* 不用 border：非整数缩放下，边框内 2px 的填充会被取整成 2 或 3 个物理像素，几条额度条粗细不一 */
  box-shadow: inset 0 0 0 1px var(--edge);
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
  grid-template-columns: repeat(var(--pq-cols, 1), 116px);
  gap: 6px 14px;
}
.pq small {
  grid-column: 1 / -1;
}
.pq-row {
  display: grid;
  gap: 4px;
  align-content: start;
}
.pq-head {
  display: flex;
  align-items: baseline;
  justify-content: space-between;
  gap: 6px;
}
.pq-kind {
  color: var(--soft);
  font-size: 12px;
  font-weight: 600;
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
  white-space: nowrap;
}
.pq-reset {
  color: var(--ink);
  font: 12px var(--mono);
  font-variant-numeric: tabular-nums;
  white-space: nowrap;
  cursor: help;
}
.rg-table td .pq small {
  margin: 0;
}
.pq-row.full .pq-left {
  color: var(--warning);
}
.pq-row.full .meter i {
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
.delegation-readonly b {
  display: block;
  color: var(--ink);
}
.delegation-readonly small {
  display: block;
  margin-top: 2px;
  color: var(--muted);
}
.delegation-state {
  display: flex;
  flex-wrap: wrap;
  align-items: center;
  gap: 6px;
  margin: 8px 0 0;
  color: var(--soft);
}
.notice-close {
  flex: none;
  margin-left: auto;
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
  .pq {
    grid-template-columns: repeat(var(--pq-cols, 1), minmax(0, 1fr));
  }
  .rg-table td.quota-cell {
    grid-column: 1 / -1;
  }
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
