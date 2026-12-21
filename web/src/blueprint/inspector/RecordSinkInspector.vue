<script setup lang="ts">
import { computed } from 'vue'
import { useI18n } from 'vue-i18n'
import type { GrantSet } from '../../api/gen/types.gen'
import AppIcon from '../../components/AppIcon.vue'
import { IMAGE_STORAGE, type ImageStorage, type RecordConfig } from '../config'
import { fieldIssues, issuesUnder, type Issue } from '../issues'
import FieldIssues from './FieldIssues.vue'

const props = defineProps<{ config: RecordConfig; grants?: GrantSet | null; issues?: Issue[]; warnings?: Issue[]; readonly?: boolean }>()
const emit = defineEmits<{ update: [config: RecordConfig] }>()
const { t } = useI18n()

const current = computed<ImageStorage>(() => (props.config.image_storage === 'stored' ? 'stored' : 'metadata'))
const granted = computed(() => !props.grants || props.grants.image_storage)
const storageWarnings = computed(() => fieldIssues(props.warnings, 'config/image_storage'))
const notGranted = computed(() => storageWarnings.value.some((w) => w.code === 'not_granted'))
const inactive = computed(() => storageWarnings.value.some((w) => w.code === 'image_storage_inactive'))
const locked = (v: ImageStorage) => v === 'stored' && !granted.value
const otherIssues = computed(() => issuesUnder(props.issues, 'config').filter((i) => i.path !== 'config/image_storage'))

function pick(v: ImageStorage) {
  if (props.readonly || v === props.config.image_storage || locked(v)) return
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
          :disabled="readonly || (locked(v) && current !== v)"
          :class="{ 'is-locked': locked(v) }"
          :data-testid="`record-storage-${v}`"
          @click="pick(v)"
        >
          <span class="bp-storage-dot" aria-hidden="true" />
          <span class="bp-storage-text">
            <span class="bp-storage-title">
              <strong>{{ t(`blueprintNode.imageStorage.${v}`) }}</strong>
              <span v-if="locked(v)" class="badge compact tone-warning bp-grant" data-testid="record-grant">
                <AppIcon name="lock" :size="10" />{{ t('blueprintEditor.record.needsGrant') }}
              </span>
            </span>
            <span>{{ t(`blueprintEditor.record.storageHint.${v}`) }}</span>
          </span>
        </button>
      </div>
      <p v-if="notGranted" class="bp-grant-warn" role="status" data-testid="record-not-granted">
        <AppIcon name="warn" :size="12" />{{ t('blueprintEditor.record.notGranted') }}
      </p>
      <p v-if="inactive" class="hint bp-inactive" data-testid="record-inactive">{{ t('blueprintEditor.record.inactive') }}</p>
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
.bp-storage-option:disabled:not([aria-checked='true']):not(.is-locked) {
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
.bp-storage-title {
  display: flex;
  flex-wrap: wrap;
  align-items: center;
  gap: 4px 6px;
  min-width: 0;
}
.bp-storage-text > span:not(.bp-storage-title) {
  color: var(--muted);
  font-size: 11px;
  line-height: 1.4;
}
.bp-storage-option.is-locked:not([aria-checked='true']) {
  border-style: dashed;
}
.bp-grant {
  display: inline-flex;
  align-items: center;
  gap: 3px;
  white-space: nowrap;
}
.bp-storage-option.is-locked:disabled .bp-storage-text strong {
  color: var(--muted);
}
.bp-storage-option.is-locked:disabled .bp-storage-dot {
  border-style: dashed;
}
.bp-grant-warn {
  display: flex;
  align-items: flex-start;
  gap: 6px;
  margin: 6px 0 0;
  padding: 5px 8px;
  border: 1px solid color-mix(in srgb, var(--warning) 30%, var(--edge));
  border-left-width: 3px;
  border-radius: 5px;
  background: color-mix(in srgb, var(--warning) 10%, var(--surface));
  color: var(--warning);
  font-size: 11.5px;
  line-height: 1.4;
}
.bp-grant-warn .icon {
  flex: none;
  margin-top: 2px;
}
.bp-inactive {
  display: flex;
  align-items: center;
  gap: 5px;
  margin: 6px 0 0;
}
.bp-inactive::before {
  content: '';
  flex: none;
  width: 10px;
  height: 7px;
  margin-top: -3px;
  border-bottom: 1.5px solid var(--edge-strong);
  border-left: 1.5px solid var(--edge-strong);
  border-bottom-left-radius: 3px;
}
</style>
