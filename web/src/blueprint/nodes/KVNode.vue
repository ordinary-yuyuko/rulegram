<script setup lang="ts">
import { computed } from 'vue'
import { useI18n } from 'vue-i18n'
import type { NodeProps } from '@xyflow/vue'
import type { KVConfig } from '../config'
import type { CanvasNode } from '../flow'
import { isKVOp, splitAmount } from '../kvOps'
import NodeShell from './NodeShell.vue'

const props = defineProps<NodeProps<CanvasNode>>()
const { t } = useI18n()
const config = computed(() => (props.data.config ?? {}) as Partial<KVConfig>)
const summary = computed(() => {
  const c = config.value
  if (!isKVOp(c.op)) return null
  const label =
    c.op === 'incr' || c.op === 'hash_incr'
      ? t(`blueprintNode.kv.${c.op}`, { n: ((a) => `${a.dec ? '−' : '+'}${a.n}`)(splitAmount(c.amount)) })
      : t(`blueprintEditor.kv.ops.${c.op}`)
  const parts = [c.key, c.member, c.field].filter((x): x is string => typeof x === 'string' && x !== '')
  let args = parts.join(' · ')
  if ((c.op === 'set' || c.op === 'hash_set') && typeof c.value === 'string') args += ` = ${c.value}`
  return { label, args: args.replace(/\r?\n/g, ' ') }
})
</script>

<template>
  <NodeShell
    :id="id"
    :kind="type"
    :name="data.name"
    :ref-name="data.ref"
    :description="data.description"
    :selected="selected"
  >
    <span
      v-if="summary"
      class="bp-node-kv"
      :data-testid="`node-kv-${id}`"
    ><span class="bp-node-kv-op">{{ summary.label }}</span><code
      v-if="config.key"
      class="mono"
      :title="summary.args"
    >{{ summary.args }}</code><span
      v-else
      class="muted"
      :data-testid="`node-kv-empty-${id}`"
    >{{ t('blueprintNode.noKey') }}</span></span>
  </NodeShell>
</template>

<style scoped>
.bp-node-kv {
  display: inline-flex;
  gap: 6px;
  max-width: 100%;
  white-space: nowrap;
}
.bp-node-kv-op {
  flex: none;
  color: var(--kv);
  font-weight: 600;
}
.bp-node-kv code {
  overflow: hidden;
  color: var(--ink);
  font-size: 11px;
  text-overflow: ellipsis;
}
</style>
