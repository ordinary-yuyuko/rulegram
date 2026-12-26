import { describe, expect, it, vi } from 'vitest'
import { applySwitch } from './switchRevert'

function click(checked: boolean) {
  const input = document.createElement('input')
  input.type = 'checkbox'
  input.checked = checked
  return { input, e: { target: input } as unknown as Event }
}

describe('applySwitch', () => {
  it('passes the new value to run and shows the saved value afterwards', async () => {
    let saved = false
    const { input, e } = click(true)
    const run = vi.fn((next: boolean) => {
      saved = next
      return Promise.resolve()
    })
    await applySwitch(e, () => saved, run)
    expect(run).toHaveBeenCalledWith(true)
    expect(input.checked).toBe(true)
  })

  it('puts the switch back when run fails', async () => {
    const { input, e } = click(true)
    await expect(applySwitch(e, () => false, async () => Promise.reject(new Error('boom')))).rejects.toThrow('boom')
    expect(input.checked).toBe(false)
  })

  it('puts the switch back when run resolves without saving', async () => {
    const { input, e } = click(false)
    await applySwitch(e, () => true, async () => {})
    expect(input.checked).toBe(true)
  })
})
