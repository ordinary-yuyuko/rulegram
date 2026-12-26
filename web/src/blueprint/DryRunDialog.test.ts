import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { enableAutoUnmount, flushPromises, mount } from '@vue/test-utils'
import { defineComponent, h } from 'vue'
import { i18n } from '../i18n'
import type { BlueprintTraceSummary, ExecutionRecordItem } from '../api/gen/types.gen'
import type { FieldError } from '../api/result'
import DryRunDialog from './DryRunDialog.vue'
import type { EventKind } from './config'

const api = vi.hoisted(() => ({ listExecutionRecords: vi.fn(), listBlueprintTraces: vi.fn() }))
vi.mock('../api/gen/sdk.gen', () => api)

const Show = defineComponent({
  props: { show: Boolean },
  setup(props, { slots }) {
    return () => (props.show ? h('div', slots.default?.()) : null)
  },
})

function res(data: unknown, status = 200) {
  return { data, response: new Response(null, { status }) }
}

function record(id: number, over: Partial<ExecutionRecordItem> = {}): ExecutionRecordItem {
  return {
    id,
    bot: { id: 1000000001, username: 'madoumaki_bot', is_instance: true },
    blueprint_id: 5,
    blueprint_name: 'ad-check',
    version: 3,
    event: 'message',
    trigger: 'auto',
    edited: false,
    created_at: '2026-12-19T10:00:00Z',
    labels: ['广告'],
    summary: { subject: { kind: 'user', id: 111, name: 'Alice', username: 'alice' } as never, excerpt: '进群领福利', answers: null, link: null },
    ...over,
  }
}

function traceItem(id: string, event: BlueprintTraceSummary['event']): BlueprintTraceSummary {
  return { id, event, edited: false, failed_node: null, kept_for: 'debug', outcome: 'ended', recorded: false, started_at: '2026-12-19T10:00:00Z' }
}

function mountDialog(event: EventKind = 'message', over: { running?: boolean; error?: string | null; fieldErrors?: FieldError[] } = {}) {
  return mount(DryRunDialog, {
    props: { show: true, groupId: 12, blueprintId: 5, event, running: false, error: null, fieldErrors: [], ...over },
    global: { plugins: [i18n], stubs: { NModal: Show, Modal: Show } },
  })
}

function png(name: string, bytes: number) {
  return new File([new Uint8Array(bytes)], name, { type: 'image/png' })
}

async function choose(w: ReturnType<typeof mountDialog>, files: File[]) {
  const input = w.get('[data-testid="form-images"]')
  Object.defineProperty(input.element, 'files', { value: files, configurable: true })
  vi.useFakeTimers({ toFake: ['setTimeout'] })
  try {
    await input.trigger('change')
    for (let i = 0; i < 10; i++) {
      await vi.advanceTimersByTimeAsync(0)
      await flushPromises()
    }
  } finally {
    vi.useRealTimers()
  }
}

enableAutoUnmount(afterEach)

describe('DryRunDialog', () => {
  beforeEach(() => {
    i18n.global.locale.value = 'en'
    api.listExecutionRecords.mockReset()
    api.listBlueprintTraces.mockReset()
    api.listExecutionRecords.mockResolvedValue(res({ items: [record(77), record(78, { labels: [] })], total: 2 }))
    api.listBlueprintTraces.mockResolvedValue(res({ items: [traceItem('t-msg', 'message'), traceItem('t-join', 'member_join')], total: 2 }))
  })

  it('offers execution records, temporary traces and a form, and says what a dry run does and does not do', async () => {
    const w = mountDialog()
    await flushPromises()
    expect(w.findAll('[role="tab"]').map((b) => b.text())).toEqual(['Execution records', 'Temporary traces', 'Fill in'])
    const caveats = w.get('[data-testid="dry-run-caveats"]').text()
    expect(caveats).toContain('not carried out')
    expect(caveats).toContain('really call the LLM upstream')
    expect(caveats).toContain('rights')
  })

  it('lists the execution records of this blueprint for the event kind of the graph and runs with the one picked', async () => {
    const w = mountDialog('message')
    await flushPromises()
    expect(api.listExecutionRecords).toHaveBeenCalledWith({ path: { group_id: 12 }, query: { blueprint_id: 5, event: 'message', page: 1, limit: 20 } })
    expect(w.get('[data-testid="dry-run-record-77"]').text()).toContain('Alice')
    expect(w.get('[data-testid="dry-run-record-77"]').text()).toContain('进群领福利')
    expect(w.get('[data-testid="dry-run-record-77"]').text()).toContain('广告')
    expect(w.get('[data-testid="dry-run-submit"]').attributes('disabled')).toBeDefined()
    await w.get('[data-testid="dry-run-record-77"]').trigger('click')
    expect(w.get('[data-testid="dry-run-record-77"]').attributes('aria-checked')).toBe('true')
    await w.get('[data-testid="dry-run-submit"]').trigger('click')
    expect(w.emitted('run')).toEqual([[{ record_id: 77 }, [], undefined]])
    await w.get('[data-testid="dry-run-run-at"]').setValue('17x')
    expect(w.get('[data-testid="dry-run-submit"]').attributes('disabled')).toBeDefined()
    await w.get('[data-testid="dry-run-run-at"]').setValue(' 1700000000 ')
    await w.get('[data-testid="dry-run-submit"]').trigger('click')
    expect(w.emitted('run')![1]).toEqual([{ record_id: 77 }, [], 1700000000])
  })

  it('asks for the records again when the event kind of the graph changes', async () => {
    const w = mountDialog('message')
    await flushPromises()
    await w.setProps({ event: 'member_join' })
    await flushPromises()
    expect(api.listExecutionRecords).toHaveBeenLastCalledWith({ path: { group_id: 12 }, query: { blueprint_id: 5, event: 'member_join', page: 1, limit: 20 } })
  })

  it('asks the server for the temporary traces of the same event kind', async () => {
    api.listBlueprintTraces.mockResolvedValue(res({ items: [traceItem('t-join', 'member_join')], total: 1 }))
    const w = mountDialog('member_join')
    await flushPromises()
    expect(api.listBlueprintTraces).toHaveBeenCalledWith({ path: { group_id: 12, blueprint_id: 5 }, query: { event: 'member_join', page: 1, limit: 50 } })
    await w.get('[data-testid="dry-run-tab-traces"]').trigger('click')
    await w.get('[data-testid="dry-run-trace-t-join"]').trigger('click')
    await w.get('[data-testid="dry-run-submit"]').trigger('click')
    expect(w.emitted('run')).toEqual([[{ trace_id: 't-join' }, [], undefined]])
  })

  it('lists an expired trace with a neutral label and how long it queued, and still lets it be picked', async () => {
    api.listBlueprintTraces.mockResolvedValue(res({ items: [{ ...traceItem('t-late', 'message'), outcome: 'expired', kept_for: 'expired', queued_ms: 2500 }], total: 1 }))
    const w = mountDialog('message')
    await flushPromises()
    await w.get('[data-testid="dry-run-tab-traces"]').trigger('click')
    const row = w.get('[data-testid="dry-run-trace-t-late"]')
    const badge = row.get('[data-testid="trace-kept-expired"]')
    expect(badge.text()).toBe('Expired · queued 2.50 s')
    expect(badge.classes()).not.toContain('tone-red')
    expect(badge.classes()).not.toContain('tone-warning')
    await row.trigger('click')
    await w.get('[data-testid="dry-run-submit"]').trigger('click')
    expect(w.emitted('run')).toEqual([[{ trace_id: 't-late' }, [], undefined]])
  })

  it('says when no temporary trace matches the event kind', async () => {
    api.listBlueprintTraces.mockResolvedValue(res({ items: [], total: 0 }))
    const w = mountDialog('join_request')
    await flushPromises()
    await w.get('[data-testid="dry-run-tab-traces"]').trigger('click')
    expect(w.get('[data-testid="dry-run-traces-empty"]').text()).toContain('Join request')
  })

  it('does not carry a picked sample over to another tab', async () => {
    const w = mountDialog()
    await flushPromises()
    await w.get('[data-testid="dry-run-record-77"]').trigger('click')
    await w.get('[data-testid="dry-run-tab-traces"]').trigger('click')
    expect(w.get('[data-testid="dry-run-submit"]').attributes('disabled')).toBeDefined()
  })

  it('fills in a message with its sender, buttons and reply', async () => {
    const w = mountDialog('message')
    await flushPromises()
    await w.get('[data-testid="dry-run-tab-form"]').trigger('click')
    expect(w.find('[data-testid="form-member-name"]').exists()).toBe(false)
    expect(w.text()).toContain('may come out rotated')
    expect(w.text()).toContain('thrown away')
    await w.get('[data-testid="form-text"]').setValue('进 @somechannel 领福利')
    await w.get('[data-testid="form-add-button"]').trigger('click')
    await w.get('[data-testid="form-button-text-0"]').setValue('领取')
    await w.get('[data-testid="form-sender-name"]').setValue('张三')
    await w.get('[data-testid="form-sender-username"]').setValue('zs')
    await w.get('[data-testid="form-sender-bio"]').setValue('代发')
    await w.get('[data-testid="form-reply"]').setValue(true)
    await w.get('[data-testid="form-reply-text"]').setValue('原话')
    await w.get('[data-testid="dry-run-submit"]').trigger('click')
    expect(w.emitted('run')).toEqual([
      [
        {
          form: {
            event: 'message',
            message: { text: '进 @somechannel 领福利', buttons: [{ text: '领取' }] },
            sender: { name: '张三', username: 'zs', bio: '代发' },
            reply: { text: '原话' },
          },
        },
        [],
        undefined,
      ],
    ])
  })

  it('needs the sender name before running', async () => {
    const w = mountDialog('message')
    await flushPromises()
    await w.get('[data-testid="dry-run-tab-form"]').trigger('click')
    await w.get('[data-testid="dry-run-submit"]').trigger('click')
    expect(w.emitted('run')).toBeUndefined()
    expect(w.get('[data-testid="form-sender-name-error"]').text()).toBe('Required')
  })

  it('fills in a member join with how they joined', async () => {
    const w = mountDialog('member_join')
    await flushPromises()
    await w.get('[data-testid="dry-run-tab-form"]').trigger('click')
    expect(w.find('[data-testid="form-text"]').exists()).toBe(false)
    expect(w.find('[data-testid="form-images"]').exists()).toBe(false)
    await w.get('[data-testid="form-member-name"]').setValue('Bob')
    await w.get('[data-testid="form-member-bio"]').setValue('hi')
    expect(w.find('[data-testid="form-invite-link"]').exists()).toBe(false)
    await w.get('[data-testid="form-method-invite_link"]').trigger('click')
    await w.get('[data-testid="form-invite-link"]').setValue('ads')
    await w.get('[data-testid="dry-run-submit"]').trigger('click')
    expect(w.emitted('run')).toEqual([[{ form: { event: 'member_join', member: { name: 'Bob', bio: 'hi' }, method: 'invite_link', invite_link_name: 'ads' } }, [], undefined]])
  })

  it('fills in a join request with the bio written in it', async () => {
    i18n.global.locale.value = 'zh-CN'
    const w = mountDialog('join_request')
    await flushPromises()
    await w.get('[data-testid="dry-run-tab-form"]').trigger('click')
    expect(w.text()).toContain('申请里的简介')
    await w.get('[data-testid="form-applicant-name"]').setValue('Carol')
    await w.get('[data-testid="form-request-bio"]').setValue('想进群')
    await w.get('[data-testid="dry-run-submit"]').trigger('click')
    expect(w.emitted('run')).toEqual([[{ form: { event: 'join_request', applicant: { name: 'Carol' }, bio: '想进群' } }, [], undefined]])
  })

  it('reads chosen images as base64 and sends them with the form', async () => {
    const w = mountDialog('message')
    await flushPromises()
    await w.get('[data-testid="dry-run-tab-form"]').trigger('click')
    await choose(w, [new File([new Uint8Array([1, 2, 3])], 'a.png', { type: 'image/png' })])
    expect(w.findAll('[data-testid="form-uploads"] > li')).toHaveLength(1)
    await w.get('[data-testid="form-sender-name"]').setValue('张三')
    await w.get('[data-testid="dry-run-submit"]').trigger('click')
    expect(w.emitted('run')![0][1]).toEqual(['AQID'])
  })

  it('stops at 4 images when choosing them', async () => {
    const w = mountDialog('message')
    await flushPromises()
    await w.get('[data-testid="dry-run-tab-form"]').trigger('click')
    await choose(w, ['1', '2', '3', '4', '5'].map((n) => png(`${n}.png`, 8)))
    expect(w.findAll('[data-testid="form-uploads"] > li')).toHaveLength(4)
    expect(w.get('[data-testid="form-upload-notes"]').text()).toContain('At most 4 images')
    expect(w.get('[data-testid="form-images"]').attributes('disabled')).toBeDefined()
  })

  it('turns away an image over 4 MiB when choosing it', async () => {
    const w = mountDialog('message')
    await flushPromises()
    await w.get('[data-testid="dry-run-tab-form"]').trigger('click')
    await choose(w, [png('big.png', (4 << 20) + 1), png('ok.png', 4 << 20)])
    expect(w.findAll('[data-testid="form-uploads"] > li')).toHaveLength(1)
    expect(w.get('[data-testid="form-upload-notes"]').text()).toContain('“big.png” is over 4 MiB')
  })

  it('turns away a file that is not an image', async () => {
    const w = mountDialog('message')
    await flushPromises()
    await w.get('[data-testid="dry-run-tab-form"]').trigger('click')
    await choose(w, [new File(['x'], 'a.txt', { type: 'text/plain' })])
    expect(w.find('[data-testid="form-uploads"]').exists()).toBe(false)
    expect(w.get('[data-testid="form-upload-notes"]').text()).toContain('not an image')
  })

  it('puts what the server refused on the form fields and switches to the form', async () => {
    const w = mountDialog('message')
    await flushPromises()
    await w.setProps({
      fieldErrors: [
        { location: 'body.sample.form.sender.name', message: 'required' },
        { location: 'body.images', message: 'too_many' },
      ],
      error: 'Some fields of the sample are not valid. Fix them as shown.',
    })
    expect(w.get('[data-testid="dry-run-error"]').text()).toContain('not valid')
    expect(w.get('[data-testid="form-sender-name-error"]').text()).toBe('Required')
    expect(w.get('[data-testid="form-images-error"]').text()).toBe('Too many')
  })

  it('says it is running and can still be closed', async () => {
    const w = mountDialog('message', { running: true })
    await flushPromises()
    expect(w.get('[data-testid="dry-run-waiting"]').text()).toContain('2 minutes')
    expect(w.get('[data-testid="dry-run-submit"]').text()).toBe('Dry run in progress')
    expect(w.get('[data-testid="dry-run-submit"]').attributes('disabled')).toBeDefined()
    await w.get('[data-testid="dry-run-close"]').trigger('click')
    expect(w.emitted('update:show')).toEqual([[false]])
  })

  it('can cancel a dry run that is running', async () => {
    const w = mountDialog('message', { running: true })
    await flushPromises()
    await w.get('[data-testid="dry-run-cancel"]').trigger('click')
    expect(w.emitted('cancel')).toEqual([[]])
    const idle = mountDialog('message')
    await flushPromises()
    expect(idle.find('[data-testid="dry-run-cancel"]').exists()).toBe(false)
  })

  it('remembers the picked sample of the same blueprint when opened again', async () => {
    const w = mountDialog('message')
    await flushPromises()
    await w.get('[data-testid="dry-run-tab-traces"]').trigger('click')
    await w.get('[data-testid="dry-run-trace-t-msg"]').trigger('click')
    await w.setProps({ show: false })
    await w.setProps({ show: true })
    await flushPromises()
    expect(w.get('[data-testid="dry-run-trace-t-msg"]').attributes('aria-checked')).toBe('true')
    await w.get('[data-testid="dry-run-submit"]').trigger('click')
    expect(w.emitted('run')).toEqual([[{ trace_id: 't-msg' }, [], undefined]])
    const other = mountDialog('message')
    await other.setProps({ blueprintId: 6 })
    await flushPromises()
    expect(other.get('[data-testid="dry-run-submit"]').attributes('disabled')).toBeDefined()
  })

  it('says a double-click runs the sample right away', async () => {
    const w = mountDialog('message')
    await flushPromises()
    expect(w.get('[data-testid="dry-run-dblclick-hint"]').text()).toContain('Double-click')
  })

  it('keeps the list when loading more fails and offers a retry', async () => {
    api.listExecutionRecords.mockResolvedValueOnce(res({ items: [record(77)], total: 2 }))
    const w = mountDialog('message')
    await flushPromises()
    api.listExecutionRecords.mockRejectedValueOnce(new Error('down'))
    await w.get('[data-testid="dry-run-records-more"]').trigger('click')
    await flushPromises()
    expect(w.find('[data-testid="dry-run-record-77"]').exists()).toBe(true)
    await w.get('[data-testid="dry-run-records-retry"]').trigger('click')
    await flushPromises()
    expect(w.find('[data-testid="dry-run-record-78"]').exists()).toBe(true)
    expect(w.find('[data-testid="dry-run-records-retry"]').exists()).toBe(false)
  })

  it('keeps the list when refreshing fails', async () => {
    const w = mountDialog('message')
    await flushPromises()
    api.listExecutionRecords.mockRejectedValueOnce(new Error('down'))
    ;(w.vm as unknown as { refresh: () => void }).refresh()
    await flushPromises()
    expect(w.find('[data-testid="dry-run-record-77"]').exists()).toBe(true)
    expect(w.find('[data-testid="dry-run-records-retry"]').exists()).toBe(true)
  })

  it('moves focus to the first field that needs fixing and marks the name as required', async () => {
    const w = mount(DryRunDialog, {
      props: { show: true, groupId: 12, blueprintId: 5, event: 'message', running: false, error: null, fieldErrors: [] },
      global: { plugins: [i18n], stubs: { NModal: Show, Modal: Show } },
      attachTo: document.body,
    })
    await flushPromises()
    await w.get('[data-testid="dry-run-tab-form"]').trigger('click')
    const name = w.get('[data-testid="form-sender-name"]')
    expect(name.attributes('aria-required')).toBe('true')
    expect(w.text()).toContain('Name (required)')
    await w.get('[data-testid="dry-run-submit"]').trigger('click')
    await flushPromises()
    expect(document.activeElement).toBe(name.element)
    expect(name.attributes('aria-describedby')).toBe(w.get('[data-testid="form-sender-name-error"]').attributes('id'))
  })

  it('switches the join method with the arrow keys', async () => {
    const w = mountDialog('member_join')
    await flushPromises()
    await w.get('[data-testid="dry-run-tab-form"]').trigger('click')
    await w.get('[data-testid="form-method-self"]').trigger('keydown', { key: 'ArrowRight' })
    expect(w.get('[data-testid="form-method-invite_link"]').attributes('aria-checked')).toBe('true')
  })

  it('lays the switches out with the shared toggle style', async () => {
    const w = mountDialog('message')
    await flushPromises()
    await w.get('[data-testid="dry-run-tab-form"]').trigger('click')
    expect(w.find('.dr-check').exists()).toBe(false)
    expect(w.get('[data-testid="form-forwarded"]').element.closest('label')!.classList).toContain('rg-toggle')
    expect(w.findAll('fieldset.rg-fieldset').length).toBeGreaterThan(0)
  })
})
