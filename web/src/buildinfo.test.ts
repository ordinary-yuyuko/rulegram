import { afterEach, describe, expect, it, vi } from 'vitest'
import { buildLabel, frontendOutdated } from './buildinfo'

const hash = '9e72890426b3dae8017d20e0b1123c50785d54c2'

describe('buildLabel', () => {
  it('shows the tag and the short commit when there is a tag', () => {
    expect(buildLabel({ tag: 'v0.1.0', commit: hash, commitTime: '', dirty: false })).toBe('v0.1.0 9e72890426b3')
  })
  it('shows only the short commit without a tag', () => {
    expect(buildLabel({ tag: '', commit: hash, commitTime: '', dirty: true })).toBe('9e72890426b3')
  })
  it('shows dev without build info', () => {
    expect(buildLabel({ tag: '', commit: '', commitTime: '', dirty: false })).toBe('dev')
  })
})

describe('frontendOutdated', () => {
  const page = (src: string) => `<!doctype html><html><head><script type="module" crossorigin src="${src}"></script></head><body></body></html>`
  const serve = (html: string, status = 200) => vi.fn(() => Promise.resolve(new Response(html, { status }))) as unknown as typeof fetch

  afterEach(() => {
    document.head.innerHTML = ''
  })

  function mount(src: string) {
    const s = document.createElement('script')
    s.type = 'module'
    s.setAttribute('src', src)
    document.head.append(s)
  }

  it('is false while the served index loads the same entry script', async () => {
    mount('/assets/index-aaa.js')
    expect(await frontendOutdated(serve(page('/assets/index-aaa.js')))).toBe(false)
  })
  it('is true once the served index loads another entry script', async () => {
    mount('/assets/index-aaa.js')
    expect(await frontendOutdated(serve(page('/assets/index-bbb.js')))).toBe(true)
  })
  it('is false when the index cannot be fetched or has no entry script', async () => {
    mount('/assets/index-aaa.js')
    expect(await frontendOutdated(serve('', 503))).toBe(false)
    expect(await frontendOutdated(serve('{"status":"ok"}'))).toBe(false)
  })
})
