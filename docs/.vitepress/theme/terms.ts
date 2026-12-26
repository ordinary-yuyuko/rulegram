import zh from '../../../web/src/i18n/zh-CN'
import data from '../../reference/data.json'

export { data }

export type Shape = {
  kind: string
  fields?: Record<string, Shape>
  values?: string[]
  nullable?: boolean
  unit?: boolean
}

// 管理面板的文案按 vue-i18n 语法转义了 { } @ 等字符（写成 {'@'}），这里还原成原字符。
function unescape(s: string): string {
  return s.replace(/\{'([^']*)'\}/g, '$1')
}

function lookup(path: string): string | undefined {
  let cur: unknown = zh
  for (const k of path.split('.')) {
    if (cur === null || typeof cur !== 'object') return undefined
    cur = (cur as Record<string, unknown>)[k]
  }
  return typeof cur === 'string' ? unescape(cur) : undefined
}

// 缺文案时让构建失败，免得代码里加了节点或端口，文档悄悄漏掉。
export function term(path: string): string {
  const v = lookup(path)
  if (v === undefined) throw new Error(`docs: web/src/i18n/zh-CN.ts 里没有 ${path}`)
  return v
}

export function termOr(path: string, fallback: string): string {
  return lookup(path) ?? fallback
}

const kindLabel: Record<string, string> = {
  string: '字符串',
  number: '数',
  bool: '布尔',
  list: '字符串列表',
  struct: '对象',
  any: '任意',
}

export function shapeLabel(s: Shape): string {
  let out = kindLabel[s.kind] ?? s.kind
  if (s.unit) out += '（0–1）'
  if (s.nullable) out += '，可能为空'
  return out
}
