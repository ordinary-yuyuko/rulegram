<script setup lang="ts">
import { computed, useId } from 'vue'
import { useI18n } from 'vue-i18n'
import type { GrantSet } from '../../api/gen/types.gen'
import AppIcon from '../../components/AppIcon.vue'
import { IMAGE_STORAGE, type ImageStorage, type RecordConfig } from '../config'
import { fieldIssues, issuesUnder, type Issue } from '../issues'
import FieldIssues from './FieldIssues.vue'
import SegControl from '../../components/SegControl.vue'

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

const id = useId()
const storageErrors = computed(() => fieldIssues(props.issues, 'config/image_storage'))
const describedby = computed(
  () => [notGranted.value && `${id}-grant`, inactive.value && `${id}-inactive`, storageErrors.value.length && `${id}-error`].filter(Boolean).join(' ') || undefined,
)

function pick(v: ImageStorage) {
  if (props.readonly || v === props.config.image_storage || locked(v)) return
  emit('update', { ...props.config, image_storage: v })
}
</script>

<template>
  <div class="bp-fields">
    <fieldset class="rg-field bp-storage">
      <legend class="label">
        {{ t('blueprintEditor.record.imageStorage') }}
      </legend>
      <SegControl
        class="bp-storage-options"
        :model-value="current"
        :options="IMAGE_STORAGE.map((v) => ({ value: v, label: t(`blueprintNode.imageStorage.${v}`), note: t(`blueprintEditor.record.storageHint.${v}`), disabled: locked(v) && current !== v, testid: `record-storage-${v}` }))"
        :aria-label="t('blueprintEditor.record.imageStorage')"
        :aria-describedby="describedby"
        :disabled="readonly"
        @update:model-value="pick"
      >
        <template #option="{ option }">
          <span class="bp-storage-text">
            <span class="bp-storage-title">
              <strong>{{ option.label }}</strong>
              <span
                v-if="locked(option.value)"
                class="badge compact tone-warning bp-grant"
                data-testid="record-grant"
              >
                <AppIcon
                  name="lock"
                  :size="10"
                />{{ t('blueprintEditor.record.needsGrant') }}
              </span>
            </span>
            <span>{{ option.note }}</span>
          </span>
        </template>
      </SegControl>
      <p
        v-if="notGranted"
        :id="`${id}-grant`"
        class="rg-fieldset-warn bp-record-warn"
        role="status"
        data-testid="record-not-granted"
      >
        <AppIcon
          name="warn"
          :size="12"
        />{{ t('blueprintEditor.record.notGranted') }}
      </p>
      <p
        v-if="inactive"
        :id="`${id}-inactive`"
        class="hint bp-inactive"
        data-testid="record-inactive"
      >
        {{ t('blueprintEditor.record.inactive') }}
      </p>
      <FieldIssues
        :id="`${id}-error`"
        :codes="storageErrors"
      />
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
.bp-grant {
  display: inline-flex;
  align-items: center;
  gap: 3px;
  white-space: nowrap;
}
.bp-record-warn {
  margin-top: 6px;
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
