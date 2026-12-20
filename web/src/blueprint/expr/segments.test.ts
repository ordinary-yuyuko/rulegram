import { describe, expect, it } from 'vitest'
import { segmentAt, segments } from './segments'

const inner = (text: string) => segments(text).map((s) => text.slice(s.from, s.to))

describe('segments', () => {
  it('has no segments in plain text', () => {
    expect(segments('你好')).toEqual([])
    expect(segments('a }} b')).toEqual([])
  })

  it('takes each {{ up to the first }} after it, counting UTF-16 code units', () => {
    expect(segments('{{ src.sender.name }} 的消息已删除')).toEqual([{ from: 2, to: 19, closed: true }])
    expect(segments('😀{{ src.sender.nmae }}')).toEqual([{ from: 4, to: 21, closed: true }])
    expect(inner('a {{ d1.money.prob >= }} b')).toEqual([' d1.money.prob >= '])
    expect(inner('{{ "{{" }}')).toEqual([' "{{" '])
    expect(inner('{{ }}')).toEqual([' '])
    expect(inner('{{ 1 }}{{ 2 }} x {{3}}')).toEqual([' 1 ', ' 2 ', '3'])
  })

  it('runs an unclosed {{ to the end', () => {
    expect(segments('a {{ src.sender.name')).toEqual([{ from: 4, to: 20, closed: false }])
  })

  it('spans lines', () => {
    const text = '第一行 {{ src.sender\n.name }}\n第三行'
    expect(inner(text)).toEqual([' src.sender\n.name '])
  })

  it('finds the segment around a position, edges included', () => {
    const text = 'a {{ x }} b'
    expect(segmentAt(text, 1)).toBeUndefined()
    expect(segmentAt(text, 4)).toEqual({ from: 4, to: 7, closed: true })
    expect(segmentAt(text, 7)).toEqual({ from: 4, to: 7, closed: true })
    expect(segmentAt(text, 10)).toBeUndefined()
  })
})
