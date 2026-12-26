import zh from '../../web/src/i18n/zh-CN.ts'
import data from '../reference/data.json' with { type: 'json' }
import { decisionFieldDesc, fieldDesc, kvFieldDesc, limitDesc } from '../reference/fields.ts'

type Shape = {
  kind: string
  fields?: Record<string, Shape>
  values?: string[]
  nullable?: boolean
  unit?: boolean
}

type Field = { name: string; shape: Shape }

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

// 缺文案或说明时让构建失败，免得代码里加了节点、字段，文档悄悄漏掉。
function term(path: string): string {
  const v = lookup(path)
  if (v === undefined) throw new Error(`docs: web/src/i18n/zh-CN.ts 里没有 ${path}`)
  return v
}

function termOr(path: string, fallback: string): string {
  return lookup(path) ?? fallback
}

function need(table: Record<string, string> | undefined, key: string, where: string): string {
  const v = table?.[key]
  if (v === undefined) throw new Error(`docs: docs/reference/fields.ts 里没有 ${where} 的说明`)
  return v
}

const cell = (s: string) => s.replace(/\|/g, '\\|').replace(/\n/g, ' ')
const code = (s: string) => '`' + s + '`'

function table(head: string[], rows: string[][]): string {
  return [
    `| ${head.join(' | ')} |`,
    `|${head.map(() => '---').join('|')}|`,
    ...rows.map((r) => `| ${r.map(cell).join(' | ')} |`),
  ].join('\n')
}

const kindLabel: Record<string, string> = {
  string: '字符串',
  number: '数',
  bool: '布尔',
  list: '字符串列表',
  struct: '对象',
  any: '任意',
}

function shapeLabel(s: Shape): string {
  let out = kindLabel[s.kind] ?? s.kind
  if (s.unit) out += '（0–1）'
  if (s.nullable) out += '，可能为空'
  return out
}

function valuesNote(s: Shape): string {
  return s.values?.length ? ' 取值：' + s.values.map((v) => code(`"${v}"`)).join('、') : ''
}

function fieldRows(
  fields: Field[],
  desc: Record<string, string> | undefined,
  where: string,
  sub?: Record<string, Record<string, string>>,
  prefix = '',
): string[][] {
  const out: string[][] = []
  for (const f of fields) {
    const path = prefix ? `${prefix}.${f.name}` : f.name
    out.push([code(path), shapeLabel(f.shape), need(desc, f.name, `${where} ${path}`) + valuesNote(f.shape)])
    if (sub && f.shape.kind === 'struct' && f.shape.fields) {
      const nested = Object.entries(f.shape.fields).map(([name, shape]) => ({ name, shape }))
      out.push(...fieldRows(nested, sub[f.name], where, sub, path))
    }
  }
  return out
}

const portKind: Record<string, string> = {
  exec_in: '执行输入',
  exec_out: '执行输出',
  data_in: '数据输入',
  var: '输出变量',
}

const typeName = (t: string) => termOr(`blueprintTerms.type.${t}`, t)

function nodes(): string {
  return data.node_kinds
    .map((k) => {
      const ports = k.ports.map((p) => [
        `${termOr(`blueprintTerms.port.${p.name}`, p.name)} ${code(p.name)}`,
        portKind[p.kind] ?? p.kind,
        p.type ? typeName(p.type) : '',
        p.required ? '是' : '',
      ])
      return [
        `### ${term(`blueprintTerms.kind.${k.kind}`)} {#${k.kind}}`,
        term(`blueprintTerms.kindDesc.${k.kind}`),
        `代码名 ${code(k.kind)}，蓝图引用名默认以 ${code(k.ref_prefix)} 开头。`,
        table(['端口', '类别', '类型', '必须接'], ports),
      ].join('\n\n')
    })
    .join('\n\n')
}

function events(): string {
  return data.events
    .map((e) => {
      const rows = e.vars.map((v) => [
        code(`src.${v.name}`),
        termOr(`blueprintTerms.port.${v.name}`, v.name),
        typeName(v.type) + (v.nullable ? '，可能为空' : ''),
      ])
      return [`#### ${term(`blueprintTerms.event.${e.event}`)} ${code(e.event)} {#event-${e.event}}`, table(['变量', '是什么', '类型'], rows)].join('\n\n')
    })
    .join('\n\n')
}

const typeOrder = ['participant', 'message', 'member_join', 'join_request']

function types(): string {
  const known = new Set(data.types.map((t) => t.type))
  for (const t of known) if (!typeOrder.includes(t)) throw new Error(`docs: docs/.vitepress/reference.ts 的 typeOrder 里没有类型 ${t}`)
  return typeOrder
    .filter((t) => known.has(t))
    .map((t) => {
      const fields = data.types.find((x) => x.type === t)!.fields as Field[]
      return [
        `#### ${typeName(t)} ${code(t)} {#type-${t}}`,
        table(['字段', '类型', '说明'], fieldRows(fields, fieldDesc[t], typeName(t), fieldDesc)),
      ].join('\n\n')
    })
    .join('\n\n')
}

function decision(): string {
  return data.decision
    .map((d) => {
      const choice = d.question_type === 'choice'
      const rows = Object.entries(d.shape.fields as Record<string, Shape>).map(([name, shape]) => {
        const desc = need(decisionFieldDesc, name, `决策节点答案字段 ${name}`)
        if (name === 'answer' && choice) {
          const extra = shape.values?.includes('uncertain') ? '，或 `"uncertain"`' : ''
          return [code(name), shapeLabel({ kind: shape.kind }), `${desc}选项名之一${extra}。`]
        }
        return [code(name), shapeLabel(shape), desc + valuesNote(shape)]
      })
      const title = `${d.decision_protocol ? '决策协议' : 'LLM 协议'}，${choice ? '选择题' : '是非题'}`
      return [`#### ${title}`, table(['字段', '类型', '说明'], rows)].join('\n\n')
    })
    .join('\n\n')
}

function kvOps(write: boolean): string {
  return data.kv_ops
    .filter((o) => !!o.write === write)
    .map((o) => {
      const all = o.result.fields as Record<string, Shape>
      for (const n of Object.keys(all)) need(kvFieldDesc, n, `KV 结果字段 ${n}`)
      const fields = Object.keys(kvFieldDesc)
        .filter((n) => n in all)
        .map((name) => ({ name, shape: all[name] }))
      return [
        `### ${term(`blueprintEditor.kv.ops.${o.op}`)} ${code(o.op)} {#${o.op}}`,
        term(`blueprintEditor.kv.opDesc.${o.op}`),
        table(['字段', '类型', '说明'], fieldRows(fields, kvFieldDesc, 'KV 结果')),
      ].join('\n\n')
    })
    .join('\n\n')
}

function duration(sec: number): string {
  if (sec < 3600 || sec % 3600 !== 0) return ''
  const d = Math.floor(sec / 86400)
  const h = Math.floor((sec % 86400) / 3600)
  return `（${[d && `${d} 天`, h && `${h} 小时`].filter(Boolean).join(' ')}）`
}

function limits(): string {
  const values = data.limits as Record<string, number>
  for (const k of Object.keys(values)) if (!limitDesc[k]) throw new Error(`docs: docs/reference/fields.ts 里没有限额 ${k} 的说明`)
  const rows = Object.entries(limitDesc).map(([k, [label, unit]]) => {
    const v = values[k]
    return [label, `${v} ${unit}${unit === '秒' ? duration(v) : ''}`]
  })
  return table(['项目', '上限'], rows)
}

function functions(): string {
  return data.expr.functions.map(code).join('、')
}

const blocks: Record<string, () => string> = {
  nodes,
  events,
  types,
  decision,
  'kv-read': () => kvOps(false),
  'kv-write': () => kvOps(true),
  limits,
  functions,
}

const values: Record<string, () => string | number> = {
  'node-count': () => data.node_kinds.length,
  'function-count': () => data.expr.functions.length,
  'expr-max-len': () => data.expr.max_len,
  'expr-max-nodes': () => data.expr.max_nodes,
}

// 把 Markdown 里的 <!--ref:名字--> 换成从代码生成的内容。站点渲染、站内搜索和给 LLM 读的 .md 都走这里，三者内容一致。
export function expandRefs(src: string): string {
  return src.replace(/<!--ref:([a-z-]+)-->/g, (_, name: string) => {
    if (blocks[name]) return blocks[name]()
    if (values[name]) return String(values[name]())
    throw new Error(`docs: 没有叫 ${name} 的参考内容`)
  })
}
