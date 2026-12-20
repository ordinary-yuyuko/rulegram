<script setup lang="ts">
import { useI18n } from 'vue-i18n'
import type { ConditionConfig } from '../config'
import AppIcon from '../../components/AppIcon.vue'
import { fieldIssues, type Issue } from '../issues'
import { useIssueText } from '../text'
import FieldIssues from './FieldIssues.vue'

const props = defineProps<{ config: ConditionConfig; issues?: Issue[]; warnings?: Issue[]; readonly?: boolean }>()
const issueText = useIssueText()

function sliceOf(w: Issue) {
  if (w.from === undefined || w.to === undefined || w.to <= w.from) return ''
  return (props.config.expr ?? '').slice(w.from, w.to)
}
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
      <FieldIssues :codes="fieldIssues(issues, 'config/expr')" :source="config.expr ?? ''" data-testid="condition-expr-issues" />
      <ul v-if="warnings?.length" class="bp-warnings" data-testid="condition-expr-warnings">
        <li v-for="(w, i) in warnings" :key="i"><AppIcon name="warn" :size="12" />{{ issueText.warning(w) }}<code v-if="sliceOf(w)" class="mono">{{ sliceOf(w) }}</code></li>
      </ul>
    </label>
  </div>
</template>
