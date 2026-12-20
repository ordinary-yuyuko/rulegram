export interface Segment {
  from: number
  to: number
  closed: boolean
}

export function segments(text: string): Segment[] {
  const out: Segment[] = []
  let i = 0
  for (;;) {
    const open = text.indexOf('{{', i)
    if (open < 0) return out
    const from = open + 2
    const close = text.indexOf('}}', from)
    if (close < 0) {
      out.push({ from, to: text.length, closed: false })
      return out
    }
    out.push({ from, to: close, closed: true })
    i = close + 2
  }
}

export function segmentAt(text: string, pos: number): Segment | undefined {
  return segments(text).find((s) => pos >= s.from && pos <= s.to)
}
