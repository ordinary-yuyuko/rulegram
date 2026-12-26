import { afterEach, describe, expect, it, vi } from 'vitest'
import { enableAutoUnmount, flushPromises, mount } from '@vue/test-utils'
import { i18n } from '../i18n'
import BuildStamp from './BuildStamp.vue'

enableAutoUnmount(afterEach)

afterEach(() => vi.unstubAllGlobals())

async function copyWith(writeText: () => Promise<void>) {
  i18n.global.locale.value = 'en'
  Object.defineProperty(navigator, 'clipboard', { value: { writeText }, configurable: true })
  // eslint-disable-next-line @typescript-eslint/no-deprecated -- stubs the execCommand clipboard fallback that copyText uses
  document.execCommand = vi.fn().mockReturnValue(false)
  const wrapper = mount(BuildStamp, { global: { plugins: [i18n] }, attachTo: document.body })
  await wrapper.get('[data-testid="build-label"]').trigger('click')
  await flushPromises()
  const button = document.querySelector<HTMLButtonElement>('[data-testid="build-copy"]')!
  button.click()
  await flushPromises()
  return button
}

describe('BuildStamp', () => {
  it('says when copying worked', async () => {
    const button = await copyWith(() => Promise.resolve())
    expect(button.textContent).toContain('Copied')
  })

  it('says when copying failed instead of staying silent', async () => {
    const button = await copyWith(() => Promise.reject(new Error('denied')))
    expect(button.textContent).toContain('Copy failed')
  })
})
