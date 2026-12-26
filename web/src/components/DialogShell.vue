<script setup lang="ts">
import { ref, useId, watch } from 'vue'
import { NModal } from 'naive-ui'
import { useI18n } from 'vue-i18n'
import AppIcon from './AppIcon.vue'
import { useConfirm } from '../composables/useConfirm'

const props = withDefaults(
  defineProps<{
    title?: string
    width?: string
    busy?: boolean
    dirty?: boolean
    testid?: string
    closeTestid?: string
  }>(),
  { title: '', width: 'min(480px, calc(100vw - 30px))', busy: false, dirty: false, testid: undefined, closeTestid: undefined },
)
const show = defineModel<boolean>('show', { required: true })

const { t } = useI18n()
const { confirm } = useConfirm()
const titleId = useId()
const box = ref<HTMLElement | null>(null)
const heading = ref<HTMLElement | null>(null)
let opener: HTMLElement | null = null
let asking = false

async function requestClose() {
  if (props.busy || asking) return
  if (!props.dirty) {
    show.value = false
    return
  }
  asking = true
  try {
    await confirm({
      tone: 'warning',
      title: t('common.discardTitle'),
      content: t('common.discardBody'),
      positiveText: t('common.discard'),
      negativeText: t('common.keepEditing'),
      action: () => {
        show.value = false
        return Promise.resolve()
      },
    })
  } finally {
    asking = false
  }
}

watch(
  show,
  (open) => {
    if (open) opener = document.activeElement instanceof HTMLElement ? document.activeElement : null
  },
  { immediate: true },
)

function onEnter() {
  const target = box.value?.querySelector<HTMLElement>('[data-autofocus]') ?? heading.value ?? box.value
  target?.focus()
}

function onLeave() {
  if (opener?.isConnected) opener.focus()
  opener = null
}
</script>

<template>
  <NModal
    :show="show"
    :auto-focus="false"
    :mask-closable="false"
    :close-on-esc="false"
    @mask-click="requestClose"
    @esc="requestClose"
    @after-enter="onEnter"
    @after-leave="onLeave"
  >
    <div
      ref="box"
      class="rg-dialog"
      role="dialog"
      aria-modal="true"
      tabindex="-1"
      :aria-labelledby="titleId"
      :aria-busy="busy || undefined"
      :style="{ width }"
      :data-testid="testid"
    >
      <header class="rg-dialog-head">
        <div class="rg-dialog-head-text">
          <slot
            name="head"
            :title-id="titleId"
          >
            <h2
              :id="titleId"
              ref="heading"
              tabindex="-1"
            >
              {{ title }}
            </h2>
            <p
              v-if="$slots.desc"
              class="rg-dialog-desc"
            >
              <slot name="desc" />
            </p>
          </slot>
        </div>
        <button
          type="button"
          class="rg-dialog-close"
          :data-testid="closeTestid"
          :aria-label="t('common.close')"
          :disabled="busy"
          @click="requestClose"
        >
          <AppIcon
            name="cross"
            :size="14"
          />
        </button>
      </header>
      <div class="rg-dialog-body">
        <slot />
      </div>
      <footer
        v-if="$slots.footer"
        class="rg-dialog-foot"
      >
        <slot name="footer" />
      </footer>
    </div>
  </NModal>
</template>

<style>
.rg-dialog {
  position: relative;
  display: grid;
  grid-template-rows: auto minmax(0, 1fr) auto;
  max-height: min(820px, calc(100svh - 40px));
  border: 1px solid var(--edge-strong);
  border-radius: 8px;
  background: var(--surface);
  box-shadow: var(--shadow);
  overflow: hidden;
}
/* overflow: hidden 会裁掉边框上的内容，所以金线贴着边框内侧画，不像 .n-dialog 那样放在 -1px */
.rg-dialog::before {
  content: '';
  position: absolute;
  left: 18px;
  right: 18px;
  top: 0;
  height: 1px;
  background: var(--gilt);
  pointer-events: none;
}
.rg-dialog:focus {
  outline: none;
}
.rg-dialog-head {
  display: flex;
  align-items: flex-start;
  gap: 12px;
  padding: 17px 19px 0;
}
.rg-dialog-head-text {
  flex: 1;
  min-width: 0;
}
.rg-dialog-head h2 {
  margin: 0;
  font-family: var(--display);
  font-size: 18px;
  line-height: 1.3;
  font-weight: 600;
}
.rg-dialog-head h2:focus {
  outline: none;
}
.rg-dialog-desc {
  margin: 3px 0 0;
  color: var(--soft);
  font-size: 12px;
}
.rg-dialog-close {
  display: grid;
  flex: none;
  place-items: center;
  width: 30px;
  height: 30px;
  padding: 0;
  border: 0;
  border-radius: 4px;
  background: none;
  color: var(--muted);
  cursor: pointer;
  transition: background-color 0.16s;
}
.rg-dialog-close:hover:not(:disabled) {
  background: var(--hover);
  color: var(--ink);
}
.rg-dialog-close:disabled {
  opacity: 0.48;
  cursor: default;
}
.rg-dialog-close:focus-visible {
  outline: 2px solid var(--accent);
  outline-offset: 2px;
}
.rg-dialog-body {
  display: grid;
  align-content: start;
  gap: 12px;
  min-height: 0;
  padding: 14px 19px;
  overflow-y: auto;
  overscroll-behavior: contain;
}
.rg-dialog-foot {
  display: flex;
  justify-content: flex-end;
  gap: 6px;
  padding: 12px 19px 15px;
  border-top: 1px solid var(--edge);
}
</style>
