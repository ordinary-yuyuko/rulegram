import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { enableAutoUnmount, flushPromises, mount } from '@vue/test-utils'
import { createPinia, setActivePinia } from 'pinia'
import { createMemoryHistory, createRouter } from 'vue-router'
import { i18n } from '../i18n'
import { installObserver } from '../testing/observer'
import RootAccessPage from './RootAccessPage.vue'

const api = vi.hoisted(() => ({
  getAccessMode: vi.fn(),
  setAccessMode: vi.fn(),
  previewAccessMode: vi.fn(),
  listAllowlist: vi.fn(),
  addAllowlistEntry: vi.fn(),
  removeAllowlistEntry: vi.fn(),
  listAdmissionRequests: vi.fn(),
  approveAdmissionRequest: vi.fn(),
  rejectAdmissionRequest: vi.fn(),
  restoreAdmissionRequest: vi.fn(),
  getMe: vi.fn(),
}))
vi.mock('../api/gen/sdk.gen', () => api)

type DialogOptions = { title: string; content: () => unknown; positiveText: string; onPositiveClick: () => unknown }
const dialogWarning = vi.hoisted(() => vi.fn())
const dialogError = vi.hoisted(() => vi.fn())
const messageSuccess = vi.hoisted(() => vi.fn())
vi.mock('naive-ui', async (orig) => ({
  ...(await orig<typeof import('naive-ui')>()),
  useDialog: () => ({ warning: dialogWarning, error: dialogError }),
  useMessage: () => ({ success: messageSuccess }),
}))

const ENTRY = {
  chat_id: -1001,
  title: 'Allowed group',
  source: 'mode_switch',
  created_by: { telegram_id: 999, display_name: 'Root user' },
  created_at: '2026-12-18T10:00:00Z',
  group: { id: 12, bot_status: 'present' },
}
const MANUAL = { ...ENTRY, chat_id: -1002, title: null, source: 'manual', created_by: { telegram_id: 998, display_name: null }, group: null }

function request(chatId: number, status: 'pending' | 'rejected') {
  return {
    chat_id: chatId,
    title: `Request ${chatId}`,
    added_by: { telegram_id: 111, display_name: 'Alice' },
    first_seen_at: '2026-12-18T09:00:00Z',
    last_seen_at: '2026-12-18T10:00:00Z',
    count: 2,
    status,
  }
}

function res(data: unknown, status = 200) {
  return { data, response: new Response(null, { status }) }
}

function failed(status: number) {
  return { data: undefined, error: {}, response: new Response(null, { status }) }
}

function page(items: unknown[]) {
  return res({ items, next_cursor: null })
}

function dialogText(fn: ReturnType<typeof vi.fn>) {
  const opts = fn.mock.calls.at(-1)![0] as DialogOptions
  const wrapper = mount({ render: opts.content as () => never })
  const text = wrapper.text()
  wrapper.unmount()
  return { opts, text }
}

async function mountPage() {
  const router = createRouter({
    history: createMemoryHistory(),
    routes: [
      { path: '/root/access', component: RootAccessPage },
      { path: '/groups/:groupId', component: { template: '<div />' } },
    ],
  })
  await router.push('/root/access')
  await router.isReady()
  const wrapper = mount(RootAccessPage, { global: { plugins: [router, i18n] } })
  await flushPromises()
  return wrapper
}

enableAutoUnmount(afterEach)

describe('RootAccessPage', () => {
  beforeEach(() => {
    setActivePinia(createPinia())
    i18n.global.locale.value = 'en'
    installObserver()
    for (const fn of Object.values(api)) fn.mockReset()
    dialogWarning.mockReset().mockImplementation(() => ({}))
    dialogError.mockReset().mockImplementation(() => ({}))
    messageSuccess.mockReset()
    api.getAccessMode.mockResolvedValue(res({ mode: 'open', updated_by: null, updated_at: '2026-12-18T10:00:00Z' }))
    api.listAllowlist.mockResolvedValue(page([ENTRY, MANUAL]))
    api.listAdmissionRequests.mockImplementation(({ query }: { query: { status: 'pending' | 'rejected' } }) =>
      Promise.resolve(page(query.status === 'pending' ? [request(-2001, 'pending')] : [request(-3001, 'rejected')])),
    )
  })
  afterEach(() => vi.unstubAllGlobals())

  it('loads all four sections', async () => {
    const wrapper = await mountPage()
    expect(wrapper.get('[data-testid="mode-open"] [data-testid="mode-current"]').text()).toBe('Current')
    expect(wrapper.find('[data-testid="switch-open"]').exists()).toBe(false)
    expect(wrapper.find('[data-testid="switch-allowlist"]').exists()).toBe(true)

    const entry = wrapper.get('[data-testid="entry--1001"]').text()
    expect(entry).toContain('Allowed group')
    expect(entry).toContain('Added on mode switch')
    expect(entry).toContain('Root user')
    expect(entry).toContain('Bot in group')
    const manual = wrapper.get('[data-testid="entry--1002"]').text()
    expect(manual).toContain('Entered by group ID')
    expect(manual).toContain('998')
    expect(manual).toContain('Not registered')

    expect(api.listAdmissionRequests).toHaveBeenCalledWith({ query: { status: 'pending', cursor: undefined } })
    expect(api.listAdmissionRequests).toHaveBeenCalledWith({ query: { status: 'rejected', cursor: undefined } })
    const pending = wrapper.get('[data-testid="pending--2001"]').text()
    expect(pending).toContain('Alice')
    expect(pending).toContain('2')
    expect(wrapper.find('[data-testid="restore--3001"]').exists()).toBe(true)
  })

  it('explains what switching to allowlist mode does before switching', async () => {
    api.setAccessMode.mockResolvedValue(res({ mode: 'allowlist', added_to_allowlist: 2 }))
    api.previewAccessMode.mockResolvedValue(res({ added_to_allowlist: 3, instance_bot_groups: 2 }))
    const wrapper = await mountPage()
    await wrapper.get('[data-testid="switch-allowlist"]').trigger('click')
    await flushPromises()
    expect(api.previewAccessMode).toHaveBeenCalledWith({ query: { mode: 'allowlist' } })
    const { opts, text } = dialogText(dialogWarning)
    expect(opts.title).toBe('Switch to allowlist mode')
    expect(opts.positiveText).toBe('Switch')
    expect(text).toContain('Every group the bot is in now will be added to the bot group allowlist.')
    expect(text).toContain('2 groups that never chose a group service bot will start being run by the main bot.')
    expect(text).toContain('Groups that are not registered yet')
    expect(api.setAccessMode).not.toHaveBeenCalled()

    api.getAccessMode.mockResolvedValue(
      res({ mode: 'allowlist', updated_by: { telegram_id: 999, display_name: 'Root user' }, updated_at: '2026-12-18T10:00:00Z' }),
    )
    await opts.onPositiveClick()
    await flushPromises()
    expect(api.setAccessMode).toHaveBeenCalledWith({ body: { mode: 'allowlist' } })
    expect(messageSuccess).toHaveBeenCalledWith('Switched to allowlist mode; 2 groups were added to the bot group allowlist')
    expect(wrapper.find('[data-testid="mode-notice"]').exists()).toBe(false)
    expect(wrapper.find('[data-testid="mode-allowlist"] [data-testid="mode-current"]').exists()).toBe(true)
    expect(wrapper.get('[data-testid="mode-updated"]').text()).toContain('Root user')
    expect(api.listAllowlist).toHaveBeenCalledTimes(2)
  })

  it('says no group starts being run by the main bot when the preview counts none', async () => {
    api.previewAccessMode.mockResolvedValue(res({ added_to_allowlist: 0, instance_bot_groups: 0 }))
    const wrapper = await mountPage()
    await wrapper.get('[data-testid="switch-allowlist"]').trigger('click')
    await flushPromises()
    const { text } = dialogText(dialogWarning)
    expect(text).toContain('No group will start being run by the main bot because of this.')
    expect(text).not.toContain('0 groups')
  })

  it('still asks before switching when the preview fails', async () => {
    api.previewAccessMode.mockResolvedValue(failed(503))
    api.setAccessMode.mockResolvedValue(res({ mode: 'allowlist', added_to_allowlist: 0 }))
    const wrapper = await mountPage()
    await wrapper.get('[data-testid="switch-allowlist"]').trigger('click')
    await flushPromises()
    const { opts, text } = dialogText(dialogWarning)
    expect(text).toContain('Could not count how many groups will start being run by the main bot.')
    await opts.onPositiveClick()
    await flushPromises()
    expect(api.setAccessMode).toHaveBeenCalledWith({ body: { mode: 'allowlist' } })
  })

  it('does not preview when switching to open mode', async () => {
    api.getAccessMode.mockResolvedValue(res({ mode: 'allowlist', updated_by: null, updated_at: '2026-12-18T10:00:00Z' }))
    const wrapper = await mountPage()
    await wrapper.get('[data-testid="switch-open"]').trigger('click')
    await flushPromises()
    const { opts, text } = dialogText(dialogWarning)
    expect(opts.title).toBe('Switch to open mode')
    expect(text).toContain('can no longer use the instance bot')
    expect(api.previewAccessMode).not.toHaveBeenCalled()
  })

  it('tells Root the bot must be added again when approving', async () => {
    api.approveAdmissionRequest.mockResolvedValue(res(ENTRY))
    const wrapper = await mountPage()
    expect(wrapper.get('[data-testid="approve-hint"]').text()).toContain('add the bot to the group again')
    await wrapper.get('[data-testid="approve--2001"]').trigger('click')
    const { opts, text } = dialogText(dialogWarning)
    expect(text).toContain('someone needs to add the bot to the group again')
    await opts.onPositiveClick()
    await flushPromises()
    expect(api.approveAdmissionRequest).toHaveBeenCalledWith({ path: { chat_id: -2001 } })
    expect(messageSuccess).toHaveBeenCalledWith('Approved. Someone needs to add the bot to the group again.')
    expect(wrapper.find('[data-testid="pending--2001"]').exists()).toBe(false)
    expect(api.listAdmissionRequests).toHaveBeenCalledTimes(2)
    expect(api.listAllowlist).toHaveBeenCalledTimes(2)
  })

  it('explains a 409 on approve', async () => {
    api.approveAdmissionRequest.mockResolvedValue(failed(409))
    const wrapper = await mountPage()
    await wrapper.get('[data-testid="approve--2001"]').trigger('click')
    await (dialogWarning.mock.calls[0]![0] as DialogOptions).onPositiveClick()
    await flushPromises()
    expect(wrapper.get('[data-testid="requests-notice"]').text()).toContain('Undo the rejection')
  })

  it('explains a 409 when the group is already on the allowlist', async () => {
    api.addAllowlistEntry.mockResolvedValue(failed(409))
    const wrapper = await mountPage()
    await wrapper.get('[data-testid="chat-id-input"]').setValue('-1001')
    await wrapper.get('form').trigger('submit')
    await flushPromises()
    expect(api.addAllowlistEntry).toHaveBeenCalledWith({ body: { chat_id: -1001 } })
    expect(wrapper.get('[data-testid="allowlist-notice"]').text()).toContain('already on the bot group allowlist')
  })

  it('rejects input that is not a group ID', async () => {
    const wrapper = await mountPage()
    await wrapper.get('[data-testid="chat-id-input"]').setValue('abc')
    await wrapper.get('form').trigger('submit')
    await flushPromises()
    expect(api.addAllowlistEntry).not.toHaveBeenCalled()
    expect(wrapper.find('[data-testid="allowlist-notice"]').exists()).toBe(false)
    expect(wrapper.get('[data-testid="chat-id-error"]').text()).toContain('Enter a full group ID')
    const input = wrapper.get('[data-testid="chat-id-input"]')
    expect(input.attributes('aria-invalid')).toBe('true')
    expect(input.attributes('aria-describedby')).toBe('chat-id-error')
    await input.setValue('-100')
    expect(wrapper.find('[data-testid="chat-id-error"]').exists()).toBe(false)
    expect(input.attributes('aria-invalid')).toBeUndefined()
  })

  it('warns that the bot leaves when removing in allowlist mode', async () => {
    api.getAccessMode.mockResolvedValue(res({ mode: 'allowlist', updated_by: null, updated_at: '2026-12-18T10:00:00Z' }))
    api.removeAllowlistEntry.mockResolvedValue(res(undefined, 204))
    const wrapper = await mountPage()
    await wrapper.get('[data-testid="remove--1001"]').trigger('click')
    const { opts, text } = dialogText(dialogError)
    expect(text).toContain('then leave it')
    expect(opts.positiveText).toBe('Remove')
    await opts.onPositiveClick()
    await flushPromises()
    expect(api.removeAllowlistEntry).toHaveBeenCalledWith({ path: { chat_id: -1001 } })
    expect(messageSuccess).toHaveBeenCalledWith('Removed from the bot group allowlist')
    expect(wrapper.find('[data-testid="entry--1001"]').exists()).toBe(false)
    expect(wrapper.find('[data-testid="entry--1002"]').exists()).toBe(true)
    expect(api.listAllowlist).toHaveBeenCalledTimes(1)
  })

  it('says the service is unavailable when a list answers 503', async () => {
    api.listAllowlist.mockResolvedValue(failed(503))
    const wrapper = await mountPage()
    expect(wrapper.get('[data-testid="allowlist-error"]').text()).toContain('Service unavailable')
  })

  it('moves rejected and restored requests between lists in place', async () => {
    api.rejectAdmissionRequest.mockResolvedValue(res(undefined, 204))
    api.restoreAdmissionRequest.mockResolvedValue(res(undefined, 204))
    const wrapper = await mountPage()
    await wrapper.get('[data-testid="reject--2001"]').trigger('click')
    await flushPromises()
    expect(api.rejectAdmissionRequest).toHaveBeenCalledWith({ path: { chat_id: -2001 } })
    expect(wrapper.find('[data-testid="pending--2001"]').exists()).toBe(false)
    expect(api.listAdmissionRequests).toHaveBeenCalledTimes(3)
    expect(api.listAdmissionRequests).toHaveBeenLastCalledWith({ query: { status: 'rejected', cursor: undefined } })
    await wrapper.get('[data-testid="restore--3001"]').trigger('click')
    await flushPromises()
    expect(api.restoreAdmissionRequest).toHaveBeenCalledWith({ path: { chat_id: -3001 } })
    expect(api.listAdmissionRequests).toHaveBeenCalledTimes(4)
    expect(api.listAdmissionRequests).toHaveBeenLastCalledWith({ query: { status: 'pending', cursor: undefined } })
  })

  it('shows not found when the caller is not Root', async () => {
    api.getAccessMode.mockResolvedValue(failed(404))
    api.listAllowlist.mockResolvedValue(failed(404))
    api.listAdmissionRequests.mockResolvedValue(failed(404))
    const wrapper = await mountPage()
    expect(wrapper.get('[data-testid="not-found"]').text()).toContain('Not found')
    expect(wrapper.find('[data-testid="mode-panel"]').exists()).toBe(false)
  })
})
