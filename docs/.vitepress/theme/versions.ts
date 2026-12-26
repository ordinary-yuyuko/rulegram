import { computed, ref } from 'vue'
import { useData, useRoute } from 'vitepress'

export type Versions = {
  latest: string | null
  versions: { name: string; tag: string; path: string }[]
  dev: string
}

const state = ref<Versions | null>(null)
let started = false

// versions.json 放在站点根目录，每次部署都重新生成；旧版本的页面在浏览器里读它，才能看到之后发布的版本。
export function useVersions() {
  if (!started && typeof window !== 'undefined') {
    started = true
    fetch('/versions.json')
      .then((r) => (r.ok ? r.json() : null))
      .then((v: Versions | null) => {
        state.value = v
      })
      .catch(() => {})
  }
  return state
}

export type VersionItem = { text: string; href: string; active: boolean }

export function useVersionItems() {
  const { theme, site } = useData()
  const route = useRoute()
  const versions = useVersions()

  const current = computed(() =>
    site.value.base === '/' ? (versions.value?.latest ?? theme.value.docsVersion) : theme.value.docsVersion,
  )
  const label = computed(() => (current.value === 'dev' ? '开发版' : current.value))

  const rel = computed(() => {
    const p = route.path
    const base = site.value.base
    return p.startsWith(base) ? p.slice(base.length) : p.replace(/^\//, '')
  })

  const items = computed(() => {
    const v = versions.value
    if (!v) return []
    const out: VersionItem[] = []
    if (v.latest) out.push({ text: `${v.latest}（最新）`, href: '/' + rel.value, active: site.value.base === '/' })
    for (const x of v.versions) {
      if (x.name === v.latest) continue
      out.push({ text: x.name, href: x.path + rel.value, active: site.value.base === x.path })
    }
    out.push({ text: '开发版', href: v.dev + rel.value, active: site.value.base === v.dev })
    return out
  })

  return { label, items }
}
