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
