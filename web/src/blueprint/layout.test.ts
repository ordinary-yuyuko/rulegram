import { describe, expect, it } from 'vitest'
import type { BlueprintFolder, BlueprintItem } from '../api/gen/types.gen'
import { moveBlueprint, moveFolder, sameLayout, toLayoutInput } from './layout'

const bp = (id: number) => ({ id }) as BlueprintItem
const folders = (): BlueprintFolder[] => [
  { id: 1, name: 'a', enabled: true, is_default: true, blueprints: [bp(10), bp(11), bp(12)] },
  { id: 2, name: 'b', enabled: true, is_default: false, blueprints: [] },
  { id: 3, name: 'c', enabled: false, is_default: false, blueprints: [bp(30)] },
]
const ids = (f: BlueprintFolder[]) => toLayoutInput(f).map((x) => [x.id, x.blueprint_ids])

describe('layout moves', () => {
  it('moves a blueprint inside its folder by the position seen before the move', () => {
    expect(ids(moveBlueprint(folders(), 10, 1, 3))[0]).toEqual([1, [11, 12, 10]])
    expect(ids(moveBlueprint(folders(), 10, 1, 2))[0]).toEqual([1, [11, 10, 12]])
    expect(ids(moveBlueprint(folders(), 12, 1, 0))[0]).toEqual([1, [12, 10, 11]])
    expect(ids(moveBlueprint(folders(), 11, 1, 1))[0]).toEqual([1, [10, 11, 12]])
  })

  it('moves a blueprint into another folder, including an empty one', () => {
    expect(ids(moveBlueprint(folders(), 11, 2, 0))).toEqual([
      [1, [10, 12]],
      [2, [11]],
      [3, [30]],
    ])
    expect(ids(moveBlueprint(folders(), 11, 3, 0))[2]).toEqual([3, [11, 30]])
    expect(ids(moveBlueprint(folders(), 11, 3, 99))[2]).toEqual([3, [30, 11]])
  })

  it('reorders folders', () => {
    expect(ids(moveFolder(folders(), 1, 3)).map((x) => x[0])).toEqual([2, 3, 1])
    expect(ids(moveFolder(folders(), 3, 0)).map((x) => x[0])).toEqual([3, 1, 2])
    expect(ids(moveFolder(folders(), 2, 2)).map((x) => x[0])).toEqual([1, 2, 3])
  })

  it('does not touch the input and ignores unknown ids', () => {
    const f = folders()
    moveBlueprint(f, 10, 2, 0)
    moveFolder(f, 1, 3)
    expect(ids(f)[0]).toEqual([1, [10, 11, 12]])
    expect(moveBlueprint(f, 99, 2, 0)).toBe(f)
    expect(moveFolder(f, 99, 0)).toBe(f)
    expect(sameLayout(f, moveBlueprint(f, 11, 1, 1))).toBe(true)
  })
})
