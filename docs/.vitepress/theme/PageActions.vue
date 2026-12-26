<script setup lang="ts">
import { computed, onBeforeUnmount, ref, watch } from 'vue'
import { useData, withBase } from 'vitepress'
import { chatgptURL, claudeURL, copyText, origin } from './ai'
import { useMenu } from './menu'

const { page, site } = useData()

const md = computed(() => page.value.relativePath.replace(/\.md$/, '') + '.md')
const mdHref = computed(() => withBase('/' + md.value))
const prompt = computed(
  () => `读一下 ${origin}${site.value.base}${md.value}，这是 Madoumaki 文档里的一页，然后回答我的问题：`,
)

type State = 'idle' | 'busy' | 'done' | 'no-md' | 'no-copy'
const state = ref<State>('idle')
let timer: ReturnType<typeof setTimeout> | undefined

function settle(s: State, ms: number) {
  state.value = s
  clearTimeout(timer)
  timer = setTimeout(() => (state.value = 'idle'), ms)
}

// .md 只在构建结束时生成。vitepress dev 下同一地址返回的是没展开参考表的源文件，类型也是 text/markdown，只能按构建模式区分。
async function fetchMarkdown(): Promise<string | null> {
  if (import.meta.env.DEV) return null
  try {
    const res = await fetch(mdHref.value, { cache: 'no-cache' })
    if (!res.ok) return null
    const type = res.headers.get('content-type') ?? ''
    if (/html|javascript/.test(type)) return null
    const text = await res.text()
    if (/^\s*</.test(text)) return null
    return text
  } catch {
    return null
  }
}

async function copyPage() {
  if (state.value === 'busy') return
  state.value = 'busy'
  const text = await fetchMarkdown()
  if (text === null) return settle('no-md', 4000)
  if (await copyText(text)) settle('done', 2000)
  else settle('no-copy', 4000)
}

const label = computed(() => (state.value === 'done' ? '已复制' : state.value === 'busy' ? '正在复制…' : '复制本页'))

const { open, root, trigger, menu, toggle, close, onTriggerKey, onMenuKey } = useMenu()

onBeforeUnmount(() => clearTimeout(timer))

watch(
  () => page.value.relativePath,
  () => {
    open.value = false
    clearTimeout(timer)
    state.value = 'idle'
  },
)
</script>

<template>
  <div class="page-actions">
    <div ref="root" class="bar">
      <div class="split" :class="{ open }">
        <button type="button" class="main" :class="state" :disabled="state === 'busy'" @click="copyPage">
          <svg v-if="state === 'done'" viewBox="0 0 16 16" aria-hidden="true"><path d="M3.5 8.5l3 3 6-7" /></svg>
          <svg v-else viewBox="0 0 16 16" aria-hidden="true">
            <rect x="5.5" y="5.5" width="8" height="8" rx="1.5" />
            <path d="M10.5 3.5v-.5A1.5 1.5 0 0 0 9 1.5H4A1.5 1.5 0 0 0 2.5 3v5A1.5 1.5 0 0 0 4 9.5h.5" />
          </svg>
          <span>{{ label }}</span>
        </button>
        <button
          ref="trigger"
          type="button"
          class="caret"
          aria-label="更多方式"
          aria-haspopup="menu"
          :aria-expanded="open"
          @click="toggle"
          @keydown="onTriggerKey"
        >
          <svg viewBox="0 0 16 16" aria-hidden="true"><path d="M4.5 6.5l3.5 3.5 3.5-3.5" /></svg>
        </button>
      </div>
      <div v-show="open" ref="menu" class="menu" role="menu" aria-label="本页的 Markdown" @keydown="onMenuKey">
        <a role="menuitem" :href="mdHref" target="_blank" rel="noopener" @click="close()">
          <span class="text">查看 Markdown</span><span class="hint">.md</span>
        </a>
        <a role="menuitem" :href="chatgptURL(prompt)" target="_blank" rel="noopener" @click="close()">
          <span class="text">在 ChatGPT 中打开</span><span class="ext" aria-hidden="true">↗</span>
        </a>
        <a role="menuitem" :href="claudeURL(prompt)" target="_blank" rel="noopener" @click="close()">
          <span class="text">在 Claude 中打开</span><span class="ext" aria-hidden="true">↗</span>
        </a>
      </div>
      <p class="status" role="status">
        <span v-if="state === 'no-md'">没取到 Markdown，构建后的站点上才有</span>
        <span v-else-if="state === 'no-copy'">浏览器不让复制，用「查看 Markdown」打开再复制</span>
        <span v-else-if="state === 'done'" class="sr-only">已复制本页的 Markdown</span>
      </p>
    </div>
  </div>
</template>

<style scoped>
.page-actions {
  position: relative;
  z-index: 5;
  display: flex;
  justify-content: flex-end;
  margin-bottom: 14px;
}
@media (min-width: 768px) {
  .page-actions {
    height: 0;
    margin: 0;
  }
  .bar {
    position: absolute;
    top: 4px;
    right: 0;
  }
}
.bar {
  position: relative;
}
.split {
  display: flex;
  border: 1px solid var(--mm-edge-strong);
  border-radius: 4px;
  background: var(--mm-surface);
}
.split button {
  display: inline-flex;
  align-items: center;
  gap: 7px;
  height: 29px;
  border: 0;
  background: transparent;
  color: var(--mm-soft);
  font: 600 12px/1 var(--mm-sans);
  cursor: pointer;
  transition: background-color 0.16s, color 0.16s;
}
.split button:hover:not(:disabled),
.split.open .caret {
  background: var(--mm-hover);
  color: var(--mm-ink);
}
.split button:focus-visible {
  outline-offset: 1px;
}
.main {
  padding: 0 10px 0 9px;
  border-radius: 3px 0 0 3px;
}
.main:disabled {
  cursor: progress;
  color: var(--mm-muted);
}
.main.done {
  color: var(--mm-good);
}
.caret {
  justify-content: center;
  width: 27px;
  border-left: 1px solid var(--mm-edge) !important;
  border-radius: 0 3px 3px 0;
}
svg {
  width: 13px;
  height: 13px;
  flex: none;
  fill: none;
  stroke: currentColor;
  stroke-width: 1.4;
  stroke-linecap: round;
  stroke-linejoin: round;
}
.caret svg {
  transition: transform 0.15s ease-out;
}
.split.open .caret svg {
  transform: rotate(180deg);
}
.menu {
  position: absolute;
  top: 34px;
  right: 0;
  min-width: 184px;
  padding: 5px;
  border: 1px solid var(--mm-edge-strong);
  border-radius: 5px;
  background: var(--mm-surface);
  box-shadow: var(--mm-shadow);
  animation: pop 0.15s ease-out;
}
@keyframes pop {
  from {
    opacity: 0;
    transform: translateY(-5px);
  }
}
.menu a {
  display: flex;
  align-items: center;
  gap: 8px;
  min-height: 32px;
  padding: 0 9px;
  border-radius: 3px;
  color: var(--mm-soft);
  font-size: 12.5px;
  white-space: nowrap;
}
.menu a:hover,
.menu a:focus-visible {
  background: var(--mm-hover);
  color: var(--mm-ink);
  outline: none;
}
.menu a:focus-visible {
  box-shadow: inset 0 0 0 1px var(--mm-accent);
}
.text {
  margin-right: auto;
}
.hint {
  color: var(--mm-muted);
  font: 10.5px var(--mm-mono);
}
.ext {
  color: var(--mm-muted);
  font-size: 11px;
}
.status {
  position: absolute;
  top: 34px;
  right: 0;
  margin: 0;
  white-space: nowrap;
  pointer-events: none;
}
.status span:not(.sr-only) {
  display: block;
  padding: 5px 8px;
  border: 1px solid color-mix(in srgb, var(--mm-warning) 30%, var(--mm-edge));
  border-left-width: 2px;
  border-left-color: var(--mm-warning);
  border-radius: 4px;
  background: color-mix(in srgb, var(--mm-warning) 10%, var(--mm-surface));
  color: var(--mm-warning);
  font-size: 11.5px;
  line-height: 1.4;
}
.sr-only {
  position: absolute;
  width: 1px;
  height: 1px;
  overflow: hidden;
  clip-path: inset(50%);
  white-space: nowrap;
}
</style>
