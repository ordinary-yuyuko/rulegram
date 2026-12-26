<script setup lang="ts">
import { ref } from 'vue'
import { useI18n } from 'vue-i18n'
import { NButton, NDrawer, NDrawerContent } from 'naive-ui'
import type { Graph, Trace } from '../api/gen/types.gen'
import AppIcon from '../components/AppIcon.vue'
import TraceHeader from './TraceHeader.vue'
import TraceSteps from './TraceSteps.vue'

defineProps<{ trace: Trace; graph: Graph; stale?: boolean }>()
const emit = defineEmits<{ locate: [nodeId: string]; clear: [] }>()
const show = defineModel<boolean>('show', { required: true })
const { t } = useI18n()
const focused = ref<string | null>(null)
const wide = ref(false)
const steps = ref<InstanceType<typeof TraceSteps> | null>(null)

function onSelect(id: string, reveal: boolean) {
  focused.value = id
  if (reveal) emit('locate', id)
}

function onShowFailed(id: string) {
  focused.value = id
  steps.value?.show(id)
  emit('locate', id)
}
</script>

<template>
  <NDrawer
    v-model:show="show"
    :width="wide ? 'max(70vw, min(100vw, 760px))' : 'min(480px, 100vw)'"
    placement="right"
    class="dr-drawer"
    :show-mask="false"
    :block-scroll="false"
    :trap-focus="false"
    :auto-focus="false"
  >
    <NDrawerContent
      closable
      :body-content-style="{ padding: '12px 14px 18px' }"
    >
      <template #header>
        <span class="drd-title">
          <AppIcon
            name="bolt"
            :size="14"
          />{{ t('blueprintEditor.dryRun.resultTitle') }}
          <span class="badge compact mono">{{ trace.task_id }}</span>
          <span
            v-if="stale"
            class="badge compact tone-warning"
            :title="t('blueprintEditor.dryRun.staleHint')"
            data-testid="dry-run-stale"
          >
            <AppIcon
              name="warn"
              :size="10"
            />{{ t('blueprintEditor.dryRun.staleBadge') }}
          </span>
          <button
            type="button"
            class="drd-widen"
            :aria-label="wide ? t('blueprintEditor.dryRun.narrow') : t('blueprintEditor.dryRun.widen')"
            :title="wide ? t('blueprintEditor.dryRun.narrow') : t('blueprintEditor.dryRun.widen')"
            :aria-pressed="wide"
            data-testid="dry-run-widen"
            @click="wide = !wide"
          >
            <AppIcon
              name="chevron"
              :size="13"
              :class="{ flip: !wide }"
            />
          </button>
        </span>
      </template>
      <div
        class="drd"
        data-testid="dry-run-drawer"
      >
        <p
          class="drd-note"
          role="note"
        >
          <AppIcon
            name="eye"
            :size="13"
          /><span>{{ t('trace.dryRun.note') }}</span>
        </p>
        <TraceHeader
          :trace="trace"
          :graph="graph"
          profiles
          jump-failed
          @show-failed="onShowFailed"
        />
        <div class="drd-bar">
          <p class="muted">
            {{ t('blueprintEditor.dryRun.locate') }}
          </p>
          <NButton
            size="tiny"
            class="rg-subtle"
            data-testid="dry-run-clear"
            @click="emit('clear')"
          >
            <AppIcon
              name="cross"
              :size="11"
            />{{ t('blueprintEditor.dryRun.clear') }}
          </NButton>
        </div>
        <TraceSteps
          ref="steps"
          :trace="trace"
          :graph="graph"
          :selected="focused"
          @select="onSelect"
        />
      </div>
    </NDrawerContent>
  </NDrawer>
</template>

<style scoped>
.drd-title {
  display: inline-flex;
  align-items: center;
  gap: 7px;
  font-size: 14px;
}
.drd-title .badge {
  font-weight: 400;
}
.drd-widen {
  display: grid;
  place-items: center;
  width: 26px;
  height: 26px;
  margin-left: 2px;
  padding: 0;
  border: 0;
  border-radius: 5px;
  background: none;
  color: var(--muted);
  cursor: pointer;
}
.drd-widen .flip {
  transform: scaleX(-1);
}
.drd-widen:hover {
  background: var(--hover);
  color: var(--ink);
}
.drd-widen:focus-visible {
  outline: 2px solid var(--accent);
  outline-offset: 2px;
}
.drd {
  display: grid;
  gap: 12px;
  min-width: 0;
}
.drd-note {
  display: flex;
  align-items: flex-start;
  gap: 7px;
  margin: 0;
  padding: 7px 10px;
  border: 1px dashed var(--edge-strong);
  border-radius: 6px;
  background: var(--surface-2);
  color: var(--soft);
  font-size: 11.5px;
  line-height: 1.45;
}
.drd-note > .icon {
  margin-top: 2px;
  color: var(--muted);
}
.drd-bar {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 10px;
}
.drd-bar p {
  margin: 0;
  font-size: 11px;
}
</style>
