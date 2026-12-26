<script setup lang="ts">
import { computed, onBeforeUnmount, useId } from 'vue'
import { useI18n } from 'vue-i18n'
import AppIcon from '../../components/AppIcon.vue'
import LabelsInput from '../../components/LabelsInput.vue'
import type { AddLabelsConfig } from '../config'
import { fieldIssues, issuesUnder, type Issue } from '../issues'
import FieldIssues from './FieldIssues.vue'
import { usePendingInput } from '../context'

const props = defineProps<{ config: AddLabelsConfig; issues?: Issue[]; warnings?: Issue[]; readonly?: boolean; maxLabels: number; maxLength: number }>()
const emit = defineEmits<{ update: [config: AddLabelsConfig] }>()
const { t } = useI18n()

const labels = computed(() => props.config.labels ?? [])
const notKept = computed(() => (props.warnings ?? []).some((w) => w.code === 'labels_not_kept'))
const listIssues = computed(() => fieldIssues(props.issues, 'config/labels'))
const itemIssues = computed(() =>
  issuesUnder(props.issues, 'config/labels')
    .filter((i) => i.path !== 'config/labels')
    .map((i) => ({ ...i, index: Number(i.path.split('/')[2]) })),
)
const pending = usePendingInput()
const pendingId = useId()
onBeforeUnmount(() => pending?.(`${pendingId}:labels`, null))
const otherIssues = computed(() => issuesUnder(props.issues, 'config').filter((i) => !i.path.startsWith('config/labels')))
</script>

<template>
  <div class="bp-fields">
    <div class="rg-field">
      <span
        id="bp-add-labels"
        class="label"
      >{{ t('blueprintEditor.addLabels.labels') }}</span>
      <LabelsInput
        :value="labels"
        :max="maxLabels"
        :max-length="maxLength"
        :disabled="readonly"
        :invalid="listIssues.length + itemIssues.length > 0"
        :label="t('blueprintEditor.addLabels.labels')"
        describedby="bp-add-labels-hint"
        testid="add-labels"
        @update="(v) => emit('update', { ...config, labels: v })"
        @problem="(p) => pending?.(`${pendingId}:labels`, p)"
      />
      <span
        id="bp-add-labels-hint"
        class="hint"
      >{{ t('blueprintEditor.addLabels.hint', { n: maxLabels, len: maxLength }) }}</span>
      <FieldIssues
        :codes="listIssues"
        data-testid="add-labels-issues"
      />
      <div
        v-for="(i, k) in itemIssues"
        :key="k"
        class="bp-label-issue"
        :data-testid="`add-labels-issue-${i.index}`"
      >
        <code class="bp-label-ref mono">{{ labels[i.index] || `#${i.index + 1}` }}</code>
        <FieldIssues :codes="[i]" />
      </div>
    </div>
    <p
      v-if="notKept"
      class="rg-fieldset-warn"
      role="status"
      data-testid="labels-not-kept"
    >
      <AppIcon
        name="warn"
        :size="12"
      />{{ t('blueprintEditor.addLabels.notKept') }}
    </p>
    <FieldIssues :codes="otherIssues" />
  </div>
</template>

<style scoped>
.bp-label-issue {
  display: flex;
  align-items: baseline;
  gap: 6px;
  min-width: 0;
}
.bp-label-ref {
  flex: none;
  max-width: 50%;
  overflow: hidden;
  padding: 0 4px;
  border-radius: 3px;
  background: color-mix(in srgb, var(--red) 12%, transparent);
  color: var(--red);
  font-size: 11px;
  text-overflow: ellipsis;
  white-space: pre;
}
.bp-label-issue .error {
  margin: 0;
}
</style>
