<script setup lang="ts">
import { computed, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { duration, MUTE_PRESETS, type MuteConfig } from '../config'
import type { NodeKind } from '../flow'
import { fieldIssues, issuesUnder, type Issue } from '../issues'
import FieldIssues from './FieldIssues.vue'

const props = defineProps<{ kind: NodeKind; config: Record<string, unknown>; issues?: Issue[]; readonly?: boolean; maxSeconds?: number }>()
const emit = defineEmits<{ update: [config: Record<string, unknown>] }>()
const { t } = useI18n()

const seconds = computed(() => (props.config as Partial<MuteConfig>).seconds ?? 0)
const isPreset = (s: number) => (MUTE_PRESETS as readonly number[]).includes(s)
const custom = ref(!isPreset(seconds.value))
watch(
  () => props.config,
  () => {
    if (!isPreset(seconds.value)) custom.value = true
  },
)

const short = computed(() => seconds.value >= 1 && seconds.value <= 29)

function label(s: number) {
  const d = duration(s)
  return t(`blueprintEditor.action.duration.${d.unit}`, { n: d.n })
}

function pick(s: number) {
  custom.value = false
  emit('update', { ...props.config, seconds: s })
}

function setSeconds(v: string) {
  const n = Number(v)
  if (v.trim() === '' || !Number.isFinite(n)) return
  emit('update', { ...props.config, seconds: Math.trunc(n) })
}
</script>

<template>
  <div class="bp-fields">
    <p class="muted bp-note" data-testid="action-desc">{{ t(`blueprintTerms.kindDesc.${kind}`) }}</p>
    <template v-if="kind === 'mute'">
      <fieldset class="rg-field bp-mute">
        <legend class="label">{{ t('blueprintEditor.action.muteFor') }}</legend>
        <div class="rg-seg" role="radiogroup" :aria-label="t('blueprintEditor.action.muteFor')">
          <button
            v-for="s in MUTE_PRESETS"
            :key="s"
            type="button"
            role="radio"
            :aria-checked="!custom && seconds === s"
            :aria-pressed="!custom && seconds === s"
            :disabled="readonly"
            :data-testid="`mute-preset-${s}`"
            @click="pick(s)"
          >
            {{ label(s) }}
          </button>
          <button
            type="button"
            role="radio"
            :aria-checked="custom"
            :aria-pressed="custom"
            :disabled="readonly"
            data-testid="mute-custom"
            @click="custom = true"
          >
            {{ t('blueprintEditor.action.custom') }}
          </button>
        </div>
      </fieldset>
      <label v-if="custom" class="rg-field">
        <span class="label">{{ t('blueprintEditor.action.seconds') }}</span>
        <input
          class="rg-input bp-short mono"
          type="number"
          min="0"
          :max="maxSeconds"
          step="1"
          :value="seconds"
          :disabled="readonly"
          :aria-invalid="fieldIssues(issues, 'config/seconds').length > 0"
          data-testid="mute-seconds"
          @input="setSeconds(($event.target as HTMLInputElement).value)"
        />
        <span v-if="short" class="hint warn" data-testid="mute-short">{{ t('blueprintEditor.action.shortMute') }}</span>
        <span v-else class="hint">{{ t('blueprintEditor.action.secondsHint', { max: maxSeconds ?? '' }) }}</span>
        <FieldIssues :codes="fieldIssues(issues, 'config/seconds')" />
      </label>
    </template>
    <FieldIssues v-else :codes="issuesUnder(issues, 'config').map((i) => i.code)" />
  </div>
</template>

<style scoped>
.bp-mute {
  margin: 0;
  padding: 0;
  border: 0;
}
.bp-mute .rg-seg {
  flex-wrap: wrap;
  justify-self: start;
}
.bp-mute .rg-seg button:disabled {
  cursor: default;
}
</style>
