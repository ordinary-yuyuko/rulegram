import { afterEach, beforeEach, describe, expect, it } from 'vitest'
import { enableAutoUnmount, flushPromises, mount, type VueWrapper } from '@vue/test-utils'
import { i18n } from '../../i18n'
import type { AddLabelsConfig } from '../config'
import type { Issue } from '../issues'
import AddLabelsInspector from './AddLabelsInspector.vue'

function mountInspector(labels: string[], extra: { issues?: Issue[]; warnings?: Issue[]; readonly?: boolean } = {}) {
  const wrapper: VueWrapper = mount(AddLabelsInspector, {
    props: { config: { labels }, maxLabels: 10, maxLength: 32, ...extra, onUpdate: (c: AddLabelsConfig) => void wrapper.setProps({ config: c }) },
    global: { plugins: [i18n] },
  })
  return wrapper
}

async function type(wrapper: VueWrapper, text: string) {
  if (!wrapper.find('[data-testid="add-labels-input"]').exists()) {
    await wrapper.get('[data-testid="add-labels-add"]').trigger('click')
    await flushPromises()
  }
  const input = wrapper.get('[data-testid="add-labels-input"]')
  await input.setValue(text)
  await input.trigger('keydown', { key: 'Enter' })
  await flushPromises()
}

function shown(wrapper: VueWrapper) {
  return wrapper.findAll('[data-testid^="add-labels-tag-"]').map((t) => t.text())
}

function emitted(wrapper: VueWrapper) {
  return (wrapper.emitted('update') ?? []).map((e) => (e[0] as AddLabelsConfig).labels)
}

enableAutoUnmount(afterEach)

describe('AddLabelsInspector', () => {
  beforeEach(() => {
    i18n.global.locale.value = 'en'
  })

  it('adds labels in the order typed, keeping case apart', async () => {
    const w = mountInspector(['广告'])
    await type(w, 'Ab')
    await type(w, 'ab')
    expect(emitted(w).at(-1)).toEqual(['广告', 'Ab', 'ab'])
    expect(shown(w)).toEqual(['广告', 'Ab', 'ab'])
  })

  it('stops a duplicate while typing', async () => {
    const w = mountInspector(['广告'])
    await type(w, '广告')
    expect(w.emitted('update')).toBeUndefined()
    expect(w.get('[data-testid="add-labels-problem"]').text()).toBe('“广告” is already there')
    expect(w.get('[data-testid="add-labels-input"]').attributes('aria-invalid')).toBe('true')
  })

  it('stops a label longer than 32 characters, counting characters not bytes', async () => {
    const w = mountInspector([])
    await type(w, '字'.repeat(33))
    expect(w.emitted('update')).toBeUndefined()
    expect(w.get('[data-testid="add-labels-problem"]').text()).toBe('Longer than 32 characters')
    await type(w, '字'.repeat(32))
    expect(emitted(w).at(-1)).toEqual(['字'.repeat(32)])
  })

  it('stops spaces at either end and control characters', async () => {
    const w = mountInspector([])
    await type(w, ' 广告')
    expect(w.get('[data-testid="add-labels-problem"]').text()).toBe('Cannot start or end with a space')
    await type(w, 'a\u0007b')
    expect(w.get('[data-testid="add-labels-problem"]').text()).toBe('Cannot contain control characters')
    expect(w.emitted('update')).toBeUndefined()
  })

  it('takes no more than 10', async () => {
    const nine = Array.from({ length: 9 }, (_, i) => `l${i}`)
    const w = mountInspector(nine)
    await type(w, 'l9')
    expect(emitted(w).at(-1)).toHaveLength(10)
    const add = w.get('[data-testid="add-labels-add"]')
    expect(add.attributes('disabled')).toBeDefined()
    expect(add.text()).toContain('Full')
    expect(w.find('[data-testid="add-labels-input"]').exists()).toBe(false)
  })

  it('removes a label', async () => {
    const w = mountInspector(['a', 'b', 'c'])
    await w.get('[data-testid="add-labels-remove-1"]').trigger('click')
    expect(emitted(w).at(-1)).toEqual(['a', 'c'])
  })

  it('shows errors from the check on the label they belong to', () => {
    const w = mountInspector(['a', 'a'], { issues: [{ code: 'duplicate', path: 'config/labels/1' }] })
    expect(w.get('[data-testid="add-labels-issue-1"]').text()).toContain('a')
    expect(w.get('[data-testid="add-labels-issue-1"]').text()).toContain('Duplicate')
  })

  it('shows required on an empty list', () => {
    const w = mountInspector([], { issues: [{ code: 'required', path: 'config/labels' }] })
    expect(w.get('[data-testid="add-labels-issues"]').text()).toBe('Required')
  })

  it('says the labels will not be kept when there is no record node', () => {
    const w = mountInspector(['a'], { warnings: [{ code: 'labels_not_kept', path: '' }] })
    expect(w.get('[data-testid="labels-not-kept"]').text()).toBe('There is no record node in this graph, so the labels will not be kept')
    expect(mountInspector(['a']).find('[data-testid="labels-not-kept"]').exists()).toBe(false)
  })

  it('cannot be changed when read-only', () => {
    const w = mountInspector(['a'], { readonly: true })
    expect(shown(w)).toEqual(['a'])
    expect(w.find('[data-testid="add-labels-add"]').exists()).toBe(false)
    expect(w.find('[data-testid="add-labels-remove-0"]').exists()).toBe(false)
  })
})
