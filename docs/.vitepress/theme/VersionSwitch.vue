<script setup lang="ts">
import { computed } from 'vue'
import { useData, useRoute, withBase } from 'vitepress'
import { useVersions } from './versions'

const { theme, site } = useData()
const route = useRoute()
const versions = useVersions()

const current = computed(() => (site.value.base === '/' ? (versions.value?.latest ?? theme.value.docsVersion) : theme.value.docsVersion))
const label = computed(() => (current.value === 'dev' ? '开发版' : current.value))

const rel = computed(() => {
  const p = route.path
  const base = site.value.base
  return p.startsWith(base) ? p.slice(base.length) : p.replace(/^\//, '')
})

const items = computed(() => {
  const v = versions.value
  if (!v) return []
  const out: { text: string; href: string; active: boolean }[] = []
  if (v.latest) out.push({ text: `${v.latest}（最新）`, href: '/' + rel.value, active: site.value.base === '/' })
  for (const x of v.versions) {
    if (x.name === v.latest) continue
    out.push({ text: x.name, href: x.path + rel.value, active: site.value.base === x.path })
  }
  out.push({ text: '开发版', href: v.dev + rel.value, active: site.value.base === v.dev })
  return out
})
</script>

<template>
  <div v-if="items.length" class="version-switch">
    <details>
      <summary>{{ label }}</summary>
      <ul>
        <li v-for="i in items" :key="i.href">
          <a :href="i.href" :class="{ active: i.active }">{{ i.text }}</a>
        </li>
      </ul>
    </details>
  </div>
  <a v-else class="version-switch plain" :href="withBase('/')">{{ label }}</a>
</template>

<style scoped>
.version-switch {
  position: relative;
  margin-left: 12px;
  font: 600 11px/1 var(--mm-mono);
  font-variant-numeric: tabular-nums;
}
.version-switch.plain,
summary {
  display: inline-flex;
  align-items: center;
  gap: 6px;
  height: 24px;
  padding: 0 8px;
  border: 1px solid var(--mm-edge);
  border-radius: 4px;
  color: var(--mm-soft);
  transition: border-color 0.16s, color 0.16s;
}
.version-switch.plain:hover,
summary:hover,
details[open] > summary {
  border-color: var(--mm-edge-strong);
  color: var(--mm-ink);
}
summary {
  cursor: pointer;
  list-style: none;
}
summary::-webkit-details-marker {
  display: none;
}
summary::after {
  content: '';
  width: 4px;
  height: 4px;
  margin: -3px 1px 0 2px;
  border: solid currentColor;
  border-width: 0 1px 1px 0;
  transform: rotate(45deg);
}
ul {
  position: absolute;
  right: 0;
  top: 30px;
  min-width: 150px;
  margin: 0;
  padding: 5px;
  list-style: none;
  background: var(--mm-surface);
  border: 1px solid var(--mm-edge-strong);
  border-radius: 5px;
  box-shadow: var(--mm-shadow);
  z-index: 100;
}
li a {
  display: flex;
  align-items: center;
  gap: 8px;
  min-height: 28px;
  padding: 0 9px;
  border-radius: 3px;
  color: var(--mm-soft);
  white-space: nowrap;
}
li a:hover {
  background: var(--mm-hover);
  color: var(--mm-ink);
}
li a.active {
  color: var(--mm-accent);
  background: var(--mm-accent-soft);
}
li a.active::after {
  content: '';
  width: 5px;
  height: 5px;
  margin-left: auto;
  border: 1px solid var(--mm-accent);
  transform: rotate(45deg);
}
</style>
