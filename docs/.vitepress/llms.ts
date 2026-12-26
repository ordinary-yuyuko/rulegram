import fs from 'node:fs'
import path from 'node:path'
import type { DefaultTheme, SiteConfig } from 'vitepress'
import { expandRefs } from './reference.ts'

export type Site = {
  origin: string
  base: string
  version: string
  title: string
  description: string
}

function frontmatter(src: string): { data: Record<string, string>; body: string } {
  const m = src.match(/^---\n([\s\S]*?)\n---\n?/)
  if (!m) return { data: {}, body: src }
  const data: Record<string, string> = {}
  for (const line of m[1].split('\n')) {
    const kv = line.match(/^(\w+):\s*(.*)$/)
    if (kv) data[kv[1]] = kv[2].replace(/^['"]|['"]$/g, '')
  }
  return { data, body: src.slice(m[0].length) }
}

// 只改代码块外面的部分；代码块里以 # 开头的是注释，不是标题。
function outsideFences(src: string, fn: (s: string) => string): string {
  return src
    .split(/(^```[\s\S]*?^```$)/m)
    .map((part, i) => (i % 2 === 1 ? part : fn(part)))
    .join('')
}

export function mdPath(page: string): string {
  return page.replace(/\.md$/, '') + '.md'
}

function pageURL(site: Site, page: string): string {
  return site.origin + site.base + mdPath(page)
}

function resolveLink(site: Site, page: string, href: string): string {
  if (/^[a-z]+:/i.test(href) || href.startsWith('#')) return href
  const [p, hash] = href.split('#')
  let target = p.startsWith('/') ? p.slice(1) : path.posix.join(path.posix.dirname(page), p)
  target = path.posix.normalize(target)
  if (target === '.' || target.endsWith('/') || p.endsWith('/') || target === '') target = path.posix.join(target, 'index')
  if (!/\.[a-z0-9]+$/i.test(target)) target += '.md'
  return site.origin + site.base + target.replace(/^\.\//, '') + (hash ? '#' + hash : '')
}

// 把站点的 Markdown 源转成 LLM 能直接读的纯 Markdown：展开生成的参考内容和代码片段引用，
// 去掉 VitePress 专有的语法，站内链接换成带域名的 .md 地址。
export function toPlainMarkdown(site: Site, srcDir: string, page: string): { title: string; description: string; body: string } {
  const raw = fs.readFileSync(path.join(srcDir, page), 'utf8')
  const { data, body: rest } = frontmatter(raw)
  let body = expandRefs(rest)
  body = body.replace(/^<<<\s+@\/(\S+?)(\{(\w+)\})?\s*$/gm, (_, file: string, _l, lang: string | undefined) => {
    const text = fs.readFileSync(path.join(srcDir, file), 'utf8').trimEnd()
    const ext = lang ?? path.extname(file).slice(1)
    return '```' + ext + '\n' + text + '\n```'
  })
  body = outsideFences(body, (t) =>
    t
      .replace(/^::: (\w+)(?: (.*))?\n([\s\S]*?)\n:::$/gm, (_, _kind: string, title: string | undefined, inner: string) => {
        const lines = (title ? [`**${title}**`, ''] : []).concat(inner.split('\n'))
        return lines.map((l) => (l ? `> ${l}` : '>')).join('\n')
      })
      .replace(/^ *<div class="shot">\n *<img [^>]*alt="([^"]*)"[^>]*>\n(?: *<img [^>]*>\n)* *<\/div>$/gm, '（截图：$1）')
      .replace(/^<div class="shot-pair">\n([\s\S]*?)\n<\/div>$/gm, (_, inner: string) => inner.replace(/^ +/gm, '').replace(/\n/g, '\n\n'))
      .replace(/^(#{1,6} .*?)\s*\{#[^}]+\}$/gm, '$1')
      .replace(/(?<!!)\[([^\]]+)\]\(([^)\s]+)\)(\{target="_self"\})?/g, (_, text: string, href: string, self?: string) =>
        // target="_self" 标的是文档站之外的页面（比如在线演示），没有对应的 .md
        `[${text}](${self && href.startsWith('/') ? site.origin + site.base + href.slice(1) : resolveLink(site, page, href)})`,
      ),
  )
  const title = body.match(/^# (.+)$/m)?.[1] ?? data.title ?? ''
  return { title, description: data.description ?? '', body: body.trim() + '\n' }
}

function homeMarkdown(site: Site, srcDir: string): string {
  const raw = fs.readFileSync(path.join(srcDir, 'index.md'), 'utf8')
  const lines = [`# ${site.title}`, '', `> ${site.description}`, '']
  const tagline = raw.match(/^\s+tagline:\s*(.+)$/m)?.[1]
  if (tagline) lines.push(tagline, '')
  for (const m of raw.matchAll(/- title: (.+)\n\s+details: (.+)/g)) lines.push(`- **${m[1]}**：${m[2]}`)
  lines.push('', `文档目录见 ${site.origin}${site.base}llms.txt。`)
  return lines.join('\n') + '\n'
}

function versionLabel(site: Site): string {
  if (site.version === 'dev') return 'dev（开发版，跟随 master 分支，可能包含还没发布的功能）'
  return site.base === '/' ? `${site.version}（最新正式版）` : site.version
}

function htmlURL(site: Site, page: string): string {
  const p = page.replace(/\.md$/, '')
  return site.origin + site.base + (p === 'index' ? '' : p.replace(/(^|\/)index$/, '$1'))
}

// 写在每个 .md 最前面：AI 常常只拿到单独一页，要让它知道这是哪个版本、去哪里找同一版本的其他页面。
function mdHeader(site: Site, page: string): string {
  return [
    `> ${site.title} 文档 · 版本：${versionLabel(site)}`,
    `> 本版本的文档目录：${site.origin}${site.base}llms.txt · 网页版：${htmlURL(site, page)}`,
    '',
    '',
  ].join('\n')
}

type Item = { text: string; page: string }
type Section = { text: string; items: Item[] }

function sections(sidebar: DefaultTheme.SidebarItem[]): Section[] {
  return sidebar.map((s) => ({
    text: s.text ?? '',
    items: (s.items ?? []).map((i) => {
      const link = (i.link ?? '').replace(/^\//, '')
      return { text: i.text ?? '', page: (link === '' || link.endsWith('/') ? link + 'index' : link) + '.md' }
    }),
  }))
}

export function writeLLMFiles(site: Site, config: SiteConfig, sidebar: DefaultTheme.SidebarItem[]) {
  const { srcDir, outDir } = config
  const docs = new Map<string, ReturnType<typeof toPlainMarkdown>>()
  for (const page of config.pages) {
    if (page === 'index.md') {
      fs.writeFileSync(path.join(outDir, 'index.md'), mdHeader(site, page) + homeMarkdown(site, srcDir))
      continue
    }
    const doc = toPlainMarkdown(site, srcDir, page)
    docs.set(page, doc)
    const dest = path.join(outDir, mdPath(page))
    fs.mkdirSync(path.dirname(dest), { recursive: true })
    fs.writeFileSync(dest, mdHeader(site, page) + doc.body)
  }

  const versionNote = `文档版本：${versionLabel(site)}。`
  const index = [
    `# ${site.title}`,
    '',
    `> ${site.description}`,
    '',
    `${versionNote}最新正式版的文档索引在 ${site.origin}/llms.txt，开发版在 ${site.origin}/dev/llms.txt，全部版本列在 ${site.origin}/versions.json。每个页面都有对应的 .md 地址；全部内容合在一起见 ${site.origin}${site.base}llms-full.txt。`,
  ]
  const full = [`# ${site.title}`, '', `> ${site.description}`, '', versionNote]
  for (const s of sections(sidebar)) {
    index.push('', `## ${s.text}`, '')
    for (const i of s.items) {
      const doc = docs.get(i.page)
      if (!doc) throw new Error(`docs: 侧边栏里的 ${i.page} 不存在`)
      index.push(`- [${i.text}](${pageURL(site, i.page)})${doc.description ? `：${doc.description}` : ''}`)
      full.push('', '---', '', `来源：${pageURL(site, i.page)}`, '', outsideFences(doc.body, (t) => t.replace(/^(#+) /gm, '#$1 ')).trim())
    }
  }
  fs.writeFileSync(path.join(outDir, 'llms.txt'), index.join('\n') + '\n')
  fs.writeFileSync(path.join(outDir, 'llms-full.txt'), full.join('\n') + '\n')
}
