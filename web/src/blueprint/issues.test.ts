import { describe, expect, it } from 'vitest'
import type { BlueprintProblem } from '../api/gen/types.gen'
import type { FieldError } from '../api/result'
import { countIssues, fieldIssues, issuesUnder, locate, portIssues, problemOf } from './issues'

const CHECK: BlueprintProblem[] = [
  { location: 'graph', code: 'too_many_nodes' },
  { location: 'nodes/k1', code: 'unreachable' },
  { location: 'nodes/c1/ports/d1', code: 'input_unconnected' },
  { location: 'nodes/c1/ref', code: 'ref_reserved' },
  { location: 'nodes/c1/config/expr', code: 'expr_unknown_field', from: 3, to: 7, param: 'mony', detail: '' },
  { location: 'edges/e2', code: 'edge_type_mismatch', param: 'event,decision' },
]

const REFUSED: FieldError[] = [
  { location: 'graph', message: 'too_many_nodes' },
  { location: 'nodes/k1', message: 'unreachable' },
  { location: 'nodes/c1/ports/d1', message: 'input_unconnected' },
  { location: 'nodes/c1/ref', message: 'ref_reserved' },
  { location: 'nodes/c1/config/expr', message: 'expr_unknown_field', value: { from: 3, to: 7, param: 'mony', detail: '' } },
  { location: 'edges/e2', message: 'edge_type_mismatch', value: { param: 'event,decision' } },
]

describe('problemOf', () => {
  it('reads a check item and a refused-save item into the same problem', () => {
    expect(CHECK.map(problemOf)).toEqual(REFUSED.map(problemOf))
    expect(problemOf(CHECK[4])).toEqual({ location: 'nodes/c1/config/expr', code: 'expr_unknown_field', from: 3, to: 7, param: 'mony' })
  })

  it('keeps the detail of expr_other and ignores fields of the wrong type', () => {
    expect(problemOf({ location: 'nodes/c1/config/expr', message: 'expr_other', value: { from: 0, to: 2, detail: 'cannot fetch ad from <nil>' } })).toEqual({
      location: 'nodes/c1/config/expr',
      code: 'expr_other',
      from: 0,
      to: 2,
      detail: 'cannot fetch ad from <nil>',
    })
    expect(problemOf({ location: 'nodes/c1', message: 'x', value: { from: '1', param: 3 } })).toEqual({ location: 'nodes/c1', code: 'x' })
    expect(problemOf({ location: 'nodes/c1', message: 'x' })).toEqual({ location: 'nodes/c1', code: 'x' })
  })
})

describe('locate', () => {
  const issues = locate(CHECK)

  it('puts each problem where its location points', () => {
    expect(issues.graph).toEqual([{ path: 'graph', code: 'too_many_nodes' }])
    expect(issues.nodes.get('k1')).toEqual([{ path: '', code: 'unreachable' }])
    expect(issues.nodes.get('c1')!.map((i) => i.path)).toEqual(['ports/d1', 'ref', 'config/expr'])
    expect(issues.edges.get('e2')).toEqual([{ path: '', code: 'edge_type_mismatch', param: 'event,decision' }])
    expect(locate(REFUSED)).toEqual(issues)
  })

  it('counts every problem, with each node problem adding to that node', () => {
    expect(countIssues(issues)).toBe(6)
    expect(issues.nodes.get('c1')).toHaveLength(3)
    expect(countIssues(locate(null))).toBe(0)
  })

  it('keeps warnings on edges as well as on nodes', () => {
    const w = locate([
      { location: 'edges/e5', code: 'maybe_nil' },
      { location: 'nodes/c1/config/expr', code: 'expr_out_of_range', from: 14, to: 16 },
      { location: 'nodes/k1', code: 'no_key' },
    ])
    expect(w.edges.get('e5')).toEqual([{ path: '', code: 'maybe_nil' }])
    expect(w.nodes.get('c1')).toEqual([{ path: 'config/expr', code: 'expr_out_of_range', from: 14, to: 16 }])
    expect(w.nodes.get('k1')).toEqual([{ path: '', code: 'no_key' }])
  })

  it('finds the problems of a port, a field and a section', () => {
    const c1 = issues.nodes.get('c1')
    expect(portIssues(c1, 'd1').map((i) => i.code)).toEqual(['input_unconnected'])
    expect(portIssues(c1, 'in')).toEqual([])
    expect(fieldIssues(c1, 'config/expr')[0]).toMatchObject({ from: 3, to: 7, param: 'mony' })
    expect(issuesUnder(c1, 'config').map((i) => i.code)).toEqual(['expr_unknown_field'])
    expect(fieldIssues(c1, 'ref').map((i) => i.code)).toEqual(['ref_reserved'])
  })
})
