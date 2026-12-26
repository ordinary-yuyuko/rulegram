<script setup lang="ts">
import { useI18n } from 'vue-i18n'
import { PROTOCOLS, isDecisionProtocol, protocolKey, type Protocol } from '../../llmUpstreams'

defineProps<{ invalid?: boolean; testid?: string }>()
const model = defineModel<Protocol>({ required: true })

const { t } = useI18n()

const groups = [
  { key: 'llm', items: PROTOCOLS.filter((p) => !isDecisionProtocol(p)) },
  { key: 'decision', items: PROTOCOLS.filter((p) => isDecisionProtocol(p)) },
]
</script>

<template>
  <select
    v-model="model"
    class="rg-input"
    :aria-label="t('llmUpstreams.protocol')"
    :aria-invalid="invalid"
    :data-testid="testid"
  >
    <optgroup
      v-for="g in groups"
      :key="g.key"
      :label="t(`llmUpstreams.protocolGroup.${g.key}`)"
    >
      <option
        v-for="p in g.items"
        :key="p"
        :value="p"
      >
        {{ t(`protocols.${protocolKey(p)}`) }}
      </option>
    </optgroup>
  </select>
</template>
