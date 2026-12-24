import { afterEach, describe, expect, it } from 'vitest'
import { enableAutoUnmount, flushPromises, mount } from '@vue/test-utils'
import { i18n } from '../i18n'
import ExprInput from './ExprInput.vue'

enableAutoUnmount(afterEach)

function mountInput(props: { modelValue: string } & Record<string, unknown>) {
  return mount(ExprInput, { props, global: { plugins: [i18n] }, attachTo: document.body })
}

describe('ExprInput', () => {
  it('mounts an editable editor with the expression, labelled and highlighted', async () => {
    const wrapper = mountInput({
      modelValue: 'd1.money.prob >= 0.5 and src.reply_sender != nil',
      labelledby: 'lbl',
      describedby: 'hint',
      invalid: true,
      scope: { d1: { kind: 'struct', fields: {} } },
      errors: [{ path: 'config/expr', code: 'expr_unknown_field', from: 3, to: 8, param: 'money' }],
      warnings: [{ path: 'config/expr', code: 'expr_out_of_range', from: 17, to: 20 }],
    })
    await flushPromises()
    const content = wrapper.get('.cm-content')
    expect(content.text()).toBe('d1.money.prob >= 0.5 and src.reply_sender != nil')
    expect(content.attributes('contenteditable')).toBe('true')
    expect(content.attributes('aria-labelledby')).toBe('lbl')
    expect(content.attributes('aria-describedby')).toBe('hint')
    expect(content.attributes('aria-invalid')).toBe('true')
    expect(wrapper.find('.bp-x-ref').text()).toBe('d1')
    expect(wrapper.find('.bp-x-keyword').text()).toBe('and')
    expect(wrapper.find('.bp-x-number').text()).toBe('0.5')
    expect(wrapper.find('.cm-lintRange-error').text()).toBe('money')
    expect(wrapper.find('.cm-lintRange-warning').text()).toBe('0.5')
  })

  it('has a single-line form for short values', () => {
    expect(mountInput({ modelValue: 'k', single: true }).classes()).toContain('single')
    expect(mountInput({ modelValue: 'k' }).classes()).not.toContain('single')
  })

  it('follows a new value from outside', async () => {
    const wrapper = mountInput({ modelValue: 'd1 != nil' })
    await wrapper.setProps({ modelValue: 'jev != nil' })
    expect(wrapper.get('.cm-content').text()).toBe('jev != nil')
    expect(wrapper.emitted('update:modelValue')).toBeUndefined()
  })

  it('is highlighted but not editable and without wavy lines when read-only', async () => {
    const wrapper = mountInput({
      modelValue: 'd1.money.prob >= 50',
      readonly: true,
      errors: [{ path: 'config/expr', code: 'expr_unknown_field', from: 3, to: 8 }],
    })
    await flushPromises()
    const content = wrapper.get('.cm-content')
    expect(content.attributes('contenteditable')).toBe('false')
    expect(content.attributes('aria-readonly')).toBe('true')
    expect(wrapper.find('.bp-x-ref').exists()).toBe(true)
    expect(wrapper.find('.cm-lintRange').exists()).toBe(false)
  })

  it('highlights only inside {{ }} in template mode, across lines, with wavy lines at the given positions', async () => {
    const text = 'd1 and {{ d1.ad\n.answer }} and\n{{ "x" }}'
    const wrapper = mountInput({
      modelValue: text,
      template: true,
      errors: [{ path: 'config/text', code: 'expr_unknown_field', from: 13, to: 15, param: 'ad' }],
    })
    await flushPromises()
    expect(wrapper.classes()).toContain('template')
    expect(wrapper.findAll('.bp-x-ref').map((e) => e.text())).toEqual(['d1'])
    expect(wrapper.findAll('.bp-x-keyword').map((e) => e.text())).toEqual([])
    expect(wrapper.findAll('.bp-x-field').map((e) => e.text())).toEqual(['ad', 'answer'])
    expect(wrapper.findAll('.bp-x-punct').map((e) => e.text())).toEqual(['{{', '}}', '{{', '}}'])
    expect(wrapper.find('.bp-x-string').text()).toBe('"x"')
    expect(wrapper.find('.cm-lintRange-error').text()).toBe('ad')
  })
})
