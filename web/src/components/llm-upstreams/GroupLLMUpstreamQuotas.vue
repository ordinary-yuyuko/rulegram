<script setup lang="ts">
import { ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { NButton, NSpin, useMessage } from 'naive-ui'
import { deleteLlmUpstreamGroupQuota, listGroupLlmUpstreamQuotas, setLlmUpstreamGroupQuota } from '../../api/gen/sdk.gen'
import type { GroupLlmUpstreamQuota } from '../../api/gen/types.gen'
import { HttpError, unwrap } from '../../api/result'
import {
  UNLIMITED_QUOTA,
  ZERO_QUOTA,
  asQuota,
  describeError,
  emptyQuotaDraft,
  parseQuota,
  quotaDraft,
  quotaErrors,
  quotaLimited,
  quotaText,
  type Quota,
  type QuotaDraft,
  type QuotaErrors,
} from '../../llmUpstreams'
import AppIcon from '../AppIcon.vue'
import SegControl from '../SegControl.vue'
import QuotaLimitInputs from './QuotaLimitInputs.vue'

type Kind = 'follow' | 'unlimited' | 'zero' | 'limited'
const props = defineProps<{ groupId: number }>()

const KINDS: Kind[] = ['follow', 'unlimited', 'zero', 'limited']

const { t, locale } = useI18n()
const message = useMessage()

const items = ref<GroupLlmUpstreamQuota[]>([])
const loaded = ref(false)
const loading = ref(false)
const loadError = ref<string | null>(null)
const busy = ref<number | null>(null)
const rowError = ref<{ id: number; text: string } | null>(null)
const pick = ref<{ id: number; kind: Kind } | null>(null)
const draft = ref<QuotaDraft>(emptyQuotaDraft())
const fieldErrors = ref<QuotaErrors>({})

async function load() {
  loading.value = true
  try {
    items.value = unwrap(await listGroupLlmUpstreamQuotas({ path: { group_id: props.groupId } })).items ?? []
    loadError.value = null
    loaded.value = true
  } catch (err) {
    loadError.value = describeError(t, err).summary
  } finally {
    loading.value = false
  }
}

watch(
  () => props.groupId,
  () => {
    items.value = []
    loaded.value = false
    pick.value = null
    rowError.value = null
    void load()
  },
  { immediate: true },
)

function kindOf(item: GroupLlmUpstreamQuota): Kind {
  if (!item.exception) return 'follow'
  const q = asQuota(item.exception.quota)
  if (q.unit === 'tokens') return 'limited'
  if (q.limit === null) return 'unlimited'
  if (q.limit === 0) return 'zero'
  return 'limited'
}

function selected(item: GroupLlmUpstreamQuota): Kind {
  return pick.value?.id === item.llm_upstream_id ? pick.value.kind : kindOf(item)
}

function picking(item: GroupLlmUpstreamQuota) {
  return pick.value?.id === item.llm_upstream_id ? pick.value.kind : null
}

function kindOptions(item: GroupLlmUpstreamQuota) {
  return KINDS.map((k) => ({ value: k, label: t(`llmUpstreams.groupQuotas.kind.${k}`), testid: `group-llm-quota-${item.llm_upstream_id}-${k}` }))
}

function replace(id: number, next: Partial<GroupLlmUpstreamQuota>) {
  items.value = items.value.map((i) => (i.llm_upstream_id === id ? { ...i, ...next } : i))
}

function openEditor(item: GroupLlmUpstreamQuota) {
  const own = item.exception ? asQuota(item.exception.quota) : null
  const base = asQuota(item.default_quota)
  draft.value =
    own && quotaLimited(own) && (own.unit === 'tokens' || (own.limit ?? 0) > 0)
      ? quotaDraft(own)
      : emptyQuotaDraft(base.unit ?? 'calls', base.period ?? 'week')
  fieldErrors.value = {}
  rowError.value = null
  pick.value = { id: item.llm_upstream_id, kind: 'limited' }
}

async function put(item: GroupLlmUpstreamQuota, quota: Quota) {
  const id = item.llm_upstream_id
  busy.value = id
  rowError.value = null
  fieldErrors.value = {}
  try {
    const ex = unwrap(await setLlmUpstreamGroupQuota({ path: { llm_upstream_id: id, group_id: props.groupId }, body: quota }))
    replace(id, { exception: ex })
    pick.value = null
    message.success(t('llmUpstreams.groupQuotas.saved'))
  } catch (err) {
    rowError.value = { id, text: describeError(t, err, ['limit', 'unit', 'period', 'input_tokens', 'output_tokens', 'cache_tokens', 'body']).summary }
    fieldErrors.value = quotaErrors(t, err, '')
    if (err instanceof HttpError && err.status === 404) await load()
  } finally {
    busy.value = null
  }
}

async function follow(item: GroupLlmUpstreamQuota) {
  const id = item.llm_upstream_id
  busy.value = id
  rowError.value = null
  try {
    const { response } = await deleteLlmUpstreamGroupQuota({ path: { llm_upstream_id: id, group_id: props.groupId } })
    if (response?.status === 204 || response?.status === 404) {
      replace(id, { exception: undefined })
      pick.value = null
      message.success(t('llmUpstreams.groupQuotas.removed'))
    } else {
      rowError.value = { id, text: describeError(t, new HttpError(response?.status ?? 0)).summary }
    }
  } finally {
    busy.value = null
  }
}

function choose(item: GroupLlmUpstreamQuota, kind: Kind) {
  if (busy.value !== null) return
  if (kind === 'limited') { openEditor(item); return; }
  rowError.value = null
  pick.value = kind === kindOf(item) ? null : { id: item.llm_upstream_id, kind }
}

function save(item: GroupLlmUpstreamQuota) {
  const kind = picking(item)
  if (kind === 'follow') return void follow(item)
  if (kind === 'zero' || kind === 'unlimited') return void put(item, kind === 'zero' ? ZERO_QUOTA : UNLIMITED_QUOTA)
  const r = parseQuota(t, { ...draft.value, limited: true }, 'exception')
  if (r.errors) {
    fieldErrors.value = r.errors
    return
  }
  void put(item, r.quota.unit === 'calls' && r.quota.limit === 0 ? ZERO_QUOTA : r.quota)
}
</script>

<template>
  <section
    class="rg-panel"
    data-testid="group-llm-quotas"
    :aria-busy="loading || busy !== null"
  >
    <div class="rg-panel-head">
      <div>
        <h2 class="rg-panel-title">
          <AppIcon
            name="lock"
            :size="16"
          />{{ t('llmUpstreams.groupQuotas.title') }}
        </h2>
        <p class="rg-panel-desc">
          {{ t('llmUpstreams.groupQuotas.desc') }}
        </p>
      </div>
    </div>
    <div
      v-if="loadError"
      class="rg-notice tone-red"
      role="alert"
      data-testid="group-llm-quotas-error"
    >
      <AppIcon
        name="warn"
        :size="16"
      /><span>{{ t('llmUpstreams.groupQuotas.loadFailed') }}</span>
      <NButton
        size="small"
        :loading="loading"
        @click="load"
      >
        {{ t('common.retry') }}
      </NButton>
    </div>
    <div
      v-else-if="!loaded"
      class="rg-more"
    >
      <NSpin size="small" />
    </div>
    <p
      v-else-if="items.length === 0"
      class="gq-empty"
      data-testid="group-llm-quotas-empty"
    >
      {{ t('llmUpstreams.groupQuotas.empty') }}
    </p>
    <ul
      v-else
      class="gq-list"
    >
      <li
        v-for="item in items"
        :key="item.llm_upstream_id"
        class="gq-row"
        :data-testid="`group-llm-quota-${item.llm_upstream_id}`"
      >
        <div class="gq-main">
          <div class="gq-name">
            <b :id="`gq-${item.llm_upstream_id}`">{{ item.llm_upstream_name }}</b>
            <small :data-testid="`group-llm-quota-default-${item.llm_upstream_id}`">{{
              t('llmUpstreams.groupQuotas.defaultIs', { quota: quotaText(t, locale, item.default_quota) })
            }}</small>
          </div>
          <SegControl
            :model-value="selected(item)"
            class="gq-seg"
            :options="kindOptions(item)"
            :aria-labelledby="`gq-${item.llm_upstream_id}`"
            :disabled="busy !== null"
            @update:model-value="(k: Kind) => choose(item, k)"
          />
        </div>
        <div
          v-if="!picking(item) && item.exception && kindOf(item) === 'limited'"
          class="gq-own"
        >
          <span
            class="mono"
            :data-testid="`group-llm-quota-value-${item.llm_upstream_id}`"
          >{{ quotaText(t, locale, item.exception.quota) }}</span>
          <NButton
            size="tiny"
            class="rg-subtle"
            :data-testid="`group-llm-quota-edit-${item.llm_upstream_id}`"
            @click="openEditor(item)"
          >
            {{ t('llmUpstreams.groupQuotas.edit') }}
          </NButton>
        </div>
        <span
          v-if="selected(item) === 'zero' && !picking(item)"
          class="gq-warn"
        ><AppIcon
          name="warn"
          :size="11"
        />{{ t('llmUpstreams.groupQuotas.zeroHint') }}</span>
        <div
          v-if="rowError?.id === item.llm_upstream_id"
          class="rg-notice tone-red"
          role="alert"
          :data-testid="`group-llm-quota-error-${item.llm_upstream_id}`"
        >
          <AppIcon
            name="warn"
            :size="16"
          /><span>{{ rowError.text }}</span>
        </div>
        <form
          v-if="picking(item)"
          class="gq-form"
          :data-testid="`group-llm-quota-form-${item.llm_upstream_id}`"
          @submit.prevent="save(item)"
        >
          <QuotaLimitInputs
            v-if="picking(item) === 'limited'"
            v-model="draft"
            :errors="fieldErrors"
            :prefix="`group-quota-${item.llm_upstream_id}`"
            scope="exception"
          />
          <span
            v-else-if="picking(item) === 'zero'"
            class="gq-warn"
            role="status"
          ><AppIcon
            name="warn"
            :size="11"
          />{{ t('llmUpstreams.groupQuotas.zeroHint') }}</span>
          <div class="rg-form-actions">
            <NButton
              class="rg-subtle"
              size="small"
              :disabled="busy !== null"
              :data-testid="`group-llm-quota-cancel-${item.llm_upstream_id}`"
              @click="pick = null"
            >
              {{ t('common.cancel') }}
            </NButton>
            <NButton
              attr-type="submit"
              type="primary"
              size="small"
              :loading="busy === item.llm_upstream_id"
              :data-testid="`group-llm-quota-save-${item.llm_upstream_id}`"
            >
              {{ t('llmUpstreams.save') }}
            </NButton>
          </div>
        </form>
      </li>
    </ul>
  </section>
</template>

<style scoped>
.gq-list {
  margin: 0;
  padding: 0;
  list-style: none;
}
.gq-row {
  display: grid;
  gap: 8px;
  padding: 11px 15px;
}
.gq-row + .gq-row {
  border-top: 1px solid var(--edge);
}
.gq-main {
  display: grid;
  grid-template-columns: minmax(180px, 1fr) auto;
  align-items: center;
  gap: 10px 18px;
}
.gq-name b {
  display: block;
  color: var(--ink);
}
.gq-name small {
  display: block;
  margin-top: 2px;
  color: var(--muted);
}
.gq-own {
  display: flex;
  align-items: center;
  gap: 8px;
  font-size: 11.5px;
}
.gq-warn {
  display: inline-flex;
  align-items: center;
  gap: 5px;
  color: var(--warning);
  font-size: 11px;
}
.gq-form {
  display: grid;
  gap: 10px;
  padding: 10px 12px;
  border: 1px solid var(--edge);
  border-radius: 6px;
  background: var(--surface-2);
}
.gq-empty {
  padding: 12px 15px;
  color: var(--muted);
  font-size: 12px;
}
@media (max-width: 650px) {
  .gq-main {
    grid-template-columns: 1fr;
  }
}
</style>
