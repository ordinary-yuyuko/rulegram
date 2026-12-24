import { afterEach, describe, expect, it, vi } from 'vitest'
import { copyText } from './copyText'

function stubExec(result: boolean | Error) {
  const seen: string[] = []
  const exec = vi.fn((cmd: string) => {
    seen.push((document.activeElement as HTMLTextAreaElement | null)?.value ?? '')
    if (result instanceof Error) throw result
    return cmd === 'copy' && result
  })
  Object.defineProperty(document, 'execCommand', { value: exec, configurable: true })
  return { exec, seen }
}

describe('copyText', () => {
  afterEach(() => {
    vi.unstubAllGlobals()
    Reflect.deleteProperty(document, 'execCommand')
  })

  it('uses the clipboard API when it works', async () => {
    const writeText = vi.fn(async () => {})
    vi.stubGlobal('navigator', { clipboard: { writeText } })
    const { exec } = stubExec(true)
    await expect(copyText('abc')).resolves.toBe(true)
    expect(writeText).toHaveBeenCalledWith('abc')
    expect(exec).not.toHaveBeenCalled()
  })

  it('falls back to a temporary textarea when the clipboard API throws', async () => {
    vi.stubGlobal('navigator', { clipboard: { writeText: vi.fn(async () => Promise.reject(new Error('denied'))) } })
    const { exec, seen } = stubExec(true)
    await expect(copyText('abc')).resolves.toBe(true)
    expect(exec).toHaveBeenCalledWith('copy')
    expect(seen).toEqual(['abc'])
    expect(document.querySelector('textarea')).toBeNull()
  })

  it('falls back when there is no clipboard API', async () => {
    vi.stubGlobal('navigator', {})
    stubExec(true)
    await expect(copyText('abc')).resolves.toBe(true)
  })

  it('returns false instead of throwing when both ways fail', async () => {
    vi.stubGlobal('navigator', {})
    stubExec(new Error('nope'))
    await expect(copyText('abc')).resolves.toBe(false)
    stubExec(false)
    await expect(copyText('abc')).resolves.toBe(false)
    expect(document.querySelector('textarea')).toBeNull()
  })
})
