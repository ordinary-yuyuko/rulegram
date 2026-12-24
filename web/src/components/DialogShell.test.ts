import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { enableAutoUnmount, flushPromises, mount } from '@vue/test-utils'
import { defineComponent, h, nextTick, reactive, ref } from 'vue'
import { NModal } from 'naive-ui'
import { i18n } from '../i18n'
import DialogShell from './DialogShell.vue'

const opened = vi.hoisted(() => [] as Record<string, () => unknown>[])
vi.mock('naive-ui', async (orig) => ({
  ...(await orig<typeof import('naive-ui')>()),
  useDialog: () => {
    const open = (o: object) => {
      const d = reactive({ ...o }) as Record<string, () => unknown>
      opened.push(d)
      return d
    }
    return { warning: open, error: open }
  },
}))

enableAutoUnmount(afterEach)

const show = ref(false)
const busy = ref(false)
const dirty = ref(false)
const withAutofocus = ref(false)

function setup() {
  const opener = document.createElement('button')
  document.body.appendChild(opener)
  opener.focus()
  const wrapper = mount(
    defineComponent({
      setup: () => () =>
        h(
          DialogShell,
          {
            show: show.value,
            'onUpdate:show': (v: boolean) => (show.value = v),
            title: 'New key',
            busy: busy.value,
            dirty: dirty.value,
            testid: 'kv-new',
          },
          {
            desc: () => 'One line',
            default: () => [h('input', { class: 'first' }), withAutofocus.value ? h('input', { class: 'auto', 'data-autofocus': '' }) : null],
            footer: () => h('button', { class: 'save' }, 'Save'),
          },
        ),
    }),
    // A stubbed <transition> is not a DIV, so Naive's focus trap would see the dialog as outside itself and steal focus.
    { attachTo: document.body, global: { plugins: [i18n], stubs: { transition: false } } },
  )
  const modal = () => wrapper.findComponent(NModal)
  const box = () => document.querySelector<HTMLElement>('[data-testid="kv-new"]')
  const close = () => box()!.querySelector<HTMLButtonElement>('.rg-dialog-close')!
  return { wrapper, opener, modal, box, close }
}

async function open() {
  show.value = true
  await flushPromises()
  await nextTick()
}

describe('DialogShell', () => {
  beforeEach(() => {
    i18n.global.locale.value = 'en'
    opened.length = 0
    show.value = false
    busy.value = false
    dirty.value = false
    withAutofocus.value = false
    document.body.innerHTML = ''
  })

  it('renders title, description, body and footer, and names the close button', async () => {
    const { box, close } = setup()
    await open()
    const el = box()!
    expect(el.getAttribute('role')).toBe('dialog')
    expect(el.getAttribute('aria-modal')).toBe('true')
    const title = el.querySelector('h2')!
    expect(title.textContent).toBe('New key')
    expect(el.getAttribute('aria-labelledby')).toBe(title.id)
    expect(el.querySelector('.rg-dialog-desc')?.textContent).toBe('One line')
    expect(el.querySelector('.rg-dialog-body .first')).not.toBeNull()
    expect(el.querySelector('.rg-dialog-foot .save')).not.toBeNull()
    expect(close().getAttribute('aria-label')).toBe('Close')
  })

  it('hands the title id to a custom head and puts closeTestid on ×', async () => {
    const w = mount(DialogShell, {
      props: { show: true, testid: 'custom', closeTestid: 'custom-close' },
      slots: { head: `<template #head="{ titleId }"><h2 :id="titleId" class="mine">Key</h2></template>` },
      attachTo: document.body,
      global: { plugins: [i18n], stubs: { transition: false } },
    })
    await flushPromises()
    const el = document.querySelector<HTMLElement>('[data-testid="custom"]')!
    const id = el.getAttribute('aria-labelledby')!
    expect(document.getElementById(id)?.textContent).toBe('Key')
    expect(el.querySelector('[data-testid="custom-close"]')?.classList.contains('rg-dialog-close')).toBe(true)
    w.unmount()
  })

  it('closes from ×, the mask and Esc', async () => {
    const { modal, close } = setup()
    await open()
    close().click()
    expect(show.value).toBe(false)
    await open()
    modal().props('onMaskClick')!(new MouseEvent('click'))
    expect(show.value).toBe(false)
    await open()
    modal().props('onEsc')!()
    expect(show.value).toBe(false)
    expect(modal().props('maskClosable')).toBe(false)
    expect(modal().props('closeOnEsc')).toBe(false)
  })

  it('cannot be closed while busy', async () => {
    busy.value = true
    const { modal, close } = setup()
    await open()
    close().click()
    modal().props('onMaskClick')!(new MouseEvent('click'))
    modal().props('onEsc')!()
    expect(show.value).toBe(true)
    expect(opened).toHaveLength(0)
  })

  it('asks once before discarding changes', async () => {
    dirty.value = true
    const { close } = setup()
    await open()
    close().click()
    expect(show.value).toBe(true)
    expect(opened).toHaveLength(1)
    expect(opened[0].negativeText).toBe('Keep editing')
    await opened[0].onPositiveClick()
    expect(show.value).toBe(false)
  })

  it('keeps the dialog when the user keeps editing', async () => {
    dirty.value = true
    const { modal } = setup()
    await open()
    modal().props('onEsc')!()
    opened[0].onNegativeClick()
    await flushPromises()
    expect(show.value).toBe(true)
  })

  it('focuses the title, or the [data-autofocus] element, and gives focus back on close', async () => {
    const { box, opener, modal } = setup()
    await open()
    modal().props('onAfterEnter')!()
    expect(document.activeElement).toBe(box()!.querySelector('h2'))
    expect(box()!.querySelector('h2')!.getAttribute('tabindex')).toBe('-1')
    show.value = false
    await flushPromises()
    modal().props('onAfterLeave')!()
    expect(document.activeElement).toBe(opener)
    withAutofocus.value = true
    await open()
    modal().props('onAfterEnter')!()
    expect(document.activeElement).toBe(box()!.querySelector('.auto'))
  })
})
