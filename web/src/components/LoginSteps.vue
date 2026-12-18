<script setup lang="ts">
import { useI18n } from 'vue-i18n'

defineProps<{ step: number }>()

const { t } = useI18n()
const steps = ['login.step1', 'login.step2', 'login.step3']
</script>

<template>
  <ol class="steps" :aria-label="t('login.flow')">
    <li v-for="(s, i) in steps" :key="s" :class="{ on: i === step, done: i < step }" :aria-current="i === step ? 'step' : undefined">
      <span class="mono">0{{ i + 1 }}</span><b>{{ t(s) }}</b>
    </li>
  </ol>
</template>

<style scoped>
.steps {
  display: grid;
  grid-template-columns: repeat(3, minmax(0, 1fr));
  margin: 0;
  padding: 0;
  list-style: none;
  background: var(--surface);
  border: 1px solid var(--edge);
  border-radius: 9px;
  overflow: hidden;
}
.steps li {
  min-width: 0;
  display: flex;
  align-items: center;
  justify-content: center;
  gap: 7px;
  padding: 11px 5px;
  font-size: 11px;
  color: var(--muted);
  line-height: 1.25;
}
.steps li + li {
  border-left: 1px solid var(--edge);
}
.steps .mono {
  border: 1px solid var(--edge);
  padding: 2px 4px;
  border-radius: 3px;
  font-size: 10px;
}
.steps .done {
  color: var(--soft);
}
.steps .on {
  background: color-mix(in srgb, var(--accent) 10%, var(--surface));
  color: var(--accent);
}
.steps .on .mono {
  border-color: color-mix(in srgb, var(--accent) 40%, var(--edge));
}
@media (max-width: 650px) {
  .steps li {
    font-size: 10px;
    padding: 8px 2px;
    gap: 4px;
  }
}
</style>
