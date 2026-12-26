<script setup lang="ts">
import { useI18n } from 'vue-i18n'
import { NButton } from 'naive-ui'

withDefaults(
  defineProps<{
    dirty: boolean
    saving?: boolean
    blocked?: boolean
    marks?: boolean
    saveLabel?: string
    saveTestid?: string
    small?: boolean
  }>(),
  { saving: false, blocked: false, marks: true, saveLabel: undefined, saveTestid: undefined, small: false },
)
const emit = defineEmits<{ discard: [] }>()

const { t } = useI18n()
</script>

<template>
  <span class="save-row">
    <span
      v-if="marks && dirty"
      class="badge compact tone-warning"
      data-testid="unsaved"
    >{{ t('common.unsaved') }}</span>
    <NButton
      v-if="marks && dirty"
      class="rg-subtle"
      :size="small ? 'small' : undefined"
      :disabled="saving"
      data-testid="discard"
      @click="emit('discard')"
    >
      {{ t('common.discard') }}
    </NButton>
    <slot />
    <NButton
      attr-type="submit"
      type="primary"
      :size="small ? 'small' : undefined"
      :loading="saving"
      :disabled="saving || blocked || !dirty"
      :data-testid="saveTestid"
    >
      {{ saveLabel ?? t('common.save') }}
    </NButton>
  </span>
</template>

<style scoped>
.save-row {
  display: inline-flex;
  flex-wrap: wrap;
  align-items: center;
  justify-content: flex-end;
  gap: 8px;
  margin-left: auto;
}
</style>
