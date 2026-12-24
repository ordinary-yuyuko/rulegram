import { describe, expect, it } from 'vitest'
import type { Graph } from '../api/gen/types.gen'
import { changeKey, GraphHistory } from './history'

const node = (id: string, over: Partial<NonNullable<Graph['nodes']>[number]> = {}) =>
  ({ id, kind: 'stop', name: id, ref: id, position: { x: 0, y: 0 }, config: {}, ...over }) as NonNullable<Graph['nodes']>[number]

const graph = (nodes: NonNullable<Graph['nodes']>, edges: Graph['edges'] = []): Graph => ({ schema: 2, nodes, edges })

describe('GraphHistory', () => {
  it('undoes and redoes one step at a time', () => {
    const h = new GraphHistory()
    h.reset('a')
    expect(h.canUndo).toBe(false)
    h.record('b', null)
    h.record('c', null)
    expect(h.undo()).toBe('b')
    expect(h.undo()).toBe('a')
    expect(h.undo()).toBeNull()
    expect(h.canRedo).toBe(true)
    expect(h.redo()).toBe('b')
    expect(h.redo()).toBe('c')
    expect(h.redo()).toBeNull()
  })

  it('merges consecutive changes with the same key into one step until sealed', () => {
    const h = new GraphHistory()
    h.reset('')
    h.record('h', 'name:n1')
    h.record('he', 'name:n1')
    h.record('hey', 'name:n1')
    h.seal()
    h.record('hey!', 'name:n1')
    expect(h.undo()).toBe('hey')
    expect(h.undo()).toBe('')
  })

  it('starts a new step when the key changes', () => {
    const h = new GraphHistory()
    h.reset('0')
    h.record('1', 'a')
    h.record('2', 'b')
    expect(h.undo()).toBe('1')
  })

  it('drops the redo steps once something new is recorded', () => {
    const h = new GraphHistory()
    h.reset('a')
    h.record('b', null)
    h.undo()
    h.record('c', null)
    expect(h.canRedo).toBe(false)
    expect(h.undo()).toBe('a')
  })

  it('ignores a state equal to the present one, such as the one an undo just put back', () => {
    const h = new GraphHistory()
    h.reset('a')
    h.record('b', null)
    h.undo()
    h.record('a', null)
    expect(h.canRedo).toBe(true)
  })

  it('replaces the present without adding a step', () => {
    const h = new GraphHistory()
    h.reset('a')
    h.record('b', null)
    h.replace('b2')
    expect(h.undo()).toBe('a')
    expect(h.redo()).toBe('b2')
  })

  it('keeps at most the limit of steps', () => {
    const h = new GraphHistory(3)
    h.reset('0')
    for (const s of ['1', '2', '3', '4', '5']) h.record(s, null)
    expect([h.undo(), h.undo(), h.undo(), h.undo()]).toEqual(['4', '3', '2', null])
  })

  it('forgets everything on reset', () => {
    const h = new GraphHistory()
    h.reset('a')
    h.record('b', null)
    h.reset('x')
    expect(h.canUndo).toBe(false)
    expect(h.canRedo).toBe(false)
  })
})

describe('changeKey', () => {
  it('names a move when only positions changed', () => {
    const a = graph([node('n1'), node('n2')])
    const b = graph([node('n1', { position: { x: 4, y: 8 } }), node('n2')])
    expect(changeKey(a, b)).toBe('move:n1')
  })

  it('has no key when nodes or edges were added or removed', () => {
    const a = graph([node('n1')])
    expect(changeKey(a, graph([node('n1'), node('n2')]))).toBeNull()
    expect(changeKey(a, graph([node('n1')], [{ id: 'e1', from: { node: 'n1', port: 'out' }, to: { node: 'n1', port: 'in' } }]))).toBeNull()
  })

  it('has no key when something other than positions changed', () => {
    expect(changeKey(graph([node('n1')]), graph([node('n1', { name: 'x', position: { x: 4, y: 0 } })]))).toBeNull()
  })
})
