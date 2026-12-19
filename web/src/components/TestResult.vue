<script setup lang="ts">
import { computed, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { NButton } from 'naive-ui'
import type { LlmUpstreamTestResult } from '../api/gen/types.gen'
import AppIcon from './AppIcon.vue'

const props = defineProps<{ result: LlmUpstreamTestResult; pickable?: boolean; picking?: boolean }>()
const emit = defineEmits<{ pick: [models: string[]] }>()

const { t } = useI18n()

const picked = ref<string[]>([])
watch(
  () => props.result,
  () => (picked.value = []),
)

const models = computed(() => props.result.models ?? [])

const tone = computed(() => {
  switch (props.result.result) {
    case 'ok':
    case 'no_model_list':
    case 'reachable':
      return 'tone-good'
    case 'cooldown':
    case 'rate_limited':
      return 'tone-warning'
    default:
      return 'tone-red'
  }
})

const headline = computed(() => {
  const r = props.result
  if (r.result === 'timeout_network') return t(r.timed_out ? 'testResult.timeout' : 'testResult.unreachable')
  return t(`testResult.${r.result}`)
})

const hint = computed(() => {
  const r = props.result
  switch (r.result) {
    case 'ok':
      return models.value.length ? t('testResult.okModels', { n: models.value.length }) : t('testResult.noModels')
    case 'no_model_list':
      return t('testResult.no_model_listHint')
    case 'reachable':
      return t('testResult.reachableHint')
    case 'cooldown':
      return t('testResult.cooldownHint', { n: r.retry_after_seconds })
    case 'invalid_key':
      return t('testResult.invalid_keyHint')
    case 'bad_request':
      return t('testResult.bad_requestHint')
    case 'rate_limited':
      return r.retry_after_seconds > 0 ? t('testResult.rateLimitedRetry', { n: r.retry_after_seconds }) : t('testResult.rate_limitedHint')
    case 'upstream_error':
      return t('testResult.upstream_errorHint')
    case 'timeout_network':
      return t(r.timed_out ? 'testResult.timeoutHint' : 'testResult.unreachableHint')
    case 'unparseable':
      return t('testResult.unparseableHint')
  }
  return ''
})

const allPicked = computed(() => models.value.length > 0 && picked.value.length === models.value.length)

function toggleAll() {
  picked.value = allPicked.value ? [] : [...models.value]
}
</script>

<template>
  <div class="test-result" :class="tone" role="status" :data-result="result.result" data-testid="test-result">
    <div class="head">
      <span class="mark"><AppIcon :name="tone === 'tone-good' ? 'check' : tone === 'tone-warning' ? 'clock' : 'warn'" :size="15" /></span>
      <div class="text">
        <strong data-testid="test-headline">{{ headline }}</strong>
        <p>{{ hint }}</p>
      </div>
      <dl class="facts">
        <div v-if="result.duration_ms !== null">
          <dt>{{ t('testResult.duration') }}</dt>
          <dd class="mono">{{ result.duration_ms }} ms</dd>
        </div>
        <div v-if="result.upstream_status !== null">
          <dt>{{ t('testResult.status') }}</dt>
          <dd class="mono">{{ result.upstream_status }}</dd>
        </div>
      </dl>
    </div>
    <div v-if="result.detail" class="detail">
      <span>{{ t(result.result === 'unparseable' ? 'testResult.reasonCode' : 'testResult.detail') }}</span>
      <pre class="mono" data-testid="test-detail">{{ result.detail }}</pre>
    </div>
    <div v-if="result.result === 'ok' && models.length" class="models">
      <div v-if="pickable" class="models-head">
        <div>
          <b>{{ t('testResult.pickTitle') }}</b>
          <small>{{ t('testResult.pickHint') }}</small>
        </div>
        <NButton size="small" class="rg-subtle" data-testid="pick-all" @click="toggleAll">
          {{ t(allPicked ? 'testResult.pickNone' : 'testResult.pickAll') }}
        </NButton>
      </div>
      <ul :class="{ pickable }">
        <li v-for="m in models" :key="m">
          <label v-if="pickable" class="model">
            <input v-model="picked" type="checkbox" :value="m" :data-testid="`pick-${m}`" />
            <span class="mono">{{ m }}</span>
          </label>
          <span v-else class="model mono">{{ m }}</span>
        </li>
      </ul>
      <div v-if="pickable" class="models-foot">
        <NButton
          type="primary"
          size="small"
          :disabled="picked.length === 0 || picking"
          :loading="picking"
          data-testid="create-presets"
          @click="emit('pick', [...picked])"
        >
          {{ t('testResult.createPresets', { n: picked.length }) }}
        </NButton>
      </div>
    </div>
  </div>
</template>

<style scoped>
.test-result {
  border: 1px solid color-mix(in srgb, var(--tone) 30%, var(--edge));
  border-radius: 6px;
  background: color-mix(in srgb, var(--tone) 6%, var(--surface));
  overflow: hidden;
  animation: enter 0.15s ease-out;
}
.head {
  display: grid;
  grid-template-columns: auto minmax(0, 1fr) auto;
  align-items: start;
  gap: 10px;
  padding: 10px 12px;
}
.mark {
  display: grid;
  place-items: center;
  width: 26px;
  height: 26px;
  border-radius: 5px;
  color: var(--tone);
  background: color-mix(in srgb, var(--tone) 12%, var(--surface));
  border: 1px solid color-mix(in srgb, var(--tone) 30%, var(--edge));
}
.text strong {
  display: block;
  color: var(--tone);
  font-size: 13px;
  font-weight: 650;
}
.text p {
  color: var(--soft);
  font-size: 12px;
  margin-top: 2px;
}
.facts {
  display: flex;
  gap: 16px;
}
.facts dt {
  color: var(--muted);
  font-size: 10px;
}
.facts dd {
  color: var(--ink);
  font-size: 12px;
  font-variant-numeric: tabular-nums;
}
.detail {
  padding: 0 12px 10px 48px;
}
.detail span {
  color: var(--muted);
  font-size: 10px;
}
.detail pre {
  margin: 3px 0 0;
  padding: 7px 9px;
  border: 1px solid var(--edge);
  border-radius: 5px;
  background: var(--bg);
  color: var(--soft);
  font-size: 11px;
  white-space: pre-wrap;
  overflow-wrap: anywhere;
  max-height: 140px;
  overflow: auto;
}
.models {
  border-top: 1px solid color-mix(in srgb, var(--tone) 20%, var(--edge));
  background: var(--surface);
}
.models-head,
.models-foot {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 10px;
  padding: 8px 12px;
}
.models-head b {
  display: block;
  font-size: 12px;
  font-weight: 600;
}
.models-head small {
  color: var(--muted);
  font-size: 11px;
}
.models-foot {
  justify-content: flex-end;
  border-top: 1px solid var(--edge);
}
ul {
  list-style: none;
  margin: 0;
  padding: 8px 12px;
  display: flex;
  flex-wrap: wrap;
  gap: 5px;
  max-height: 220px;
  overflow: auto;
}
ul.pickable {
  padding-top: 0;
}
.model {
  display: inline-flex;
  align-items: center;
  gap: 6px;
  padding: 3px 8px;
  border: 1px solid var(--edge);
  border-radius: 4px;
  background: var(--surface-2);
  color: var(--soft);
  font-size: 11px;
}
label.model {
  cursor: pointer;
  transition: border-color 0.16s, background-color 0.16s;
}
label.model:hover {
  background: var(--hover);
}
label.model:has(input:checked) {
  border-color: color-mix(in srgb, var(--accent) 45%, var(--edge));
  background: var(--accent-soft);
  color: var(--accent);
}
label.model input {
  margin: 0;
  accent-color: var(--accent);
}
@keyframes enter {
  from {
    opacity: 0;
    transform: translateY(-5px);
  }
}
@media (prefers-reduced-motion: reduce) {
  .test-result {
    animation: none;
  }
}
@media (max-width: 650px) {
  .head {
    grid-template-columns: auto minmax(0, 1fr);
  }
  .facts {
    grid-column: 2;
  }
  .detail {
    padding-left: 12px;
  }
}
</style>
