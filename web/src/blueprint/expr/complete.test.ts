import { describe, expect, it } from 'vitest'
import { complete, completeTemplate, type Scope } from './complete'

const SCOPE: Scope = {
  d1: {
    kind: 'struct',
    fields: {
      money: {
        kind: 'struct',
        fields: { answer: { kind: 'string', values: ['yes', 'no'] }, prob: { kind: 'number' } },
      },
    },
  },
  src: {
    kind: 'struct',
    fields: {
      message: { kind: 'struct', fields: { text: { kind: 'string' }, links: { kind: 'list' } } },
      sender: { kind: 'struct', fields: { id: { kind: 'number' }, is_bot: { kind: 'bool' } } },
      reply_message: { kind: 'struct', nullable: true, fields: { text: { kind: 'string' } } },
      reply_sender: { kind: 'struct', nullable: true, fields: { id: { kind: 'number' } } },
    },
  },
  d2: { kind: 'any' },
}

function at(text: string, scope: Scope = SCOPE) {
  const r = complete(text, text.length, scope)
  return r && { from: r.from, to: r.to, labels: r.options.map((o) => o.label), quote: r.quote }
}

describe('complete', () => {
  it('offers the blueprint ref names of the scope at the start of a new word', () => {
    expect(at('')).toEqual({ from: 0, to: 0, labels: ['d1', 'src', 'd2'], quote: undefined })
    expect(at('d1.money.prob >= 0.5 and ')).toMatchObject({ from: 25, to: 25, labels: ['d1', 'src', 'd2'] })
    expect(at('not (s')).toMatchObject({ from: 5, to: 6, labels: ['d1', 'src', 'd2'] })
  })

  it('offers the question IDs after d1.', () => {
    expect(at('d1.')).toMatchObject({ from: 3, to: 3, labels: ['money'] })
    expect(at('d1.mo')).toMatchObject({ from: 3, to: 5, labels: ['money'] })
  })

  it('offers the fields one level further down after d1.money.', () => {
    expect(at('d1.money.')).toMatchObject({ from: 9, to: 9, labels: ['answer', 'prob'] })
    const r = complete('d1.money.', 9, SCOPE)!
    expect(r.options).toEqual([
      { label: 'answer', kind: 'string' },
      { label: 'prob', kind: 'number' },
    ])
  })

  it('offers the blueprint variables of the event source after src.', () => {
    expect(at('src.')).toMatchObject({ labels: ['message', 'sender', 'reply_message', 'reply_sender'] })
    expect(at('src.reply_sender != nil and src.')).toMatchObject({ from: 32, labels: ['message', 'sender', 'reply_message', 'reply_sender'] })
  })

  it('offers the allowed values right after a comparison and an opening quote', () => {
    expect(at('d1.money.answer == "')).toEqual({ from: 20, to: 20, labels: ['yes', 'no'], quote: '"' })
    expect(at("d1.money.answer != 'y")).toEqual({ from: 20, to: 21, labels: ['yes', 'no'], quote: "'" })
    expect(at('d1.money.answer in ["yes", "')).toMatchObject({ from: 28, labels: ['yes', 'no'] })
  })

  it('offers no values for a string without allowed values, a closed string or a number', () => {
    expect(at('d1.money.prob == "')).toBeNull()
    expect(at('d1.money.answer == "yes"')).toBeNull()
    expect(at('d1.money.answer == "yes" and "')).toBeNull()
  })

  it('offers nothing after a path whose shape is any', () => {
    expect(at('d2.')).toBeNull()
    expect(at('d2.ad.')).toBeNull()
  })

  it('offers nothing after a path that does not lead to a structure', () => {
    expect(at('d1.money.prob.')).toBeNull()
    expect(at('d3.')).toBeNull()
    expect(at('d1.mony.')).toBeNull()
  })

  it('takes every candidate from the scope it is given', () => {
    expect(at('', {})).toMatchObject({ labels: [] })
    expect(at('', { jev: { kind: 'struct', fields: {} } })).toMatchObject({ labels: ['jev'] })
  })

  it('lists the fields of an event variable after src.sender.', () => {
    expect(at('src.sender.')).toEqual({ from: 11, to: 11, labels: ['id', 'is_bot'], quote: undefined })
    expect(at('src.message.l')).toMatchObject({ from: 12, to: 13, labels: ['text', 'links'] })
  })

  it('marks nullable blueprint variables', () => {
    const r = complete('src.', 4, SCOPE)!
    expect(r.options).toEqual([
      { label: 'message', kind: 'struct' },
      { label: 'sender', kind: 'struct' },
      { label: 'reply_message', kind: 'struct', nullable: true },
      { label: 'reply_sender', kind: 'struct', nullable: true },
    ])
  })

  it('takes the personal channel of a participant and its fields from the scope', () => {
    const scope: Scope = {
      src: {
        kind: 'struct',
        fields: {
          sender: {
            kind: 'struct',
            fields: {
              id: { kind: 'number' },
              personal_channel: {
                kind: 'struct',
                nullable: true,
                fields: {
                  id: { kind: 'number' },
                  title: { kind: 'string' },
                  username: { kind: 'string' },
                  subscribers: { kind: 'number' },
                  description: { kind: 'string' },
                },
              },
            },
          },
        },
      },
    }
    expect(complete('src.sender.', 11, scope)!.options).toEqual([
      { label: 'id', kind: 'number' },
      { label: 'personal_channel', kind: 'struct', nullable: true },
    ])
    expect(complete('src.sender.personal_channel.', 28, scope)!.options).toEqual([
      { label: 'id', kind: 'number' },
      { label: 'title', kind: 'string' },
      { label: 'username', kind: 'string' },
      { label: 'subscribers', kind: 'number' },
      { label: 'description', kind: 'string' },
    ])
    expect(at('src.sender.personal_channel != nil and src.sender.personal_channel.sub', scope)).toMatchObject({
      labels: ['id', 'title', 'username', 'subscribers', 'description'],
    })
    expect(at('src.sender.', SCOPE)).toMatchObject({ labels: ['id', 'is_bot'] })
  })

  it('offers nothing right after a value or inside a number', () => {
    expect(at('d1.money.prob >= 0.5')).toBeNull()
    expect(at('d1 ')).toBeNull()
    expect(at('count([1], #')).toBeNull()
  })

  it('uses the cursor, not the end of the text', () => {
    const text = 'd1. >= 0.5'
    expect(complete(text, 3, SCOPE)).toMatchObject({ from: 3, to: 3, options: [{ label: 'money', kind: 'struct' }] })
  })
})

describe('completeTemplate', () => {
  const tat = (text: string, cursor = text.length) => {
    const r = completeTemplate(text, cursor, SCOPE)
    return r && { from: r.from, to: r.to, labels: r.options.map((o) => o.label) }
  }

  it('offers nothing outside {{ }}', () => {
    expect(tat('hello d')).toBeNull()
    expect(tat('{{ d1 }} after')).toBeNull()
    expect(tat('src.')).toBeNull()
  })

  it('offers what the scope has inside a segment, at positions in the whole text', () => {
    expect(tat('😀 你好 {{ ')).toEqual({ from: 9, to: 9, labels: ['d1', 'src', 'd2'] })
    expect(tat('a {{ src.se')).toEqual({ from: 9, to: 11, labels: ['message', 'sender', 'reply_message', 'reply_sender'] })
    expect(tat('a {{ d1.money.answer == "y }} b', 26)).toMatchObject({ from: 25, to: 26, labels: ['yes', 'no'] })
    const text = 'x {{ d1. }} y'
    expect(tat(text, 8)).toEqual({ from: 8, to: 8, labels: ['money'] })
  })

  it('takes the candidates only from the scope', () => {
    expect(completeTemplate('{{ ', 3, {})!.options).toEqual([])
  })
})
