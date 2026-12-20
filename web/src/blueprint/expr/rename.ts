import { segments } from './segments'
import { tokenize } from './tokenize'

export function renameRef(text: string, old: string, next: string): string {
  if (old === '' || old === next) return text
  const tokens = tokenize(text)
  let out = ''
  let at = 0
  tokens.forEach((t, i) => {
    const prev = tokens[i - 1]
    if (t.type !== 'ident' || t.text !== old || prev?.text === '.' || prev?.text === '?.') return
    out += text.slice(at, t.from) + next
    at = t.to
  })
  return out + text.slice(at)
}

export function renameTemplateRef(text: string, old: string, next: string): string {
  if (old === '' || old === next) return text
  let out = ''
  let at = 0
  for (const s of segments(text)) {
    out += text.slice(at, s.from) + renameRef(text.slice(s.from, s.to), old, next)
    at = s.to
  }
  return out + text.slice(at)
}
