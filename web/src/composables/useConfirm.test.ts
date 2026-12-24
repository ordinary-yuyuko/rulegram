import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { enableAutoUnmount, flushPromises, mount } from '@vue/test-utils'
import { defineComponent, h, reactive } from 'vue'
import { i18n } from '../i18n'
import { useConfirm, type ConfirmOptions } from './useConfirm'

type Opened = Record<string, unknown> & {
  onPositiveClick: () => unknown
  onNegativeClick: () => unknown
  onClose: () => unknown
  onMaskClick: () => unknown
  onEsc: () => unknown
  onAfterLeave: () => unknown
}

const opened = vi.hoisted(() => ({ error: [] as unknown[], warning: [] as unknown[] }))
vi.mock('naive-ui', async (orig) => ({
  ...(await orig<typeof import('naive-ui')>()),
  useDialog: () => ({
    error: (o: object) => {
      const d = reactive({ ...o })
      opened.error.push(d)
      return d
    },
    warning: (o: object) => {
      const d = reactive({ ...o })
      opened.warning.push(d)
      return d
    },
  }),
}))

enableAutoUnmount(afterEach)

function setup() {
  let confirm!: ReturnType<typeof useConfirm>['confirm']
  mount(
    defineComponent({
      setup() {
        ;({ confirm } = useConfirm())
        return () => h('div')
      },
    }),
    { global: { plugins: [i18n] } },
  )
  return confirm
}

function deferred() {
  let resolve!: () => void
  let reject!: (e: unknown) => void
  const promise = new Promise<void>((a, b) => {
    resolve = a
    reject = b
  })
  return { promise, resolve, reject }
}

const base = (action: ConfirmOptions['action']): ConfirmOptions => ({ tone: 'danger', title: 'Delete key', content: 'Gone for good', positiveText: 'Delete', action })

describe('useConfirm', () => {
  beforeEach(() => {
    opened.error.length = 0
    opened.warning.length = 0
    i18n.global.locale.value = 'en'
  })

  it('opens dialog.error for danger and dialog.warning for warning, with cancel by default', () => {
    const confirm = setup()
    void confirm(base(async () => {}))
    void confirm({ ...base(async () => {}), tone: 'warning', negativeText: 'Keep' })
    const danger = opened.error[0] as Opened
    expect(danger.title).toBe('Delete key')
    expect(danger.positiveText).toBe('Delete')
    expect(danger.negativeText).toBe('Cancel')
    expect(danger.autoFocus).not.toBe(false)
    expect(danger.closeFocusable).not.toBe(true)
    expect((opened.warning[0] as Opened).negativeText).toBe('Keep')
  })

  it('locks the dialog while the action runs and resolves true once it is done', async () => {
    const confirm = setup()
    const job = deferred()
    const action = vi.fn(() => job.promise)
    const result = confirm(base(action))
    const d = opened.error[0] as Opened
    const closing = d.onPositiveClick() as Promise<unknown>
    expect(await d.onPositiveClick()).toBe(false)
    expect(action).toHaveBeenCalledTimes(1)
    expect(d.loading).toBe(true)
    expect(d.negativeButtonProps).toEqual({ disabled: true })
    expect(d.closable).toBe(false)
    expect(d.maskClosable).toBe(false)
    expect(d.closeOnEsc).toBe(false)
    expect(d.onNegativeClick()).toBe(false)
    expect(d.onClose()).toBe(false)
    d.onMaskClick()
    d.onEsc()
    job.resolve()
    expect(await closing).not.toBe(false)
    d.onAfterLeave()
    await expect(result).resolves.toBe(true)
  })

  it('closes and rejects with the error when the action fails', async () => {
    const confirm = setup()
    const boom = new Error('boom')
    const result = confirm(base(() => Promise.reject(boom)))
    const d = opened.error[0] as Opened
    expect(await d.onPositiveClick()).not.toBe(false)
    d.onAfterLeave()
    await expect(result).rejects.toBe(boom)
  })

  it('resolves false without running the action when the user cancels or closes', async () => {
    const confirm = setup()
    const action = vi.fn(async () => {})
    const cancelled = confirm(base(action))
    ;(opened.error[0] as Opened).onNegativeClick()
    const escaped = confirm(base(action))
    ;(opened.error[1] as Opened).onEsc()
    const left = confirm(base(action))
    ;(opened.error[2] as Opened).onAfterLeave()
    await flushPromises()
    await expect(cancelled).resolves.toBe(false)
    await expect(escaped).resolves.toBe(false)
    await expect(left).resolves.toBe(false)
    expect(action).not.toHaveBeenCalled()
  })
})
