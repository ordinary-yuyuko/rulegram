import { afterEach, describe, expect, it } from 'vitest'
import { enableAutoUnmount, mount } from '@vue/test-utils'
import { i18n } from '../i18n'
import LoadingLine from './LoadingLine.vue'

enableAutoUnmount(afterEach)

describe('LoadingLine', () => {
  it('shows a spinner and the loading text as a status', () => {
    i18n.global.locale.value = 'en'
    const w = mount(LoadingLine, { global: { plugins: [i18n] } })
    expect(w.classes()).toContain('rg-more')
    expect(w.attributes('role')).toBe('status')
    expect(w.find('.n-spin-body, .n-spin').exists()).toBe(true)
    expect(w.text()).toBe('Loading…')
  })

  it('takes a custom label', () => {
    const w = mount(LoadingLine, { props: { label: 'Counting' }, global: { plugins: [i18n] } })
    expect(w.text()).toBe('Counting')
  })
})
