import { afterEach, describe, expect, it } from 'vitest'
import { enableAutoUnmount, flushPromises, mount } from '@vue/test-utils'
import { h } from 'vue'
import { i18n } from '../i18n'
import LabelsInput from './LabelsInput.vue'

enableAutoUnmount(afterEach)

async function open(onParentKey?: (e: KeyboardEvent) => void) {
  i18n.global.locale.value = 'en'
  const wrapper = mount(
    { render: () => h('div', { onKeydown: onParentKey }, [h(LabelsInput, { value: ['spam'], max: 5, maxLength: 8 })]) },
    { global: { plugins: [i18n] }, attachTo: document.body },
  )
  await wrapper.get('[data-testid="labels-add"]').trigger('click')
  await flushPromises()
  return wrapper
}

describe('LabelsInput', () => {
  it('tells the parent when the draft is not acceptable and when it is fixed', async () => {
    const wrapper = await open()
    const input = wrapper.get('[data-testid="labels-input"]')
    await input.setValue('spam')
    const labels = wrapper.findComponent(LabelsInput)
    expect(typeof labels.emitted('problem')?.at(-1)?.[0]).toBe('string')
    await input.setValue('ham')
    expect(labels.emitted('problem')?.at(-1)).toEqual([null])
  })

  it('tidies the draft and checks duplicates the way the parent asks', async () => {
    i18n.global.locale.value = 'en'
    const wrapper = mount(LabelsInput, {
      props: {
        value: ['Someone'],
        max: 5,
        maxLength: 32,
        trim: true,
        normalize: (v: string) => v.replace(/^@/, ''),
        isDuplicate: (v: string, list: string[]) => list.some((x) => x.toLowerCase() === v.toLowerCase()),
      },
      global: { plugins: [i18n] },
      attachTo: document.body,
    })
    await wrapper.get('[data-testid="labels-add"]').trigger('click')
    await flushPromises()
    const input = wrapper.get('[data-testid="labels-input"]')
    await input.setValue('@someone')
    expect(wrapper.get('[data-testid="labels-problem"]').text()).toContain('someone')
    await input.setValue('@other ')
    expect(wrapper.find('[data-testid="labels-problem"]').exists()).toBe(false)
    await input.trigger('keydown', { key: 'Enter' })
    expect(wrapper.emitted('update')!.at(-1)![0]).toEqual(['Someone', 'other'])
  })

  it('keeps the strict check and the raw draft without those props', async () => {
    const wrapper = await open()
    const input = wrapper.get('[data-testid="labels-input"]')
    await input.setValue('SPAM')
    expect(wrapper.find('[data-testid="labels-problem"]').exists()).toBe(false)
    await input.setValue('@x')
    await input.trigger('keydown', { key: 'Enter' })
    expect(wrapper.findComponent(LabelsInput).emitted('update')!.at(-1)![0]).toEqual(['spam', '@x'])
  })

  it('keeps Esc inside so it does not close a surrounding dialog', async () => {
    let reached = false
    const wrapper = await open(() => (reached = true))
    await wrapper.get('[data-testid="labels-input"]').trigger('keydown', { key: 'Escape' })
    expect(reached).toBe(false)
  })
})
