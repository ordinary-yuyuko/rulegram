import { afterEach, describe, expect, it } from 'vitest'
import { enableAutoUnmount, mount } from '@vue/test-utils'
import { defineComponent, h, ref } from 'vue'
import SegControl from './SegControl.vue'

enableAutoUnmount(afterEach)

const OPTIONS = [
  { value: 'a', label: 'A', testid: 'seg-a' },
  { value: 'b', label: 'B', disabled: true },
  { value: 'c', label: 'C' },
]

function setup(start = 'a', extra: Record<string, unknown> = {}) {
  const value = ref(start)
  const wrapper = mount(
    defineComponent({
      setup: () => () =>
        h(SegControl, {
          modelValue: value.value,
          'onUpdate:modelValue': (v: string | number) => (value.value = v as string),
          options: OPTIONS,
          ariaLabel: 'Pick',
          ...extra,
        }),
    }),
    { attachTo: document.body },
  )
  return { wrapper, value, radios: () => wrapper.findAll('button') }
}

describe('SegControl', () => {
  it('renders a radiogroup with one checked radio and a roving tabindex', () => {
    const { wrapper, radios } = setup('c')
    const group = wrapper.get('.rg-seg')
    expect(group.attributes('role')).toBe('radiogroup')
    expect(group.attributes('aria-label')).toBe('Pick')
    expect(radios().map((b) => b.attributes('role'))).toEqual(['radio', 'radio', 'radio'])
    expect(radios().map((b) => b.attributes('aria-checked'))).toEqual(['false', 'false', 'true'])
    expect(radios().map((b) => b.attributes('tabindex'))).toEqual(['-1', '-1', '0'])
    expect(radios()[1].attributes('disabled')).toBeDefined()
    expect(radios()[0].attributes('data-testid')).toBe('seg-a')
  })

  it('renders an optional note after the label', () => {
    const wrapper = mount(SegControl, {
      props: { modelValue: 'a', options: [{ value: 'a', label: 'Follow', note: '(default)' }, { value: 'b', label: 'On' }] },
    })
    const [first, second] = wrapper.findAll('button')
    expect(first.get('small.rg-seg-note').text()).toBe('(default)')
    expect(first.text()).toBe('Follow (default)')
    expect(second.find('.rg-seg-note').exists()).toBe(false)
  })

  it('can be labelled by another element instead', () => {
    const wrapper = mount(SegControl, { props: { modelValue: 'a', options: OPTIONS, ariaLabelledby: 'lbl' } })
    const group = wrapper.get('.rg-seg')
    expect(group.attributes('aria-labelledby')).toBe('lbl')
    expect(group.attributes('aria-label')).toBeUndefined()
  })

  it('can point to a hint or an error that describes it', () => {
    const wrapper = mount(SegControl, { props: { modelValue: 'a', options: OPTIONS, ariaLabel: 'Pick', ariaDescribedby: 'hint err' } })
    expect(wrapper.get('.rg-seg').attributes('aria-describedby')).toBe('hint err')
    expect(mount(SegControl, { props: { modelValue: 'a', options: OPTIONS } }).get('.rg-seg').attributes('aria-describedby')).toBeUndefined()
  })

  it('lets the parent draw the inside of an option', () => {
    const wrapper = mount(SegControl, { props: { modelValue: 'a', options: OPTIONS }, slots: { option: '<template #option="{ option }"><b class="x">{{ option.label }}!</b></template>' } })
    expect(wrapper.findAll('b.x').map((b) => b.text())[0]).toMatch(/!$/)
  })

  it('selects on click', async () => {
    const { value, radios } = setup()
    await radios()[2].trigger('click')
    expect(value.value).toBe('c')
  })

  it('moves with the arrow keys over enabled options, wrapping around, and moves focus', async () => {
    const { value, radios } = setup()
    await radios()[0].trigger('keydown', { key: 'ArrowRight' })
    expect(value.value).toBe('c')
    expect(document.activeElement).toBe(radios()[2].element)
    await radios()[2].trigger('keydown', { key: 'ArrowDown' })
    expect(value.value).toBe('a')
    await radios()[0].trigger('keydown', { key: 'ArrowLeft' })
    expect(value.value).toBe('c')
    await radios()[2].trigger('keydown', { key: 'ArrowUp' })
    expect(value.value).toBe('a')
    expect(document.activeElement).toBe(radios()[0].element)
  })

  it('jumps with Home and End', async () => {
    const { value, radios } = setup()
    await radios()[0].trigger('keydown', { key: 'End' })
    expect(value.value).toBe('c')
    await radios()[2].trigger('keydown', { key: 'Home' })
    expect(value.value).toBe('a')
  })

  it('does nothing when the whole control is disabled', async () => {
    const { value, radios } = setup('a', { disabled: true })
    expect(radios().every((b) => b.attributes('disabled') !== undefined)).toBe(true)
    await radios()[0].trigger('keydown', { key: 'ArrowRight' })
    await radios()[2].trigger('click')
    expect(value.value).toBe('a')
  })

  it('keeps one option tabbable when the value matches none', () => {
    const { radios } = setup('zzz')
    expect(radios().map((b) => b.attributes('tabindex'))).toEqual(['0', '-1', '-1'])
  })
})
