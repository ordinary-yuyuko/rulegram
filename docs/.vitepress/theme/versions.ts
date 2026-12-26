import { ref } from 'vue'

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
