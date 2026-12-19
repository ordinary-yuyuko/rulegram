<script setup lang="ts">
import { useI18n } from 'vue-i18n'
import type { RecordConfig } from '../config'
import { fieldIssues, type Issue } from '../issues'
import FieldIssues from './FieldIssues.vue'

const props = defineProps<{ config: RecordConfig; issues?: Issue[]; readonly?: boolean; maxLabel?: number }>()
const emit = defineEmits<{ update: [config: RecordConfig] }>()
const { t } = useI18n()

function setLabel(v: string) {
  emit('update', { ...props.config, label: v === '' ? null : v })
}
</script>

<template>
  <div class="bp-fields">
    <label class="rg-field">
      <span class="label">{{ t('blueprintEditor.record.label') }}</span>
      <input
        class="rg-input"
        :value="config.label ?? ''"
        :maxlength="maxLabel"
        :disabled="readonly"
        :aria-invalid="fieldIssues(issues, 'config/label').length > 0"
        data-testid="record-label"
        @input="setLabel(($event.target as HTMLInputElement).value)"
      />
      <span class="hint">{{ t('blueprintEditor.record.labelHint') }}</span>
      <FieldIssues :codes="fieldIssues(issues, 'config/label')" />
    </label>
  </div>
</template>
