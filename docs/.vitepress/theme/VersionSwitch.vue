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
  font-size: 13px;
  font-weight: 500;
}
.version-switch.plain {
  color: var(--vp-c-text-2);
}
summary {
  cursor: pointer;
  color: var(--vp-c-text-2);
  list-style: none;
}
summary::after {
  content: ' ▾';
}
ul {
  position: absolute;
  right: 0;
  top: 28px;
  min-width: 140px;
  margin: 0;
  padding: 6px 0;
  list-style: none;
  background: var(--vp-c-bg-elv);
  border: 1px solid var(--vp-c-divider);
  border-radius: 8px;
  box-shadow: var(--vp-shadow-3);
  z-index: 100;
}
li a {
  display: block;
  padding: 4px 14px;
  color: var(--vp-c-text-1);
  white-space: nowrap;
}
li a:hover {
  color: var(--vp-c-brand-1);
}
li a.active {
  color: var(--vp-c-brand-1);
}
</style>
