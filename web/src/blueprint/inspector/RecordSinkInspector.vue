<script setup lang="ts">
import { computed } from 'vue'
import { useI18n } from 'vue-i18n'
import { IMAGE_STORAGE, type ImageStorage, type RecordConfig } from '../config'
import { fieldIssues, issuesUnder, type Issue } from '../issues'
import FieldIssues from './FieldIssues.vue'

const props = defineProps<{ config: RecordConfig; issues?: Issue[]; readonly?: boolean }>()
const emit = defineEmits<{ update: [config: RecordConfig] }>()
const { t } = useI18n()

const current = computed<ImageStorage>(() => (props.config.image_storage === 'stored' ? 'stored' : 'metadata'))
const otherIssues = computed(() => issuesUnder(props.issues, 'config').filter((i) => i.path !== 'config/image_storage'))

function pick(v: ImageStorage) {
  if (props.readonly || v === props.config.image_storage) return
  emit('update', { ...props.config, image_storage: v })
}
</script>

<template>
  <div class="bp-fields">
    <fieldset class="rg-field bp-storage">
      <legend class="label">{{ t('blueprintEditor.record.imageStorage') }}</legend>
      <div class="bp-storage-options" role="radiogroup" :aria-label="t('blueprintEditor.record.imageStorage')">
        <button
          v-for="v in IMAGE_STORAGE"
          :key="v"
          type="button"
          role="radio"
          class="bp-storage-option"
          :aria-checked="current === v"
          :disabled="readonly"
          :data-testid="`record-storage-${v}`"
          @click="pick(v)"
        >
          <span class="bp-storage-dot" aria-hidden="true" />
          <span class="bp-storage-text">
            <strong>{{ t(`blueprintNode.imageStorage.${v}`) }}</strong>
            <span>{{ t(`blueprintEditor.record.storageHint.${v}`) }}</span>
          </span>
        </button>
      </div>
      <FieldIssues :codes="fieldIssues(issues, 'config/image_storage')" />
    </fieldset>
    <FieldIssues :codes="otherIssues" />
  </div>
</template>

<style scoped>
.bp-storage {
  margin: 0;
  padding: 0;
  border: 0;
}
.bp-storage-options {
  display: grid;
  gap: 5px;
}
.bp-storage-option {
  display: flex;
  align-items: flex-start;
  gap: 9px;
  width: 100%;
  padding: 7px 9px;
  border: 1px solid var(--edge);
  border-radius: 6px;
  background: var(--bg);
  color: var(--soft);
  text-align: left;
  cursor: pointer;
  transition:
    border-color 0.16s,
    background-color 0.16s;
}
.bp-storage-option:hover:not(:disabled) {
  border-color: var(--edge-strong);
}
.bp-storage-option[aria-checked='true'] {
  border-color: color-mix(in srgb, var(--accent) 55%, var(--edge));
  background: var(--accent-soft);
}
.bp-storage-option:disabled {
  cursor: default;
}
.bp-storage-option:disabled:not([aria-checked='true']) {
  opacity: 0.55;
}
.bp-storage-option:focus-visible {
  outline: 2px solid var(--accent);
  outline-offset: 1px;
}
.bp-storage-dot {
  flex: none;
  width: 12px;
  height: 12px;
  margin-top: 2px;
  border: 1.5px solid var(--edge-strong);
  border-radius: 50%;
  background: var(--surface);
}
.bp-storage-option[aria-checked='true'] .bp-storage-dot {
  border-color: var(--accent);
  background: radial-gradient(circle, var(--accent) 0 3px, var(--surface) 3.5px);
}
.bp-storage-text {
  display: grid;
  gap: 1px;
  min-width: 0;
}
.bp-storage-text strong {
  color: var(--ink);
  font-size: 12px;
  font-weight: 600;
}
.bp-storage-option[aria-checked='true'] .bp-storage-text strong {
  color: var(--accent);
}
.bp-storage-text span {
  color: var(--muted);
  font-size: 11px;
  line-height: 1.4;
}
</style>
