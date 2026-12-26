<script setup lang="ts">
import { computed } from 'vue'
import { useI18n } from 'vue-i18n'
import type { NodeProps } from '@xyflow/vue'
import AppIcon from '../../components/AppIcon.vue'
import { duration, type DmAdminsConfig, type MuteConfig, type SendMessageConfig } from '../config'
import { useCanvas } from '../context'
import type { CanvasNode } from '../flow'
import { useIssueText } from '../text'
import NodeShell from './NodeShell.vue'

const props = defineProps<NodeProps<CanvasNode>>()
const { t } = useI18n()
const canvas = useCanvas()
const issueText = useIssueText()

const summary = computed(() => {
  if (props.type !== 'mute') return ''
  const seconds = (props.data.config as MuteConfig | undefined)?.seconds
  if (typeof seconds !== 'number') return ''
  const d = duration(seconds)
  return t(`blueprintEditor.action.duration.${d.unit}`, { n: d.n })
})

const writes = computed(() => props.type === 'send_message' || props.type === 'dm_admins')
const text = computed(() => {
  const v = (props.data.config as { text?: unknown } | undefined)?.text
  return typeof v === 'string' ? v : ''
})
const firstLine = computed(() => text.value.split('\n')[0])

const deleteAfter = computed(() => {
  if (props.type !== 'send_message') return 0
  const n = (props.data.config as Partial<SendMessageConfig> | undefined)?.delete_after
  return typeof n === 'number' && n > 0 ? n : 0
})

const recipients = computed(() => {
  if (props.type !== 'dm_admins') return ''
  const c = (props.data.config ?? {}) as Partial<DmAdminsConfig>
  if (c.to === 'admins') return t('blueprintEditor.action.toAdmins')
  if (c.to === 'selected') return t('blueprintEditor.action.summarySelected', { n: c.selected?.length ?? 0 })
  return t('blueprintEditor.action.toOwner')
})

const emptyWarning = computed(() => canvas.nodeWarnings(props.id).find((w) => w.code === 'message_empty'))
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
      :data-testid="`action-summary-${id}`"
    >{{ summary }}</span>
    <span
      v-else-if="writes"
      class="bp-node-text"
      :data-testid="`action-summary-${id}`"
    >
      <span
        v-if="recipients"
        class="bp-node-to"
      >{{ recipients }}</span>
      <code
        v-if="firstLine"
        class="bp-node-tpl mono"
        :title="text"
        :data-testid="`node-text-${id}`"
      >{{ firstLine }}</code>
      <span
        v-else-if="emptyWarning"
        class="bp-node-warn"
        :data-testid="`node-warning-${id}`"
      ><AppIcon
        name="warn"
        :size="10"
      />{{ issueText.warning(emptyWarning) }}</span>
      <span
        v-else
        class="bp-node-empty"
        :data-testid="`node-text-${id}`"
      >{{ t('blueprintNode.noText') }}</span>
      <span
        v-if="deleteAfter"
        class="bp-node-del"
      >{{ t('blueprintEditor.action.summaryDelete', { n: deleteAfter }) }}</span>
    </span>
  </NodeShell>
</template>

<style scoped>
.bp-node-text {
  display: flex;
  gap: 5px;
  min-width: 0;
}
.bp-node-to {
  flex: none;
  color: var(--soft);
}
.bp-node-tpl {
  min-width: 0;
  overflow: hidden;
  color: var(--ink);
  font-size: 11px;
  text-overflow: ellipsis;
  white-space: nowrap;
}
.bp-node-empty {
  color: var(--muted);
}
.bp-node-del {
  flex: none;
  color: var(--muted);
}
.bp-node-warn {
  display: flex;
  align-items: center;
  gap: 3px;
  min-width: 0;
  overflow: hidden;
  color: var(--warning);
  font-size: 10px;
  text-overflow: ellipsis;
  white-space: nowrap;
}
</style>
