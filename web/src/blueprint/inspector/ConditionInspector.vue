<script setup lang="ts">
import { useI18n } from 'vue-i18n'
import type { ConditionConfig } from '../config'
import { fieldIssues, type Issue } from '../issues'
import FieldIssues from './FieldIssues.vue'

const props = defineProps<{ config: ConditionConfig; issues?: Issue[]; readonly?: boolean }>()
const emit = defineEmits<{ update: [config: ConditionConfig] }>()
const { t } = useI18n()

function setExpr(v: string) {
  emit('update', { ...props.config, expr: v })
}
</script>

<template>
  <div class="bp-fields">
    <label class="rg-field">
      <span class="label">{{ t('blueprintEditor.condition.expr') }}</span>
      <textarea
        class="rg-input bp-expr"
        :value="config.expr ?? ''"
        :disabled="readonly"
        spellcheck="false"
        autocapitalize="off"
        autocomplete="off"
        :aria-invalid="fieldIssues(issues, 'config/expr').length > 0"
        aria-describedby="bp-expr-hint"
        data-testid="condition-expr"
        @input="setExpr(($event.target as HTMLTextAreaElement).value)"
      />
      <span id="bp-expr-hint" class="hint">{{ t('blueprintEditor.condition.exprHint') }}</span>
      <FieldIssues :codes="fieldIssues(issues, 'config/expr')" />
    </label>
  </div>
</template>
