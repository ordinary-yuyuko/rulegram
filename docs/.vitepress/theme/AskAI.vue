<script setup lang="ts">
import { computed, onBeforeUnmount, ref } from 'vue'
import { useData, withBase } from 'vitepress'

const origin = 'https://madoumaki-docs.madousho.ai'

const { site } = useData()
const url = computed(() => origin + site.value.base + 'llms.txt')
const fullHref = computed(() => withBase('/llms-full.txt'))

const copied = ref(false)
const addr = ref<HTMLElement | null>(null)
let timer: ReturnType<typeof setTimeout> | undefined

function fallbackCopy(text: string): boolean {
  const ta = document.createElement('textarea')
  ta.value = text
  ta.setAttribute('readonly', '')
  ta.style.position = 'fixed'
  ta.style.opacity = '0'
  document.body.appendChild(ta)
  ta.select()
  let ok = false
  try {
    ok = document.execCommand('copy')
  } catch {
    ok = false
  }
  ta.remove()
  return ok
}

function selectAddr() {
  const el = addr.value
  const sel = window.getSelection()
  if (!el || !sel) return
  const range = document.createRange()
  range.selectNodeContents(el)
  sel.removeAllRanges()
  sel.addRange(range)
}

async function copy() {
  if (typeof window === 'undefined') return
  let ok = false
  try {
    if (navigator.clipboard?.writeText) {
      await navigator.clipboard.writeText(url.value)
      ok = true
    }
  } catch {
    ok = false
  }
  if (!ok) ok = fallbackCopy(url.value)
  if (!ok) {
    selectAddr()
    return
  }
  copied.value = true
  clearTimeout(timer)
  timer = setTimeout(() => (copied.value = false), 2000)
}

onBeforeUnmount(() => clearTimeout(timer))
</script>

<template>
  <section id="tldr" class="ask-ai" aria-labelledby="tldr-title">
    <div class="box">
      <p class="eyebrow" aria-hidden="true">TL;DR<i>◆</i>llms.txt</p>
      <h2 id="tldr-title">TL;DR：让 AI 来</h2>
      <p class="lead">
        把下面这个地址发给你用的 AI，说一句「读完这份文档，告诉我怎么用 Madoumaki 做……」，它会顺着链接读完整份文档再回答。
      </p>
      <div class="addr-row">
        <code ref="addr" class="addr">{{ url }}</code>
        <button type="button" class="copy" :class="{ done: copied }" @click="copy">
          {{ copied ? '已复制' : '复制' }}
        </button>
        <span class="sr-only" aria-live="polite">{{ copied ? '已复制' : '' }}</span>
      </div>
      <p class="note">
        读不了链接的 AI，把 <a :href="fullHref" target="_blank">llms-full.txt</a> 的内容整个贴给它。每一页底部也有「以 Markdown 查看此页」。
      </p>
    </div>
  </section>
</template>

<style scoped>
.ask-ai {
  padding: 8px 24px 40px;
  scroll-margin-top: calc(var(--vp-nav-height) + var(--vp-layout-top-height, 0px) + 24px);
}
@media (min-width: 640px) {
  .ask-ai {
    padding: 8px 48px 48px;
  }
}
@media (min-width: 960px) {
  .ask-ai {
    padding: 8px 64px 56px;
  }
}
.box {
  position: relative;
  max-width: 1152px;
  margin: 0 auto;
  padding: 22px 24px 20px;
  border: 1px solid var(--mm-edge);
  border-radius: var(--mm-radius);
  background: var(--mm-surface);
}
.box::before,
.box::after {
  content: '';
  position: absolute;
  width: 16px;
  height: 16px;
  border: solid color-mix(in srgb, var(--mm-accent) 70%, transparent);
  pointer-events: none;
}
.box::before {
  top: -1px;
  left: -1px;
  border-width: 1px 0 0 1px;
  border-top-left-radius: var(--mm-radius);
}
.box::after {
  right: -1px;
  bottom: -1px;
  border-width: 0 1px 1px 0;
  border-bottom-right-radius: var(--mm-radius);
}
.eyebrow {
  display: flex;
  align-items: center;
  gap: 8px;
  margin: 0 0 8px;
  color: var(--mm-muted);
  font: 11px var(--mm-mono);
  letter-spacing: 0.08em;
}
.eyebrow i {
  font-style: normal;
  font-size: 7px;
  color: color-mix(in srgb, var(--mm-accent) 65%, var(--mm-muted));
}
h2 {
  margin: 0;
  font-size: 20px;
  font-weight: 650;
  line-height: 1.35;
  color: var(--mm-ink);
}
.lead {
  margin: 8px 0 0;
  max-width: 760px;
  font-size: 14px;
  line-height: 1.7;
  color: var(--mm-soft);
}
.addr-row {
  display: flex;
  align-items: stretch;
  gap: 8px;
  margin-top: 16px;
  max-width: 640px;
}
.addr {
  flex: 1;
  min-width: 0;
  display: flex;
  align-items: center;
  min-height: 38px;
  padding: 0 12px;
  border: 1px solid color-mix(in srgb, var(--mm-accent) 40%, var(--mm-edge));
  border-radius: 4px;
  background: var(--mm-bg);
  color: var(--mm-accent);
  font: 600 13px/1.4 var(--mm-mono);
  font-variant-numeric: tabular-nums;
  overflow-x: auto;
  white-space: nowrap;
  user-select: all;
}
.copy {
  flex: none;
  min-width: 72px;
  min-height: 38px;
  padding: 0 14px;
  border: 1px solid var(--mm-fill);
  border-radius: 4px;
  background: var(--mm-fill);
  color: var(--mm-on-accent);
  font: 600 13px/1 var(--mm-sans);
  cursor: pointer;
  transition: background-color 0.16s, border-color 0.16s, color 0.16s;
}
.copy:hover {
  background: color-mix(in srgb, var(--mm-fill) 85%, var(--mm-ink));
  border-color: color-mix(in srgb, var(--mm-fill) 85%, var(--mm-ink));
}
.copy.done {
  background: color-mix(in srgb, var(--mm-good) 10%, var(--mm-surface));
  border-color: color-mix(in srgb, var(--mm-good) 32%, var(--mm-edge));
  color: var(--mm-good);
}
.note {
  margin: 12px 0 0;
  font-size: 12px;
  line-height: 1.6;
  color: var(--mm-muted);
}
.note a {
  color: var(--mm-accent);
  font-family: var(--mm-mono);
  text-decoration: underline;
  text-decoration-color: color-mix(in srgb, var(--mm-accent) 45%, transparent);
  text-underline-offset: 3px;
}
.note a:hover {
  text-decoration-color: var(--mm-accent);
}
.sr-only {
  position: absolute;
  width: 1px;
  height: 1px;
  overflow: hidden;
  clip-path: inset(50%);
  white-space: nowrap;
}
@media (max-width: 480px) {
  .box {
    padding: 18px 16px 16px;
  }
  .addr-row {
    flex-direction: column;
  }
  .addr {
    padding: 8px 10px;
    font-size: 12px;
    white-space: normal;
    overflow-wrap: anywhere;
  }
}
</style>
