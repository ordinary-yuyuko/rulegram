import { afterEach, describe, expect, it, vi } from 'vitest'
import { fileName, fileText, saveJson } from './download'

describe('fileName', () => {
  it('ends with .madoumaki.json', () => {
    expect(fileName('ad-check')).toBe('ad-check.madoumaki.json')
    expect(fileName('Anti-Spam 套装')).toBe('Anti-Spam 套装.madoumaki.json')
  })

  it('replaces the characters file systems refuse with _', () => {
    expect(fileName('a/b\\c:d*e?f"g<h>i|j')).toBe('a_b_c_d_e_f_g_h_i_j.madoumaki.json')
    expect(fileName('//')).toBe('__.madoumaki.json')
  })
})

describe('fileText', () => {
  it('is the object as JSON indented by two spaces', () => {
    const data = { format: 'madoumaki.blueprints', version: 1, blueprints: [{ name: 'x' }] }
    expect(fileText(data)).toBe(JSON.stringify(data, null, 2))
    expect(fileText({ a: { b: 1 } })).toBe('{\n  "a": {\n    "b": 1\n  }\n}')
  })
})

describe('saveJson', () => {
  afterEach(() => {
    vi.useRealTimers()
    vi.restoreAllMocks()
  })

  it('saves the text under the file name through a temporary link', async () => {
    const blobs: Blob[] = []
    const create = vi.fn((b: Blob) => {
      blobs.push(b)
      return 'blob:x'
    })
    const revoke = vi.fn()
    Object.assign(URL, { createObjectURL: create, revokeObjectURL: revoke })
    const clicks: { download: string; href: string; attached: boolean }[] = []
    vi.spyOn(HTMLAnchorElement.prototype, 'click').mockImplementation(function (this: HTMLAnchorElement) {
      clicks.push({ download: this.download, href: this.href, attached: this.isConnected })
    })
    vi.useFakeTimers()
    saveJson('a/b', { a: 1 })
    expect(clicks).toEqual([{ download: 'a_b.madoumaki.json', href: 'blob:x', attached: true }])
    expect(document.querySelector('a[download]')).toBeNull()
    expect(blobs[0].type).toBe('application/json')
    expect(await blobs[0].text()).toBe('{\n  "a": 1\n}')
    expect(revoke).not.toHaveBeenCalled()
    vi.runAllTimers()
    expect(revoke).toHaveBeenCalledWith('blob:x')
  })
})
