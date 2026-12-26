import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { effectScope, nextTick, ref } from 'vue'
import type { BlueprintCheck, Graph } from '../api/gen/types.gen'
import { CHECK_DELAY, checkKey, useGraphCheck } from './check'

const api = vi.hoisted(() => ({ checkBlueprintGraph: vi.fn() }))
vi.mock('../api/gen/sdk.gen', () => api)

function graph(expr: string, x = 0): Graph {
  return {
    schema: 2,
    nodes: [
      { id: 'src', kind: 'event_source', name: '消息源', ref: 'src', position: { x: 0, y: 0 }, config: { event: 'message' } },
      { id: 'c1', kind: 'condition', name: '条件', ref: 'c1', position: { x, y: 0 }, config: { expr } },
    ],
    edges: [{ id: 'e1', from: { node: 'src', port: 'out' }, to: { node: 'c1', port: 'in' } }],
  }
}

function result(over: Partial<BlueprintCheck> = {}): BlueprintCheck {
  return { errors: [], warnings: [], ref_inputs: {}, scope: {}, ...over }
}

function ok(data: BlueprintCheck) {
  return { data, response: new Response(null, { status: 200 }) }
}

function deferred<T>() {
  let resolve!: (v: T) => void
  let reject!: (e: unknown) => void
  const promise = new Promise<T>((a, b) => {
    resolve = a
    reject = b
  })
  return { promise, resolve, reject }
}

function setup(start: Graph | null = graph('true'), readonly = false) {
  const g = ref<Graph | null>(start)
  const ro = ref(readonly)
  const scope = effectScope()
  const check = scope.run(() => useGraphCheck({ groupId: () => 12, graph: () => g.value, readonly: () => ro.value }))!
  return { g, ro, check, stop: () => { scope.stop(); } }
}

async function settle() {
  await vi.advanceTimersByTimeAsync(CHECK_DELAY)
  await nextTick()
}

describe('useGraphCheck', () => {
  beforeEach(() => {
    vi.useFakeTimers()
    api.checkBlueprintGraph.mockReset()
    api.checkBlueprintGraph.mockResolvedValue(ok(result()))
  })
  afterEach(() => vi.useRealTimers())

  it('checks once after a graph is opened', async () => {
    const { stop } = setup()
    expect(api.checkBlueprintGraph).not.toHaveBeenCalled()
    await settle()
    expect(api.checkBlueprintGraph).toHaveBeenCalledTimes(1)
    expect(api.checkBlueprintGraph).toHaveBeenCalledWith({ path: { group_id: 12 }, body: { graph: graph('true') } })
    stop()
  })

  it('sends one request for several changes within 300 ms, with the latest graph', async () => {
    const { g, stop } = setup()
    await settle()
    api.checkBlueprintGraph.mockClear()
    g.value = graph('d1.money.prob')
    await vi.advanceTimersByTimeAsync(100)
    g.value = graph('d1.money.prob >=')
    await vi.advanceTimersByTimeAsync(CHECK_DELAY - 1)
    g.value = graph('d1.money.prob >= 0.5')
    await vi.advanceTimersByTimeAsync(CHECK_DELAY - 1)
    expect(api.checkBlueprintGraph).not.toHaveBeenCalled()
    await vi.advanceTimersByTimeAsync(1)
    expect(api.checkBlueprintGraph).toHaveBeenCalledTimes(1)
    expect(api.checkBlueprintGraph.mock.calls[0][0].body.graph).toEqual(graph('d1.money.prob >= 0.5'))
    stop()
  })

  it('does not check again when only a position changed', async () => {
    const { g, stop } = setup()
    await settle()
    g.value = graph('true', 480)
    await settle()
    expect(api.checkBlueprintGraph).toHaveBeenCalledTimes(1)
    expect(checkKey(graph('true', 480))).toBe(checkKey(graph('true')))
    expect(checkKey(graph('false'))).not.toBe(checkKey(graph('true')))
    stop()
  })

  it('drops a result that comes back after a newer request was sent', async () => {
    const first = deferred<ReturnType<typeof ok>>()
    const second = deferred<ReturnType<typeof ok>>()
    api.checkBlueprintGraph.mockReturnValueOnce(first.promise).mockReturnValueOnce(second.promise)
    const { g, check, stop } = setup(graph('d1 != nil'))
    await settle()
    g.value = graph('d2 != nil')
    await settle()
    second.resolve(ok(result({ ref_inputs: { c1: { inputs: [{ port: 'd2', node: 'k2', var: 'result', type: 'decision', from: 0, to: 2 }] } } })))
    await vi.runAllTimersAsync()
    first.resolve(ok(result({ ref_inputs: { c1: { inputs: [{ port: 'd1', node: 'k1', var: 'result', type: 'decision', from: 0, to: 2 }] } } })))
    await vi.runAllTimersAsync()
    expect(check.refInputs.value.c1.inputs!.map((i) => i.port)).toEqual(['d2'])
    stop()
  })

  it('keeps the last result when a request fails, and tries again on the next change', async () => {
    const { g, check, stop } = setup()
    api.checkBlueprintGraph.mockResolvedValueOnce(ok(result({ errors: [{ location: 'nodes/c1/config/expr', code: 'expr_syntax', from: 0, to: 2 }] })))
    await settle()
    expect(check.errors.value.map((e) => e.code)).toEqual(['expr_syntax'])
    api.checkBlueprintGraph.mockResolvedValueOnce({ data: undefined, error: { status: 503 }, response: new Response(null, { status: 503 }) })
    g.value = graph('false')
    await settle()
    expect(check.errors.value.map((e) => e.code)).toEqual(['expr_syntax'])
    api.checkBlueprintGraph.mockRejectedValueOnce(new TypeError('network'))
    g.value = graph('true')
    await settle()
    expect(check.errors.value.map((e) => e.code)).toEqual(['expr_syntax'])
    g.value = graph('true and true')
    await settle()
    expect(api.checkBlueprintGraph).toHaveBeenCalledTimes(4)
    expect(check.errors.value).toEqual([])
    stop()
  })

  it('does not check while read-only', async () => {
    const { g, ro, stop } = setup(graph('true'), true)
    await settle()
    g.value = graph('false')
    await settle()
    expect(api.checkBlueprintGraph).not.toHaveBeenCalled()
    ro.value = false
    await settle()
    expect(api.checkBlueprintGraph).toHaveBeenCalledTimes(1)
    ro.value = true
    g.value = graph('true')
    await settle()
    expect(api.checkBlueprintGraph).toHaveBeenCalledTimes(1)
    stop()
  })

  it('waits for a graph, and forgets the result on reset', async () => {
    const { g, check, stop } = setup(null)
    await settle()
    expect(api.checkBlueprintGraph).not.toHaveBeenCalled()
    api.checkBlueprintGraph.mockResolvedValue(ok(result({ warnings: [{ location: 'nodes/c1/config/expr', code: 'expr_out_of_range', from: 0, to: 2 }] })))
    g.value = graph('true')
    await settle()
    expect(check.warnings.value).toHaveLength(1)
    check.reset()
    expect(check.result.value).toBeNull()
    await settle()
    expect(api.checkBlueprintGraph).toHaveBeenCalledTimes(2)
    expect(check.warnings.value).toHaveLength(1)
    stop()
  })

  it('stops its timer with its scope', async () => {
    const { g, stop } = setup()
    g.value = graph('false')
    await nextTick()
    stop()
    await settle()
    expect(api.checkBlueprintGraph).not.toHaveBeenCalled()
  })

  it('says when the check failed and checks again on retry', async () => {
    api.checkBlueprintGraph.mockResolvedValueOnce({ data: undefined, error: {}, response: new Response(null, { status: 500 }) })
    const { check, stop } = setup()
    await settle()
    expect(check.failed.value).toBe(true)
    check.retry()
    await nextTick()
    await vi.advanceTimersByTimeAsync(0)
    expect(api.checkBlueprintGraph).toHaveBeenCalledTimes(2)
    expect(check.failed.value).toBe(false)
    stop()
  })
})
