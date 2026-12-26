<script setup lang="ts">
import { computed, useId } from 'vue'
import { useI18n } from 'vue-i18n'
import type { BlueprintLimits } from '../../api/gen/types.gen'
import AppIcon from '../../components/AppIcon.vue'
import type { KVConfig, KVExpiry, KVIf, KVOp } from '../config'
import ExprInput from '../ExprInput.vue'
import type { Scope } from '../expr/complete'
import { fieldIssues, issuesUnder, type Issue } from '../issues'
import { changeOp, joinAmount, KV_GROUPS, KV_TEXT_FIELDS, KV_OPS, opOf, opsFor, setExpiry, setIf, splitAmount, type KVTextField } from '../kvOps'
import { useIssueText } from '../text'
import FieldIssues from './FieldIssues.vue'
import SegControl from '../../components/SegControl.vue'

const props = defineProps<{
  kind: 'kv_read' | 'kv_write'
  config: Partial<KVConfig>
  issues?: Issue[]
  warnings?: Issue[]
  scope?: Scope
  readonly?: boolean
  limits?: Partial<BlueprintLimits>
}>()
const emit = defineEmits<{ update: [config: Record<string, unknown>] }>()
const IFS: KVIf[] = ['always', 'absent', 'present']
const EXPIRIES: KVExpiry[] = ['clear', 'keep', 'seconds']
const OWN = new Set(['config/op', 'config/if', 'config/expiry', 'config/max_wait', 'config/key', 'config/member', 'config/field', 'config/value', 'config/amount', 'config/seconds', 'config/expires_in'])

const { t } = useI18n()
const issueText = useIssueText()
const id = useId()

const write = computed(() => props.kind === 'kv_write')
const op = computed(() => opOf(props.config, write.value))
const spec = computed(() => KV_OPS[op.value])
const groups = computed(() => KV_GROUPS.map((g) => ({ g, ops: opsFor(write.value, g) })))
const full = computed<KVConfig>(() => changeOp(props.config, op.value))
const amount = computed(() => splitAmount(full.value.amount))

const errs = (path: string) => fieldIssues(props.issues, path)
const warns = (path: string) => fieldIssues(props.warnings, path)
const text = (f: KVTextField) => {
  const v = props.config[f]
  return typeof v === 'string' ? v : ''
}
const opIssues = computed(() => errs('config/op'))
const waitIssues = computed(() => errs('config/max_wait'))
const otherIssues = computed(() => issuesUnder(props.issues, 'config').filter((i) => !OWN.has(i.path)))
const TEXT_PATHS = new Set(KV_TEXT_FIELDS.map((f) => `config/${f}`))
const nodeWarnings = computed(() => issuesUnder(props.warnings, 'config').filter((w) => !TEXT_PATHS.has(w.path)))
const shift = (list: Issue[]) => (amount.value.dec ? list.map((i) => ({ ...i, from: i.from === undefined ? undefined : Math.max(i.from - 1, 0), to: i.to === undefined ? undefined : Math.max(i.to - 1, 0) })) : list)
const min = computed(() => props.limits?.kv_max_wait_min ?? 1)
const max = computed(() => props.limits?.kv_max_wait_max ?? 60)

function emitConfig(c: KVConfig) {
  emit('update', { ...c })
}

function pick(next: KVOp) {
  emitConfig(changeOp(props.config, next))
}

function setText(f: KVTextField, v: string) {
  emitConfig({ ...full.value, [f]: v })
}

function setAmount(dec: boolean, n: string) {
  setText('amount', joinAmount({ dec, n }))
}

function setWait(v: string) {
  const n = Number(v)
  if (v.trim() === '' || !Number.isFinite(n)) return
  emitConfig({ ...full.value, max_wait: Math.trunc(n) })
}

const resultRows = computed(() =>
  spec.value.result.map((f) => ({
    field: f,
    text:
      f === 'full'
        ? t('blueprintEditor.kv.resFull')
        : op.value === 'get' || op.value === 'hash_get'
          ? t(`blueprintEditor.kv.resRead.${f}`)
          : t(`blueprintEditor.kv.res.${op.value}`),
  })),
)
</script>

<template>
  <div class="bp-fields">
    <div class="rg-field">
      <label
        :for="`${id}-op`"
        class="label"
      >{{ t('blueprintEditor.kv.op') }}</label>
      <select
        :id="`${id}-op`"
        class="rg-input"
        :value="op"
        :disabled="readonly"
        :aria-invalid="opIssues.length > 0"
        :aria-describedby="`${id}-op-hint`"
        data-testid="kv-op"
        @change="pick(($event.target as HTMLSelectElement).value as KVOp)"
      >
        <optgroup
          v-for="x in groups"
          :key="x.g"
          :label="t(`blueprintEditor.kv.groups.${x.g}`)"
        >
          <option
            v-for="o in x.ops"
            :key="o"
            :value="o"
          >
            {{ t(`blueprintEditor.kv.ops.${o}`) }}
          </option>
        </optgroup>
      </select>
      <span
        :id="`${id}-op-hint`"
        class="hint"
        data-testid="kv-op-hint"
      >
        {{ t(`blueprintEditor.kv.opDesc.${op}`) }}
        <span class="bp-kv-cmd">{{ t('blueprintEditor.kv.asCommand') }} <code class="mono">{{ spec.command }}</code></span>
      </span>
      <FieldIssues
        :codes="opIssues"
        data-testid="kv-op-issues"
      />
    </div>

    <div
      v-for="f in spec.fields"
      :key="f"
      class="rg-field"
      :data-testid="`kv-field-${f}`"
    >
      <span
        :id="`${id}-${f}`"
        class="label"
      >{{ t(`blueprintEditor.kv.fields.${f}`) }}</span>
      <div
        v-if="f === 'amount'"
        class="bp-kv-amount"
      >
        <SegControl
          :model-value="amount.dec ? 'dec' : 'inc'"
          :options="(['inc', 'dec'] as const).map((d) => ({ value: d, label: t(`blueprintEditor.kv.${d}`), testid: `kv-${d}` }))"
          :aria-label="t('blueprintEditor.kv.direction')"
          :disabled="readonly"
          @update:model-value="(d: string) => setAmount(d === 'dec', amount.n)"
        />
        <ExprInput
          class="bp-kv-grow"
          :model-value="amount.n"
          template
          single
          :scope="scope"
          :errors="shift(errs('config/amount'))"
          :warnings="shift(warns('config/amount'))"
          :readonly="readonly"
          :invalid="errs('config/amount').length > 0"
          :labelledby="`${id}-${f}`"
          data-testid="kv-amount"
          @update:model-value="(v: string) => setAmount(amount.dec, v)"
        />
      </div>
      <ExprInput
        v-else
        :model-value="text(f)"
        template
        :single="f !== 'value'"
        :scope="scope"
        :errors="errs(`config/${f}`)"
        :warnings="warns(`config/${f}`)"
        :readonly="readonly"
        :invalid="errs(`config/${f}`).length > 0"
        :labelledby="`${id}-${f}`"
        :describedby="f === 'key' || f === 'seconds' ? `${id}-${f}-hint` : undefined"
        :data-testid="`kv-${f}`"
        @update:model-value="(v: string) => setText(f, v)"
      />
      <span
        v-if="f === 'key'"
        :id="`${id}-${f}-hint`"
        class="hint"
      >{{ t('blueprintEditor.kv.keyHint') }}</span>
      <span
        v-else-if="f === 'seconds'"
        :id="`${id}-${f}-hint`"
        class="hint"
      >{{ t('blueprintEditor.kv.expireHint') }}</span>
      <FieldIssues
        :codes="errs(`config/${f}`)"
        :source="text(f)"
        :data-testid="`kv-${f}-issues`"
      />
      <ul
        v-if="warns(`config/${f}`).length"
        class="bp-warnings"
        :data-testid="`kv-${f}-warnings`"
      >
        <li
          v-for="(w, i) in warns(`config/${f}`)"
          :key="i"
        >
          <AppIcon
            name="warn"
            :size="12"
          />{{ issueText.warning(w) }}
        </li>
      </ul>
    </div>

    <template v-if="op === 'set'">
      <fieldset class="rg-field bp-kv-set">
        <legend class="label">
          {{ t('blueprintEditor.kv.if') }}
        </legend>
        <SegControl
          :model-value="config.if ?? 'always'"
          :options="IFS.map((c) => ({ value: c, label: t(`blueprintEditor.kv.ifs.${c}`), testid: `kv-if-${c}` }))"
          :aria-label="t('blueprintEditor.kv.if')"
          :disabled="readonly"
          @update:model-value="(c) => emitConfig(setIf(full, c))"
        />
        <FieldIssues :codes="errs('config/if')" />
      </fieldset>
      <fieldset class="rg-field bp-kv-set">
        <legend class="label">
          {{ t('blueprintEditor.kv.expiry') }}
        </legend>
        <SegControl
          :model-value="config.expiry ?? 'clear'"
          :options="EXPIRIES.map((x) => ({ value: x, label: t(`blueprintEditor.kv.expiries.${x}`), testid: `kv-expiry-${x}` }))"
          :aria-label="t('blueprintEditor.kv.expiry')"
          :disabled="readonly"
          @update:model-value="(x) => emitConfig(setExpiry(full, x))"
        />
        <span
          v-if="config.expiry === 'seconds'"
          class="bp-kv-after"
        >
          <ExprInput
            class="bp-kv-grow"
            :model-value="text('expires_in')"
            template
            single
            :scope="scope"
            :errors="errs('config/expires_in')"
            :warnings="warns('config/expires_in')"
            :readonly="readonly"
            :invalid="errs('config/expires_in').length > 0"
            :labelledby="`${id}-expires`"
            data-testid="kv-expires_in"
            @update:model-value="(v: string) => setText('expires_in', v)"
          />
          <span
            :id="`${id}-expires`"
            class="muted"
          >{{ t('blueprintEditor.kv.expiresAfter') }}</span>
        </span>
        <span class="hint">{{ t('blueprintEditor.kv.expiryHint') }}</span>
        <FieldIssues
          :codes="[...errs('config/expiry'), ...errs('config/expires_in')]"
          :source="text('expires_in')"
          data-testid="kv-expires_in-issues"
        />
      </fieldset>
    </template>

    <div
      class="bp-kv-result"
      data-testid="kv-result"
    >
      <span class="bp-kv-result-head">{{ t('blueprintEditor.kv.resultTitle') }}</span>
      <dl>
        <template
          v-for="r in resultRows"
          :key="r.field"
        >
          <dt class="mono">
            {{ r.field }}
          </dt>
          <dd>{{ r.text }}</dd>
        </template>
      </dl>
    </div>

    <ul
      v-if="nodeWarnings.length"
      class="bp-warnings"
      data-testid="kv-warnings"
    >
      <li
        v-for="(w, i) in nodeWarnings"
        :key="i"
      >
        <AppIcon
          name="warn"
          :size="12"
        />{{ issueText.warning(w) }}
      </li>
    </ul>
    <p
      v-if="write"
      class="bp-kv-note"
      data-testid="kv-presence-note"
    >
      {{ t('blueprintEditor.kv.presence') }}
    </p>
    <label class="rg-field">
      <span class="label">{{ t('blueprintEditor.kv.maxWait') }}</span>
      <span class="bp-kv-wait">
        <input
          class="rg-input bp-short mono"
          type="number"
          :min="min"
          :max="max"
          step="1"
          :value="config.max_wait ?? 10"
          :disabled="readonly"
          :aria-invalid="waitIssues.length > 0"
          :aria-describedby="`${id}-wait`"
          data-testid="kv-max-wait"
          @input="setWait(($event.target as HTMLInputElement).value)"
          @blur="($event.target as HTMLInputElement).value.trim() === '' && (($event.target as HTMLInputElement).value = String(config.max_wait ?? 10))"
        >
        <span class="muted">{{ t('blueprintEditor.kv.seconds') }}</span>
      </span>
      <span
        :id="`${id}-wait`"
        class="hint"
        data-testid="kv-max-wait-hint"
      >{{ t('blueprintEditor.kv.maxWaitHint', { min, max }) }}</span>
      <FieldIssues
        :codes="waitIssues"
        data-testid="kv-max-wait-issues"
      />
    </label>
    <FieldIssues :codes="otherIssues" />
  </div>
</template>

<style scoped>
.bp-kv-cmd {
  margin-left: 4px;
  white-space: nowrap;
}
.bp-kv-cmd code {
  padding: 0 4px;
  border-radius: 3px;
  background: var(--surface-2);
  color: var(--soft);
  font-size: 10px;
}
.bp-kv-amount,
.bp-kv-after {
  display: flex;
  align-items: center;
  gap: 7px;
}
.bp-kv-amount .rg-seg {
  flex: none;
}
.bp-kv-grow {
  flex: 1;
  min-width: 0;
}
.bp-kv-set {
  min-width: 0;
  margin: 0;
  padding: 0;
  border: 0;
}
.bp-kv-set .rg-seg {
  flex-wrap: wrap;
  justify-self: start;
}
.bp-kv-result {
  display: grid;
  gap: 5px;
  padding: 7px 9px;
  border-left: 2px solid color-mix(in srgb, var(--kv) 45%, transparent);
  border-radius: 0 5px 5px 0;
  background: color-mix(in srgb, var(--kv) 6%, transparent);
  font-size: 11px;
  line-height: 1.45;
}
.bp-kv-result-head {
  color: var(--muted);
  font-size: 10px;
  font-weight: 550;
  letter-spacing: 0.03em;
}
.bp-kv-result dl {
  display: grid;
  grid-template-columns: auto 1fr;
  gap: 3px 10px;
  margin: 0;
}
.bp-kv-result dt {
  color: var(--ink);
}
.bp-kv-result dd {
  margin: 0;
  color: var(--soft);
}
.bp-kv-note {
  padding-left: 8px;
  border-left: 2px solid color-mix(in srgb, var(--kv) 45%, transparent);
  color: var(--soft);
  font-size: 11px;
  line-height: 1.45;
}
.bp-kv-wait {
  display: flex;
  align-items: center;
  gap: 7px;
}
.bp-kv-wait .rg-input {
  width: 92px;
}
</style>
