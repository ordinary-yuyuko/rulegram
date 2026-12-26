<script setup lang="ts">
import { computed, ref, useId } from 'vue'
import { useI18n } from 'vue-i18n'
import type { ConditionConfig } from '../config'
import AppIcon from '../../components/AppIcon.vue'
import ExprInput from '../ExprInput.vue'
import type { Scope } from '../expr/complete'
import { fieldIssues, type Issue } from '../issues'
import { useIssueText } from '../text'
import FieldIssues from './FieldIssues.vue'

const props = defineProps<{ config: ConditionConfig; issues?: Issue[]; warnings?: Issue[]; scope?: Scope; readonly?: boolean }>()
const emit = defineEmits<{ update: [config: ConditionConfig] }>()
const { t } = useI18n()
const issueText = useIssueText()
const id = useId()
const input = ref<InstanceType<typeof ExprInput> | null>(null)

const exprIssues = computed(() => fieldIssues(props.issues, 'config/expr'))

function sliceOf(w: Issue) {
  if (w.from === undefined || w.to === undefined || w.to <= w.from) return ''
  return (props.config.expr ?? '').slice(w.from, w.to)
}

function setExpr(v: string) {
  emit('update', { ...props.config, expr: v })
}
</script>

<template>
  <div class="bp-fields">
    <div class="rg-field">
      <span
        :id="`${id}-label`"
        class="label"
        @click="input?.focus()"
      >{{ t('blueprintEditor.condition.expr') }}</span>
      <ExprInput
        ref="input"
        :model-value="config.expr ?? ''"
        :scope="scope"
        :errors="exprIssues"
        :warnings="warnings"
        :readonly="readonly"
        :invalid="exprIssues.length > 0"
        :labelledby="`${id}-label`"
        :describedby="`${id}-hint`"
        data-testid="condition-expr"
        @update:model-value="setExpr"
      />
      <span
        :id="`${id}-hint`"
        class="hint"
      >{{ t('blueprintEditor.condition.exprHint') }}</span>
      <FieldIssues
        :codes="exprIssues"
        :source="config.expr ?? ''"
        data-testid="condition-expr-issues"
      />
      <ul
        v-if="warnings?.length"
        class="bp-warnings"
        data-testid="condition-expr-warnings"
      >
        <li
          v-for="(w, i) in warnings"
          :key="i"
        >
          <AppIcon
            name="warn"
            :size="12"
          />{{ issueText.warning(w) }}<code
            v-if="sliceOf(w)"
            class="mono"
          >{{ sliceOf(w) }}</code>
        </li>
      </ul>
    </div>
  </div>
</template>
