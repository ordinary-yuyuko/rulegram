<script setup lang="ts">
import { computed, useId } from 'vue'
import { useI18n } from 'vue-i18n'
import type { BlueprintLimits } from '../../api/gen/types.gen'
import AppIcon from '../../components/AppIcon.vue'
import type { KVConfig } from '../config'
import ExprInput from '../ExprInput.vue'
import type { Scope } from '../expr/complete'
import { fieldIssues, issuesUnder, type Issue } from '../issues'
import { useIssueText } from '../text'
import FieldIssues from './FieldIssues.vue'

type Args = 'key' | 'keyMember' | 'keyField' | 'keyFieldValue' | 'keyFieldIncrement' | 'keyIncrement' | 'keySeconds' | 'set'

interface CommandRow {
  name: string
  args: Args
  result: string
}

const READ: CommandRow[] = [
  { name: 'GET', args: 'key', result: 'exists value number bool' },
  { name: 'EXISTS', args: 'key', result: 'value' },
  { name: 'TTL', args: 'key', result: 'value' },
  { name: 'SISMEMBER', args: 'keyMember', result: 'value' },
  { name: 'SCARD', args: 'key', result: 'value' },
  { name: 'HGET', args: 'keyField', result: 'exists value number bool' },
  { name: 'HEXISTS', args: 'keyField', result: 'value' },
  { name: 'HLEN', args: 'key', result: 'value' },
]

const WRITE: CommandRow[] = [
  { name: 'SET', args: 'set', result: 'ok' },
  { name: 'DEL', args: 'key', result: 'value' },
  { name: 'INCR', args: 'key', result: 'value' },
  { name: 'DECR', args: 'key', result: 'value' },
  { name: 'INCRBY', args: 'keyIncrement', result: 'value' },
  { name: 'DECRBY', args: 'keyIncrement', result: 'value' },
  { name: 'EXPIRE', args: 'keySeconds', result: 'value' },
  { name: 'PERSIST', args: 'key', result: 'value' },
  { name: 'SADD', args: 'keyMember', result: 'value' },
  { name: 'SREM', args: 'keyMember', result: 'value' },
  { name: 'HSET', args: 'keyFieldValue', result: 'value' },
  { name: 'HDEL', args: 'keyField', result: 'value' },
  { name: 'HINCRBY', args: 'keyFieldIncrement', result: 'value' },
]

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
const { t } = useI18n()
const issueText = useIssueText()
const id = useId()

const write = computed(() => props.kind === 'kv_write')
const rows = computed(() => (write.value ? WRITE : READ))
const command = computed(() => (typeof props.config.command === 'string' ? props.config.command : ''))
const commandIssues = computed(() => fieldIssues(props.issues, 'config/command'))
const commandWarnings = computed(() => fieldIssues(props.warnings, 'config/command'))
const waitIssues = computed(() => fieldIssues(props.issues, 'config/max_wait'))
const otherIssues = computed(() => issuesUnder(props.issues, 'config').filter((i) => i.path !== 'config/command' && i.path !== 'config/max_wait'))
const min = computed(() => props.limits?.kv_max_wait_min ?? 1)
const max = computed(() => props.limits?.kv_max_wait_max ?? 60)

function set(patch: Record<string, unknown>) {
  emit('update', { ...props.config, ...patch })
}

function setWait(v: string) {
  const n = Number(v)
  if (v.trim() === '' || !Number.isFinite(n)) return
  set({ max_wait: Math.trunc(n) })
}
</script>

<template>
  <div class="bp-fields">
    <div class="rg-field">
      <span :id="`${id}-label`" class="label">{{ t('blueprintEditor.kv.command') }}</span>
      <ExprInput
        :model-value="command"
        template
        :scope="scope"
        :errors="commandIssues"
        :warnings="commandWarnings"
        :readonly="readonly"
        :invalid="commandIssues.length > 0"
        :labelledby="`${id}-label`"
        :describedby="`${id}-hint`"
        data-testid="kv-command"
        @update:model-value="(v: string) => set({ command: v })"
      />
      <span :id="`${id}-hint`" class="hint" data-testid="kv-command-hint">{{ t('blueprintEditor.kv.commandHint') }}</span>
      <FieldIssues :codes="commandIssues" :source="command" data-testid="kv-command-issues" />
      <ul v-if="commandWarnings.length" class="bp-warnings" data-testid="kv-command-warnings">
        <li v-for="(w, i) in commandWarnings" :key="i"><AppIcon name="warn" :size="12" />{{ issueText.warning(w) }}</li>
      </ul>
    </div>
    <p v-if="write" class="bp-kv-note" data-testid="kv-presence-note">{{ t('blueprintEditor.kv.presence') }}</p>
    <details class="bp-kv-commands" data-testid="kv-commands">
      <summary>{{ t(write ? 'blueprintEditor.kv.writeCommands' : 'blueprintEditor.kv.readCommands') }}</summary>
      <div class="bp-kv-scroll">
        <table class="bp-kv-table">
          <thead>
            <tr>
              <th scope="col">{{ t('blueprintEditor.kv.colCommand') }}</th>
              <th scope="col">{{ t('blueprintEditor.kv.colArgs') }}</th>
              <th scope="col">{{ t('blueprintEditor.kv.colResult') }}</th>
            </tr>
          </thead>
          <tbody>
            <tr v-for="r in rows" :key="r.name">
              <td class="mono">{{ r.name }}</td>
              <td>{{ t(`blueprintEditor.kv.args.${r.args}`) }}</td>
              <td class="mono">{{ r.result }}</td>
            </tr>
          </tbody>
        </table>
      </div>
      <p class="bp-kv-foot">{{ t(write ? 'blueprintEditor.kv.writeFoot' : 'blueprintEditor.kv.readFoot') }}</p>
    </details>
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
        />
        <span class="muted">{{ t('blueprintEditor.kv.seconds') }}</span>
      </span>
      <span :id="`${id}-wait`" class="hint" data-testid="kv-max-wait-hint">{{ t('blueprintEditor.kv.maxWaitHint', { min, max }) }}</span>
      <FieldIssues :codes="waitIssues" data-testid="kv-max-wait-issues" />
    </label>
    <FieldIssues :codes="otherIssues" />
  </div>
</template>

<style scoped>
.bp-kv-note {
  padding-left: 8px;
  border-left: 2px solid color-mix(in srgb, var(--kv) 45%, transparent);
  color: var(--soft);
  font-size: 11px;
  line-height: 1.45;
}
.bp-kv-commands {
  color: var(--soft);
  font-size: 11px;
}
.bp-kv-commands summary {
  color: var(--muted);
  cursor: pointer;
}
.bp-kv-scroll {
  margin-top: 6px;
  overflow-x: auto;
  border: 1px solid var(--edge);
  border-radius: 5px;
  background: var(--surface);
}
.bp-kv-table {
  width: 100%;
  border-collapse: collapse;
  font-size: 11px;
  line-height: 1.45;
}
.bp-kv-table th {
  padding: 4px 9px;
  color: var(--muted);
  font-size: 10px;
  font-weight: 500;
  letter-spacing: 0.03em;
  text-align: left;
  white-space: nowrap;
}
.bp-kv-table td {
  padding: 4px 9px;
  border-top: 1px solid var(--edge);
  color: var(--soft);
  vertical-align: top;
}
.bp-kv-table td:first-child {
  color: var(--ink);
  white-space: nowrap;
}
.bp-kv-table td:last-child {
  color: var(--muted);
}
.bp-kv-foot {
  margin-top: 5px;
  color: var(--muted);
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
