export const PROJECT_URL = 'https://github.com/madousho-ai/madoumaki'

export interface BuildInfo {
  tag: string
  commit: string
  commitTime: string
  dirty: boolean
}

const SHORT = 12

export const build: BuildInfo = {
  tag: import.meta.env.MADOUMAKI_BUILD_TAG ?? '',
  commit: import.meta.env.MADOUMAKI_BUILD_COMMIT ?? '',
  commitTime: import.meta.env.MADOUMAKI_BUILD_COMMIT_TIME ?? '',
  dirty: import.meta.env.MADOUMAKI_BUILD_DIRTY === 'true',
}

export function shortCommit(b: BuildInfo): string {
  return b.commit.slice(0, SHORT)
}

// 与 internal/buildinfo 的 Label 一致：有 tag 显示 tag 和短哈希，没有只显示短哈希
export function buildLabel(b: BuildInfo): string {
  if (!b.commit) return 'dev'
  return b.tag ? `${b.tag} ${shortCommit(b)}` : shortCommit(b)
}

function entryScript(doc: Document): string | null {
  return doc.querySelector<HTMLScriptElement>('script[type="module"][src]')?.getAttribute('src') ?? null
}

// 前端嵌在二进制里，升级后旧标签页还跑着旧前端。index.html 以 no-cache 提供，入口脚本名带内容哈希，
// 所以按入口脚本名判断，不按提交哈希：从有改动的工作区重新构建时提交哈希不变，脚本名会变。
export async function frontendOutdated(fetchImpl: typeof fetch = fetch): Promise<boolean> {
  const mine = entryScript(document)
  if (!mine) return false
  const res = await fetchImpl(import.meta.env.BASE_URL, { cache: 'no-store' })
  if (!res.ok) return false
  const served = entryScript(new DOMParser().parseFromString(await res.text(), 'text/html'))
  return served !== null && served !== mine
}
