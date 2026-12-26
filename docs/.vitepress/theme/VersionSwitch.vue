<script setup lang="ts">
import { useId, watch } from 'vue'
import { useRoute, withBase } from 'vitepress'
import { useVersionItems } from './versions'
import { useMenu } from './menu'

const props = withDefaults(defineProps<{ placement?: 'nav' | 'side' }>(), { placement: 'nav' })

const { label, items } = useVersionItems()
const { open, root, trigger, menu, toggle, close, onTriggerKey, onMenuKey } = useMenu()
const id = useId()
const route = useRoute()

watch(
  () => route.path,
  () => close(),
)
</script>

<template>
  <div v-if="items.length" ref="root" class="version-switch" :class="['is-' + props.placement, { open }]">
    <button
      ref="trigger"
      type="button"
      class="trigger"
      aria-haspopup="menu"
      :aria-expanded="open"
      :aria-controls="id"
      :aria-label="`文档版本：${label}`"
      @click="toggle"
      @keydown="onTriggerKey"
    >
      <span v-if="props.placement === 'side'" class="cap" aria-hidden="true">文档版本</span>
      <span class="val">{{ label }}</span>
      <svg viewBox="0 0 16 16" aria-hidden="true"><path d="M4.5 6.5l3.5 3.5 3.5-3.5" /></svg>
    </button>
    <div v-show="open" :id="id" ref="menu" class="list" role="menu" aria-label="文档版本" @keydown="onMenuKey">
      <a
        v-for="i in items"
        :key="i.href"
        role="menuitem"
        :href="i.href"
        :aria-current="i.active ? 'page' : undefined"
        :class="{ active: i.active }"
        >{{ i.text }}</a
      >
    </div>
  </div>
  <a v-else class="version-switch plain" :class="'is-' + props.placement" :href="withBase('/')">
    <span v-if="props.placement === 'side'" class="cap">文档版本</span>
    <span class="val">{{ label }}</span>
  </a>
</template>

<style scoped>
.version-switch {
  position: relative;
  font-family: var(--mm-mono);
  font-variant-numeric: tabular-nums;
}
.trigger,
.plain {
  display: inline-flex;
  align-items: center;
  gap: 6px;
  border: 1px solid var(--mm-edge);
  border-radius: 4px;
  background: transparent;
  color: var(--mm-soft);
  font: inherit;
  cursor: pointer;
  transition: border-color 0.16s, color 0.16s, background-color 0.16s;
}
.trigger:hover,
.plain:hover,
.open .trigger {
  border-color: var(--mm-edge-strong);
  color: var(--mm-ink);
}
.val {
  font-weight: 600;
}
svg {
  width: 12px;
  height: 12px;
  flex: none;
  fill: none;
  stroke: currentColor;
  stroke-width: 1.4;
  stroke-linecap: round;
  stroke-linejoin: round;
  transition: transform 0.15s ease-out;
}
.open svg {
  transform: rotate(180deg);
}

.is-nav {
  margin-left: 12px;
  font-size: 11px;
  line-height: 1;
}
.is-nav .trigger,
.is-nav.plain {
  height: 24px;
  padding: 0 6px 0 8px;
}
.is-nav.plain {
  padding-right: 8px;
}

.is-side {
  display: block;
  width: 100%;
  font-size: 12px;
}
.is-side .trigger,
.is-side.plain {
  display: flex;
  width: 100%;
  min-height: 34px;
  padding: 0 9px;
  background: var(--mm-bg);
}
.is-side .cap {
  margin-right: auto;
  font-family: var(--mm-sans);
  font-size: 11px;
  letter-spacing: 0.06em;
  color: var(--mm-muted);
}
.is-side.plain .val {
  margin-right: 2px;
}

.list {
  position: absolute;
  z-index: 100;
  min-width: 150px;
  padding: 5px;
  border: 1px solid var(--mm-edge-strong);
  border-radius: 5px;
  background: var(--mm-surface);
  box-shadow: var(--mm-shadow);
  font-size: 11px;
  animation: pop 0.15s ease-out;
}
.is-nav .list {
  top: 30px;
  right: 0;
}
.is-side .list {
  left: 0;
  right: 0;
  bottom: calc(100% + 5px);
  max-height: min(60vh, 320px);
  overflow-y: auto;
  font-size: 12px;
  animation-name: pop-up;
}
@keyframes pop {
  from {
    opacity: 0;
    transform: translateY(-5px);
  }
}
@keyframes pop-up {
  from {
    opacity: 0;
    transform: translateY(5px);
  }
}
.list a {
  display: flex;
  align-items: center;
  gap: 8px;
  min-height: 28px;
  padding: 0 9px;
  border-radius: 3px;
  color: var(--mm-soft);
  font-weight: 600;
  white-space: nowrap;
}
.is-side .list a {
  min-height: 32px;
}
.list a:hover,
.list a:focus-visible {
  background: var(--mm-hover);
  color: var(--mm-ink);
  outline: none;
}
.list a:focus-visible {
  box-shadow: inset 0 0 0 1px var(--mm-accent);
}
.list a.active {
  color: var(--mm-accent);
  background: var(--mm-accent-soft);
}
.list a.active::after {
  content: '';
  width: 5px;
  height: 5px;
  margin-left: auto;
  border: 1px solid var(--mm-accent);
  transform: rotate(45deg);
}
</style>
