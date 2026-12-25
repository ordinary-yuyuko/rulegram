import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { enableAutoUnmount, flushPromises, mount } from '@vue/test-utils'
import { createPinia, setActivePinia } from 'pinia'
import { h, ref } from 'vue'
import { createMemoryHistory, createRouter } from 'vue-router'
import { i18n } from '../i18n'
import { groupKey } from '../composables/useGroup'
import type { GroupBody } from '../api/gen/types.gen'
import GroupLLMUpstreamsPage from './GroupLLMUpstreamsPage.vue'

const api = vi.hoisted(() => ({
  listGroupLlmUpstreams: vi.fn(),
  createGroupLlmUpstream: vi.fn(),
  updateGroupLlmUpstream: vi.fn(),
  deleteGroupLlmUpstream: vi.fn(),
  testGroupLlmUpstream: vi.fn(),
  setLlmUpstreamDelegation: vi.fn(),
  getMe: vi.fn(),
}))
vi.mock('../api/gen/sdk.gen', () => api)

const dialog = vi.hoisted(() => ({ warning: vi.fn(), error: vi.fn() }))
vi.mock('naive-ui', async (orig) => ({
  ...(await orig<typeof import('naive-ui')>()),
  useDialog: () => dialog,
  useMessage: () => ({ success: vi.fn() }),
}))

function group(actions: string[]): GroupBody {
  return {
    id: 12,
    chat_id: -1001234567890,
    title: 'Example group',
    type: 'supergroup',
    bot_status: 'present',
    serving: true,
    joined_at: '2026-12-18T10:00:00Z',
    left_at: null,
    admins_synced_at: '2026-12-18T10:00:00Z',
    admins_stale: false,
    admin_type: 'owner',
    allowed_actions: ['group.view', 'group.llm_upstreams.view', ...actions],
    admins: [],
    settings: { delete_service_messages: [], mute_channel_as_ban: false },
    record_exports: { available: false, delegation: false },
    not_serving_reason: null,
    service_bot: { kind: 'instance', bot_id: null, username: 'madoumaki_bot', implicit: false, delegation: false },
    send_nodes: { delegation: false },
  }
}

const OWN = {
  id: 7,
  name: 'Our DeepSeek',
  template: { id: 2, name: 'DeepSeek BYOK' },
  protocol: 'openai-compatible',
  host: 'https://api.deepseek.com',
  key_last4: 'a1b2',
  allow_images: true,
  usable: true,
  unusable_reason: null,
  created_by: { telegram_id: 111, display_name: 'Alice' },
  created_at: '2026-12-19T11:00:00Z',
  updated_at: '2026-12-19T11:00:00Z',
  retry: { timeout_ms: null, max_retries: 1, retry_backoff_ms: null } as Record<string, number | null>,
  effective: { timeout_ms: 30000, max_retries: 1, retry_backoff_ms: 1000 },
  warnings: [] as string[],
}
const SHORT = { ...OWN, id: 8, name: 'Short key', key_last4: null, allow_images: false, usable: false, unusable_reason: 'template_disabled' }
const { template: _template, ...NO_TEMPLATE } = OWN
const CUSTOM = { ...NO_TEMPLATE, id: 9, name: 'Our gateway', base_url: 'https://llm.example.com/v1', host: 'https://llm.example.com' }

function body(over: Record<string, unknown> = {}) {
  return {
    platform_llm_upstreams: [
      { id: 3, name: 'DeepSeek', protocol: 'openai-compatible', allow_images: true, usable: true, unusable_reason: null, presets: [{ id: 11, display_name: 'DeepSeek low', model_id: 'deepseek-chat' }] },
      { id: 4, name: 'Jev', protocol: 'jev', allow_images: false, usable: false, unusable_reason: 'no_key', presets: [] },
    ],
    templates: [{ id: 2, name: 'DeepSeek BYOK', protocol: 'openai-compatible', host: 'https://api.deepseek.com' }],
    group_llm_upstreams: [OWN, SHORT],
    group_llm_upstream_count: 2,
    group_llm_upstream_limit: 10,
    custom_base_url: false,
    delegation: false,
    ...over,
  }
}

function res(data: unknown, status = 200) {
  return { data, response: new Response(null, { status }) }
}

function failed(status: number, reason?: string, errors: unknown[] = []) {
  const headers = reason ? { 'X-Madoumaki-Reason': reason } : undefined
  return { data: undefined, error: { status, errors }, response: new Response(null, { status, headers }) }
}

async function mountPage(actions: string[], { attach = false } = {}) {
  const reload = vi.fn().mockResolvedValue(undefined)
  const router = createRouter({
    history: createMemoryHistory(),
    routes: [
      { path: '/groups/:groupId/llm-upstreams', component: GroupLLMUpstreamsPage },
      { path: '/groups/:groupId/usage', component: { render: () => h('div', 'usage') } },
    ],
  })
  await router.push('/groups/12/llm-upstreams')
  const current = ref(group(actions))
  const wrapper = mount(GroupLLMUpstreamsPage, {
    global: {
      plugins: [i18n, router],
      provide: { [groupKey as symbol]: { group: current, setGroup: vi.fn(), reload } },
    },
    attachTo: attach ? document.body : undefined,
  })
  await flushPromises()
  return { wrapper, reload, current }
}

enableAutoUnmount(afterEach)

describe('GroupLLMUpstreamsPage', () => {
  beforeEach(() => {
    setActivePinia(createPinia())
    i18n.global.locale.value = 'en'
    for (const fn of [...Object.values(api), dialog.warning, dialog.error]) fn.mockReset()
    dialog.warning.mockReturnValue({})
    dialog.error.mockReturnValue({})
    api.listGroupLlmUpstreams.mockResolvedValue(res(body()))
  })

  it('lists platform LLM upstreams without base URL or key, and group LLM upstreams with BYOK and the quota', async () => {
    const { wrapper } = await mountPage([])
    expect(api.listGroupLlmUpstreams).toHaveBeenCalledWith({ path: { group_id: 12 } })
    const deepseek = wrapper.get('[data-testid="platform-3"]').text()
    expect(deepseek).toContain('DeepSeek low')
    expect(deepseek).toContain('Available')
    expect(deepseek).not.toContain('https://')
    expect(wrapper.get('[data-testid="platform-reason-4"]').text()).toContain('no platform key')

    const own = wrapper.get('[data-testid="own-7"]').text()
    expect(own).toContain('BYOK')
    expect(own).toContain('DeepSeek BYOK')
    expect(own).toContain('https://api.deepseek.com')
    expect(wrapper.get('[data-testid="own-key-7"]').text()).toBe('••••a1b2')
    expect(wrapper.get('[data-testid="quota"]').text()).toContain('2 of 10 created')
  })

  it('fully hides a key whose key_last4 is null', async () => {
    const { wrapper } = await mountPage([])
    expect(wrapper.get('[data-testid="own-key-8"]').text()).toBe('••••••••')
    expect(wrapper.get('[data-testid="own-8"]').text()).toContain('the LLM upstream template is disabled')
  })

  it('renders no management buttons without group.llm_upstreams.manage', async () => {
    const { wrapper } = await mountPage([])
    expect(wrapper.find('[data-testid="create"]').exists()).toBe(false)
    for (const kind of ['test', 'rename', 'rekey', 'delete']) {
      expect(wrapper.find(`[data-testid="own-${kind}-7"]`).exists()).toBe(false)
    }
    expect(wrapper.find('[data-testid="delegation-toggle"]').exists()).toBe(false)
    expect(wrapper.get('[data-testid="delegation-state"]').text()).toContain('Only the owner')
  })

  it('shows management buttons with group.llm_upstreams.manage and disables testing on a disabled template', async () => {
    const { wrapper } = await mountPage(['group.llm_upstreams.manage'])
    expect(wrapper.find('[data-testid="create"]').exists()).toBe(true)
    expect(wrapper.get('[data-testid="own-test-7"]').attributes('disabled')).toBeUndefined()
    expect(wrapper.get('[data-testid="own-test-8"]').attributes('disabled')).toBeDefined()

    api.testGroupLlmUpstream.mockResolvedValue(
      res({ result: 'invalid_key', duration_ms: 90, upstream_status: 401, models: null, timed_out: false, retry_after_seconds: 0, detail: 'bad key' }),
    )
    await wrapper.get('[data-testid="own-test-7"]').trigger('click')
    await flushPromises()
    expect(api.testGroupLlmUpstream).toHaveBeenCalledWith({ path: { group_id: 12, group_llm_upstream_id: 7 } })
    expect(wrapper.get('[data-testid="test-headline"]').text()).toBe('Invalid key')
  })

  it('shows the delegation switch with group.llm_upstreams.delegate and calls reload after toggling', async () => {
    api.setLlmUpstreamDelegation.mockResolvedValue(res({ enabled: true }))
    const { wrapper, reload } = await mountPage(['group.llm_upstreams.manage', 'group.llm_upstreams.delegate'])
    const toggle = wrapper.get('[data-testid="delegation-toggle"]')
    expect((toggle.element as HTMLInputElement).checked).toBe(false)
    api.listGroupLlmUpstreams.mockResolvedValue(res(body({ delegation: true })))
    await toggle.setValue(true)
    await flushPromises()
    expect(api.setLlmUpstreamDelegation).toHaveBeenCalledWith({ path: { group_id: 12 }, body: { enabled: true } })
    expect(reload).toHaveBeenCalledTimes(1)
    expect((wrapper.get('[data-testid="delegation-toggle"]').element as HTMLInputElement).checked).toBe(true)
  })

  it('shows the limit text when creating hits limit_reached', async () => {
    api.createGroupLlmUpstream.mockResolvedValue(failed(409, 'limit_reached'))
    const { wrapper } = await mountPage(['group.llm_upstreams.manage'])
    await wrapper.get('[data-testid="create"]').trigger('click')
    await wrapper.get('[data-testid="create-name"]').setValue('Another')
    await wrapper.get('[data-testid="create-key"]').setValue('sk-secret-value')
    await wrapper.get('[data-testid="create-form"]').trigger('submit')
    await flushPromises()
    expect(api.createGroupLlmUpstream).toHaveBeenCalledWith({
      path: { group_id: 12 },
      body: { template_id: 2, name: 'Another', key: 'sk-secret-value', allow_images: false },
    })
    expect(wrapper.get('[data-testid="create-error"]').text()).toContain('reached the group LLM upstream limit (10)')
  })

  it('marks which LLM upstreams allow images, in both lists', async () => {
    const { wrapper } = await mountPage([])
    expect(wrapper.get('[data-testid="platform-images-3"]').text()).toBe('Allows images')
    expect(wrapper.find('[data-testid="platform-images-4"]').exists()).toBe(false)
    expect(wrapper.get('[data-testid="own-images-7"]').text()).toBe('Allows images')
    expect(wrapper.find('[data-testid="own-images-8"]').exists()).toBe(false)
    expect(wrapper.find('[data-testid="own-images-toggle-7"]').exists()).toBe(false)
  })

  it('creates a group LLM upstream with images allowed only when the switch is turned on', async () => {
    api.createGroupLlmUpstream.mockResolvedValue(res({ ...OWN, id: 9, name: 'Vision' }, 201))
    const { wrapper } = await mountPage(['group.llm_upstreams.manage'])
    await wrapper.get('[data-testid="create"]').trigger('click')
    const allow = wrapper.get('[data-testid="create-allow-images"]')
    expect((allow.element as HTMLInputElement).checked).toBe(false)
    expect(wrapper.get('[data-testid="create-form"]').text()).toContain('Turn on only if the model accepts images')
    await wrapper.get('[data-testid="create-name"]').setValue('Vision')
    await wrapper.get('[data-testid="create-key"]').setValue('sk-secret-value')
    await allow.setValue(true)
    await wrapper.get('[data-testid="create-form"]').trigger('submit')
    await flushPromises()
    expect(api.createGroupLlmUpstream).toHaveBeenCalledWith({
      path: { group_id: 12 },
      body: { template_id: 2, name: 'Vision', key: 'sk-secret-value', allow_images: true },
    })
  })

  it('warns about images when the template is OpenRouter Decisions', async () => {
    api.listGroupLlmUpstreams.mockResolvedValue(
      res(body({ templates: [body().templates[0], { id: 5, name: 'OpenRouter Decisions', protocol: 'openrouter-decisions', host: 'https://openrouter.ai' }] })),
    )
    const { wrapper } = await mountPage(['group.llm_upstreams.manage'])
    await wrapper.get('[data-testid="create"]').trigger('click')
    expect(wrapper.find('[data-testid="create-images-caveat"]').exists()).toBe(false)
    await wrapper.get('[data-testid="create-template"]').setValue(5)
    expect(wrapper.get('[data-testid="create-images-caveat"]').text()).toContain('only models like TypeSafe jev accept images')
  })

  it('says the program identity Root set is sent when the template is OpenRouter', async () => {
    api.listGroupLlmUpstreams.mockResolvedValue(
      res(body({ templates: [body().templates[0], { id: 6, name: 'OpenRouter', protocol: 'openrouter-llm', host: 'https://openrouter.ai' }] })),
    )
    const { wrapper } = await mountPage(['group.llm_upstreams.manage'])
    await wrapper.get('[data-testid="create"]').trigger('click')
    expect(wrapper.find('[data-testid="create-identity-note"]').exists()).toBe(false)
    await wrapper.get('[data-testid="create-template"]').setValue(6)
    expect(wrapper.get('[data-testid="create-identity-note"]').text()).toContain('carry the program identity Root has set')
    expect(wrapper.find('[data-testid="create-images-caveat"]').exists()).toBe(false)
  })

  it('turns images on and off for a group LLM upstream from the list', async () => {
    api.updateGroupLlmUpstream.mockResolvedValue(res({ ...SHORT, allow_images: true }))
    const { wrapper } = await mountPage(['group.llm_upstreams.manage'])
    expect(wrapper.get('[data-testid="own-images-hint"]').text()).toContain('makes decision nodes fail')
    const on = wrapper.get('[data-testid="own-images-toggle-7"]')
    const off = wrapper.get('[data-testid="own-images-toggle-8"]')
    expect((on.element as HTMLInputElement).checked).toBe(true)
    expect((off.element as HTMLInputElement).checked).toBe(false)
    api.listGroupLlmUpstreams.mockResolvedValue(res(body({ group_llm_upstreams: [OWN, { ...SHORT, allow_images: true }] })))
    await off.setValue(true)
    await flushPromises()
    expect(api.updateGroupLlmUpstream).toHaveBeenCalledWith({ path: { group_id: 12, group_llm_upstream_id: 8 }, body: { allow_images: true } })
    expect(wrapper.get('[data-testid="own-images-8"]').text()).toBe('Allows images')
    expect((wrapper.get('[data-testid="own-images-toggle-8"]').element as HTMLInputElement).checked).toBe(true)
  })

  it('puts the switch back and says why when changing images fails', async () => {
    api.updateGroupLlmUpstream.mockResolvedValue(failed(503))
    const { wrapper } = await mountPage(['group.llm_upstreams.manage'])
    await wrapper.get('[data-testid="own-images-toggle-8"]').setValue(true)
    await flushPromises()
    expect((wrapper.get('[data-testid="own-images-toggle-8"]').element as HTMLInputElement).checked).toBe(false)
    expect(wrapper.find('[data-testid="own-notice"]').exists()).toBe(true)
  })

  it('puts the delegation switch back when it fails, and the notice can be closed', async () => {
    api.setLlmUpstreamDelegation.mockResolvedValue(failed(500))
    const { wrapper } = await mountPage(['group.llm_upstreams.manage', 'group.llm_upstreams.delegate'])
    await wrapper.get('[data-testid="delegation-toggle"]').setValue(true)
    await flushPromises()
    expect((wrapper.get('[data-testid="delegation-toggle"]').element as HTMLInputElement).checked).toBe(false)
    await wrapper.get('[data-testid="own-notice-close"]').trigger('click')
    expect(wrapper.find('[data-testid="own-notice"]').exists()).toBe(false)
  })

  it('says who can change delegation when the switch is not offered', async () => {
    const { wrapper } = await mountPage([])
    const state = wrapper.get('[data-testid="delegation-state"]')
    expect(state.text()).toContain('Only the owner can change this')
    expect(wrapper.get('[data-testid="delegation"]').text()).toContain('Let group admins manage group LLM upstreams')
  })

  it('deletes after a danger confirmation that says it cannot be undone', async () => {
    api.deleteGroupLlmUpstream.mockResolvedValue({ data: undefined, response: new Response(null, { status: 204 }) })
    const { wrapper } = await mountPage(['group.llm_upstreams.manage'])
    await wrapper.get('[data-testid="own-delete-7"]').trigger('click')
    const opts = dialog.error.mock.calls[0][0]
    expect(mount({ render: opts.content }, { global: { plugins: [i18n] } }).find('.dialog-warn').exists()).toBe(true)
    expect(api.deleteGroupLlmUpstream).not.toHaveBeenCalled()
    await opts.onPositiveClick()
    await flushPromises()
    expect(api.deleteGroupLlmUpstream).toHaveBeenCalledWith({ path: { group_id: 12, group_llm_upstream_id: 7 } })
  })

  it('tests two group LLM upstreams at once', async () => {
    api.listGroupLlmUpstreams.mockResolvedValue(res(body({ group_llm_upstreams: [OWN, { ...OWN, id: 9, name: 'Second' }] })))
    api.testGroupLlmUpstream.mockReturnValue(new Promise(() => {}))
    const { wrapper } = await mountPage(['group.llm_upstreams.manage'])
    await wrapper.get('[data-testid="own-test-7"]').trigger('click')
    await wrapper.get('[data-testid="own-test-9"]').trigger('click')
    expect(wrapper.get('[data-testid="own-test-7"]').attributes('disabled')).toBeDefined()
    expect(wrapper.get('[data-testid="own-test-9"]').attributes('disabled')).toBeDefined()
  })

  it('asks before switching away from a half-typed key, and focuses the field it opens', async () => {
    const { wrapper } = await mountPage(['group.llm_upstreams.manage'], { attach: true })
    await wrapper.get('[data-testid="own-rekey-7"]').trigger('click')
    await flushPromises()
    expect(document.activeElement).toBe(wrapper.get('[data-testid="edit-input"]').element)
    await wrapper.get('[data-testid="edit-input"]').setValue('sk-new')
    await wrapper.get('[data-testid="own-rename-8"]').trigger('click')
    expect(dialog.warning).toHaveBeenCalledTimes(1)
    expect(wrapper.find('[data-testid="own-edit-7"]').exists()).toBe(true)
    await dialog.warning.mock.calls[0][0].onPositiveClick()
    await flushPromises()
    expect(wrapper.find('[data-testid="own-edit-7"]').exists()).toBe(false)
    expect((wrapper.get('[data-testid="edit-input"]').element as HTMLInputElement).value).toBe('Short key')
  })

  it('loads again for another group', async () => {
    const { current } = await mountPage([])
    current.value = { ...current.value, id: 13 }
    await flushPromises()
    expect(api.listGroupLlmUpstreams).toHaveBeenLastCalledWith({ path: { group_id: 13 } })
  })

  it('disables creating when the group is already at the limit', async () => {
    api.listGroupLlmUpstreams.mockResolvedValue(res(body({ group_llm_upstream_count: 10 })))
    const { wrapper } = await mountPage(['group.llm_upstreams.manage'])
    expect(wrapper.get('[data-testid="create"]').attributes('disabled')).toBeDefined()
    expect(wrapper.get('[data-testid="limit-hint"]').text()).toContain('(10)')
  })
  it('has the retry group when creating and sends it only when filled in', async () => {
    api.createGroupLlmUpstream.mockResolvedValue(res({ ...OWN, id: 9, name: 'Patient' }, 201))
    const { wrapper } = await mountPage(['group.llm_upstreams.manage'])
    await wrapper.get('[data-testid="create"]').trigger('click')
    const form = wrapper.get('[data-testid="create-form"]')
    expect(form.get('[data-testid="retry-fields"]').get('legend').text()).toBe('Retries')
    expect(form.get('[data-testid="retry-max_retries-default"]').text()).toBe('Leave empty to use the default')
    await wrapper.get('[data-testid="create-name"]').setValue('Patient')
    await wrapper.get('[data-testid="create-key"]').setValue('sk-secret-value')
    await form.get('[data-testid="retry-max_retries"]').setValue('1')
    await form.get('[data-testid="retry-retry_backoff_ms"]').setValue('0.5')
    await form.trigger('submit')
    await flushPromises()
    expect(api.createGroupLlmUpstream).toHaveBeenCalledWith({
      path: { group_id: 12 },
      body: { template_id: 2, name: 'Patient', key: 'sk-secret-value', allow_images: false, retry: { timeout_ms: null, max_retries: 1, retry_backoff_ms: 500 } },
    })
  })

  it('shows body.retry.* errors under the matching input when creating', async () => {
    api.createGroupLlmUpstream.mockResolvedValue(failed(422, 'invalid_input', [{ location: 'body.retry.retry_backoff_ms', message: 'out_of_range' }]))
    const { wrapper } = await mountPage(['group.llm_upstreams.manage'])
    await wrapper.get('[data-testid="create"]').trigger('click')
    const form = wrapper.get('[data-testid="create-form"]')
    await wrapper.get('[data-testid="create-name"]').setValue('Patient')
    await wrapper.get('[data-testid="create-key"]').setValue('sk-secret-value')
    await form.get('[data-testid="retry-retry_backoff_ms"]').setValue('60')
    await form.trigger('submit')
    await flushPromises()
    expect(form.get('[data-testid="retry-retry_backoff_ms-error"]').text()).toBe('Must be between 0.1 and 30 seconds')
  })

  it('edits the retry group of a group LLM upstream inline', async () => {
    const { wrapper } = await mountPage([])
    expect(wrapper.find('[data-testid="own-retry-7"]').exists()).toBe(false)
    wrapper.unmount()

    const page = await mountPage(['group.llm_upstreams.manage'])
    const w = page.wrapper
    await w.get('[data-testid="own-retry-7"]').trigger('click')
    const form = w.get('[data-testid="own-edit-7"]')
    expect(form.get('[data-testid="retry-timeout_ms"]').attributes('placeholder')).toBe('30')
    expect((form.get('[data-testid="retry-max_retries"]').element as HTMLInputElement).value).toBe('1')
    expect(form.find('[data-testid="retry-max_retries-default"]').exists()).toBe(false)
    expect(form.get('[data-testid="retry-timeout_ms-default"]').text()).toBe('Leave empty to use the default')

    const warned = { ...OWN, retry: { timeout_ms: 60000, max_retries: 1, retry_backoff_ms: null }, warnings: ['retries_exceed_task_timeout'] }
    api.updateGroupLlmUpstream.mockResolvedValue(res(warned))
    api.listGroupLlmUpstreams.mockResolvedValue(res(body({ group_llm_upstreams: [warned, SHORT] })))
    await form.get('[data-testid="retry-timeout_ms"]').setValue('60')
    await form.trigger('submit')
    await flushPromises()
    expect(api.updateGroupLlmUpstream).toHaveBeenCalledWith({
      path: { group_id: 12, group_llm_upstream_id: 7 },
      body: { retry: { timeout_ms: 60000, max_retries: 1, retry_backoff_ms: null } },
    })
    expect(w.get('[data-testid="own-edit-7"]').get('[data-testid="retry-warning"]').text()).toContain('retries may not finish in time')
    expect(w.get('[data-testid="own-warn-7"]').text()).toContain('Retries may run out of time')
  })
  it('says a platform LLM upstream whose quota for this group is 0 is unavailable', async () => {
    const base = body()
    api.listGroupLlmUpstreams.mockResolvedValue(
      res({ ...base, platform_llm_upstreams: [{ ...base.platform_llm_upstreams[0], usable: false, unusable_reason: 'quota_zero' }] }),
    )
    const { wrapper } = await mountPage([])
    expect(wrapper.get('[data-testid="platform-reason-3"]').text()).toBe('Unavailable: the quota is 0')
    i18n.global.locale.value = 'zh-CN'
    await flushPromises()
    expect(wrapper.get('[data-testid="platform-reason-3"]').text()).toBe('不可用：额度为 0')
  })
  it('shows the first two presets and lists all of them behind +N', async () => {
    const base = body()
    const presets = ['A', 'B', 'C', 'D'].map((n, i) => ({ id: 20 + i, display_name: n, model_id: n === 'C' ? 'C' : `m-${n}` }))
    api.listGroupLlmUpstreams.mockResolvedValue(res({ ...base, platform_llm_upstreams: [{ ...base.platform_llm_upstreams[0], presets }] }))
    const { wrapper } = await mountPage([])
    expect(wrapper.findAll('[data-testid="platform-presets-3"] .preset:not(.preset-more)').map((p) => p.text())).toEqual(['A', 'B'])
    const more = wrapper.get('[data-testid="platform-presets-more-3"]')
    expect(more.text()).toBe('+2')
    await more.trigger('click')
    await flushPromises()
    const items = Array.from(document.querySelectorAll('[data-testid="platform-presets-list-3"] li')).map((li) => li.textContent?.trim())
    expect(items).toEqual(['Am-A', 'Bm-B', 'C', 'Dm-D'])
    wrapper.unmount()
  })

  it('has no +N when there are at most two presets', async () => {
    const { wrapper } = await mountPage([])
    expect(wrapper.get('[data-testid="platform-presets-3"]').text()).toBe('DeepSeek low')
    expect(wrapper.find('[data-testid="platform-presets-more-3"]').exists()).toBe(false)
  })

  describe('own base URL', () => {
    it('offers no choice of address when Root does not allow it', async () => {
      const { wrapper } = await mountPage(['group.llm_upstreams.manage'])
      await wrapper.get('[data-testid="create"]').trigger('click')
      expect(wrapper.find('[data-testid="create-source"]').exists()).toBe(false)
      expect(wrapper.find('[data-testid="create-base-url"]').exists()).toBe(false)
      expect(wrapper.get('[data-testid="own-panel"]').text()).toContain('Built on an LLM upstream template from Root with')
    })

    it('creates a group LLM upstream with its own protocol and base URL', async () => {
      api.listGroupLlmUpstreams.mockResolvedValue(res(body({ custom_base_url: true })))
      api.createGroupLlmUpstream.mockResolvedValue(res(CUSTOM, 201))
      const { wrapper } = await mountPage(['group.llm_upstreams.manage'])
      expect(wrapper.get('[data-testid="own-panel"]').text()).toContain('or on a protocol and base URL you fill in')
      await wrapper.get('[data-testid="create"]').trigger('click')
      expect(wrapper.get('[data-testid="create-source-template"]').attributes('aria-checked')).toBe('true')
      await wrapper.get('[data-testid="create-source-custom"]').trigger('click')
      expect(wrapper.find('[data-testid="create-template"]').exists()).toBe(false)
      expect(wrapper.get('[data-testid="create-custom-hint"]').text()).toContain('these group LLM upstreams become unavailable')
      await wrapper.get('[data-testid="create-protocol"]').setValue('anthropic-compatible')
      await wrapper.get('[data-testid="create-name"]').setValue('Our gateway')
      await wrapper.get('[data-testid="create-key"]').setValue('sk-secret-value')
      expect(wrapper.get('[data-testid="create-save"]').attributes('disabled')).toBeDefined()
      await wrapper.get('[data-testid="create-base-url"]').setValue(' https://llm.example.com/v1 ')
      await wrapper.get('[data-testid="create-form"]').trigger('submit')
      await flushPromises()
      expect(api.createGroupLlmUpstream).toHaveBeenCalledWith({
        path: { group_id: 12 },
        body: { protocol: 'anthropic-compatible', base_url: 'https://llm.example.com/v1', name: 'Our gateway', key: 'sk-secret-value', allow_images: false },
      })
    })

    it('starts on the own base URL when there are no templates, and blocks creating when that is not allowed either', async () => {
      api.listGroupLlmUpstreams.mockResolvedValue(res(body({ custom_base_url: true, templates: [] })))
      const first = await mountPage(['group.llm_upstreams.manage'])
      await first.wrapper.get('[data-testid="create"]').trigger('click')
      expect(first.wrapper.find('[data-testid="no-templates"]').exists()).toBe(false)
      expect(first.wrapper.get('[data-testid="create-source-template"]').attributes('disabled')).toBeDefined()
      expect(first.wrapper.get('[data-testid="create-source-template"]').text()).toContain('none available')
      expect(first.wrapper.find('[data-testid="create-base-url"]').exists()).toBe(true)
      first.wrapper.unmount()

      api.listGroupLlmUpstreams.mockResolvedValue(res(body({ templates: [] })))
      const { wrapper } = await mountPage(['group.llm_upstreams.manage'])
      await wrapper.get('[data-testid="create"]').trigger('click')
      expect(wrapper.get('[data-testid="no-templates"]').text()).toContain('cannot be created yet')
      expect(wrapper.get('[data-testid="create-save"]').attributes('disabled')).toBeDefined()
    })

    it('says so and reloads when Root turned own base URLs off meanwhile', async () => {
      api.listGroupLlmUpstreams.mockResolvedValue(res(body({ custom_base_url: true })))
      api.createGroupLlmUpstream.mockResolvedValue(failed(422, 'invalid_input', [{ location: 'body.base_url', message: 'custom_not_allowed' }]))
      const { wrapper } = await mountPage(['group.llm_upstreams.manage'])
      await wrapper.get('[data-testid="create"]').trigger('click')
      await wrapper.get('[data-testid="create-source-custom"]').trigger('click')
      await wrapper.get('[data-testid="create-base-url"]').setValue('https://llm.example.com/v1')
      await wrapper.get('[data-testid="create-name"]').setValue('Our gateway')
      await wrapper.get('[data-testid="create-key"]').setValue('sk-secret-value')
      api.listGroupLlmUpstreams.mockResolvedValue(res(body()))
      await wrapper.get('[data-testid="create-form"]').trigger('submit')
      await flushPromises()
      expect(api.listGroupLlmUpstreams).toHaveBeenCalledTimes(2)
      expect(wrapper.find('[data-testid="create-base-url"]').exists()).toBe(false)
      expect(wrapper.find('[data-testid="create-template"]').exists()).toBe(true)
    })

    it('shows the custom base URL error under the field', async () => {
      api.listGroupLlmUpstreams.mockResolvedValue(res(body({ custom_base_url: true })))
      api.createGroupLlmUpstream.mockResolvedValue(failed(422, 'invalid_input', [{ location: 'body.base_url', message: 'invalid_url' }]))
      const { wrapper } = await mountPage(['group.llm_upstreams.manage'])
      await wrapper.get('[data-testid="create"]').trigger('click')
      await wrapper.get('[data-testid="create-source-custom"]').trigger('click')
      await wrapper.get('[data-testid="create-base-url"]').setValue('ftp://x')
      await wrapper.get('[data-testid="create-name"]').setValue('Our gateway')
      await wrapper.get('[data-testid="create-key"]').setValue('sk-secret-value')
      await wrapper.get('[data-testid="create-form"]').trigger('submit')
      await flushPromises()
      expect(wrapper.get('[data-testid="create-base-url-error"]').text()).toContain('Not a usable base URL')
    })

    it('marks a group LLM upstream with its own base URL and lets it change the address while allowed', async () => {
      api.listGroupLlmUpstreams.mockResolvedValue(res(body({ custom_base_url: true, group_llm_upstreams: [OWN, CUSTOM] })))
      api.updateGroupLlmUpstream.mockResolvedValue(res({ ...CUSTOM, base_url: 'https://llm2.example.com/v1' }))
      const { wrapper } = await mountPage(['group.llm_upstreams.manage'])
      expect(wrapper.get('[data-testid="own-custom-9"]').text()).toBe('Own base URL')
      expect(wrapper.get('[data-testid="own-9"]').text()).toContain('https://llm.example.com')
      expect(wrapper.find('[data-testid="own-base-url-7"]').exists()).toBe(false)
      await wrapper.get('[data-testid="own-base-url-9"]').trigger('click')
      const field = wrapper.get('[data-testid="edit-input"]')
      expect((field.element as HTMLInputElement).value).toBe('https://llm.example.com/v1')
      expect(wrapper.get('[data-testid="edit-save"]').attributes('disabled')).toBeDefined()
      await field.setValue('https://llm2.example.com/v1')
      await wrapper.get('[data-testid="own-edit-9"]').trigger('submit')
      await flushPromises()
      expect(api.updateGroupLlmUpstream).toHaveBeenCalledWith({ path: { group_id: 12, group_llm_upstream_id: 9 }, body: { base_url: 'https://llm2.example.com/v1' } })
    })

    it('says it is unavailable and cannot be tested once Root turns own base URLs off', async () => {
      const off = { ...CUSTOM, usable: false, unusable_reason: 'custom_base_url_disabled' }
      api.listGroupLlmUpstreams.mockResolvedValue(res(body({ group_llm_upstreams: [off] })))
      const { wrapper } = await mountPage(['group.llm_upstreams.manage'])
      expect(wrapper.get('[data-testid="own-9"]').text()).toContain('Unavailable: Root no longer lets groups fill in their own base URL')
      const test = wrapper.get('[data-testid="own-test-9"]')
      expect(test.attributes('disabled')).toBeDefined()
      expect(test.attributes('title')).toContain('so the connection cannot be tested')
      expect(wrapper.find('[data-testid="own-base-url-9"]').exists()).toBe(false)
      await wrapper.get('[data-testid="own-delete-9"]').trigger('click')
      const opts = dialog.error.mock.calls[0][0]
      expect(mount({ render: opts.content }, { global: { plugins: [i18n] } }).find('.dialog-target').text()).toBe('Our gateway · Own base URL')
      i18n.global.locale.value = 'zh-CN'
      await flushPromises()
      expect(wrapper.get('[data-testid="own-9"]').text()).toContain('不可用：Root 已不允许群自填 base URL')
    })
  })

  describe('quota of platform LLM upstreams', () => {
    beforeEach(() => {
      vi.useFakeTimers({ toFake: ['Date'] })
      vi.setSystemTime(Date.parse('2026-12-21T10:00:00Z'))
    })
    afterEach(() => vi.useRealTimers())

    function withQuota(quota: unknown, over: Record<string, unknown> = {}) {
      const base = body()
      api.listGroupLlmUpstreams.mockResolvedValue(res({ ...base, platform_llm_upstreams: [{ ...base.platform_llm_upstreams[0], quota, ...over }] }))
    }

    it('says unlimited when quota is null', async () => {
      withQuota(null)
      const { wrapper } = await mountPage([])
      expect(wrapper.get('[data-testid="platform-quota-3"]').text()).toBe('Unlimited')
      expect(wrapper.find('[data-testid="platform-quota-reset-3"]').exists()).toBe(false)
    })

    it('shows what is left of the calls and a countdown to the reset', async () => {
      withQuota({ unit: 'calls', period: 'week', limit: 500, used: 120, no_token_requests: 0, reset_at: '2026-12-23T10:00:00Z' })
      const { wrapper } = await mountPage([])
      const row = wrapper.get('[data-testid="platform-quota-3-calls"]')
      expect(row.text()).toBe('Calls76% left120 / 500')
      expect(row.get('.meter i').attributes('style')).toContain('width: 76%')
      expect(wrapper.get('[data-testid="platform-quota-3"]').attributes('style')).toContain('--pq-cols: 1')
      const reset = wrapper.get('[data-testid="platform-quota-reset-3"]')
      expect(reset.text()).toBe('2d 0h')
      expect(reset.attributes('title')).toMatch(/^2026-12-2[34] \d\d:\d\d$/)
      expect(wrapper.find('[data-testid="platform-quota-notoken-3"]').exists()).toBe(false)
      i18n.global.locale.value = 'zh-CN'
      await flushPromises()
      expect(wrapper.get('[data-testid="platform-quota-3-calls"]').text()).toBe('次数剩余 76%120 / 500')
      expect(wrapper.get('[data-testid="platform-quota-reset-3"]').text()).toBe('2天 0小时')
    })

    it('counts down in the two largest units, and says soon once it is due', async () => {
      const cases: [string, string][] = [
        ['2026-12-21T13:05:30Z', '3h 5m'],
        ['2026-12-21T10:42:00Z', '42m'],
        ['2026-12-21T10:00:30Z', 'any moment'],
        ['2026-12-21T09:00:00Z', 'any moment'],
      ]
      for (const [reset_at, text] of cases) {
        withQuota({ unit: 'calls', period: 'week', limit: 500, used: 1, no_token_requests: 0, reset_at })
        const { wrapper } = await mountPage([])
        expect(wrapper.get('[data-testid="platform-quota-reset-3"]').text()).toBe(text)
        wrapper.unmount()
      }
    })

    it('shows 0 / 0 for a default quota of 0 and keeps it available', async () => {
      withQuota({ unit: 'calls', period: 'month', limit: 0, used: 0, no_token_requests: 0, reset_at: '2027-01-01T00:00:00Z' })
      const { wrapper } = await mountPage([])
      const row = wrapper.get('[data-testid="platform-quota-3-calls"]')
      expect(row.text()).toBe('Calls0% left0 / 0')
      expect(row.classes()).toContain('full')
      expect(wrapper.get('[data-testid="platform-3"]').text()).toContain('Available')
    })

    it('draws a bar for each limited token kind, left to right, and none for unlimited ones', async () => {
      withQuota({
        unit: 'tokens',
        period: 'week',
        limit: null,
        used: 9,
        input_tokens: { limit: 100000, used: 2500 },
        output_tokens: { limit: -1, used: 40 },
        cache_tokens: { limit: 0, used: 0 },
        no_token_requests: 3,
        reset_at: '2026-12-23T10:00:00Z',
      })
      let { wrapper } = await mountPage([])
      const input = wrapper.get('[data-testid="platform-quota-3-input_tokens"]')
      expect(input.text()).toBe('Input97% left2.5k / 100k')
      expect(input.get('.pq-used').attributes('title')).toBe('2,500 / 100,000')
      expect(input.classes()).not.toContain('full')
      expect(wrapper.find('[data-testid="platform-quota-3-output_tokens"]').exists()).toBe(false)
      const cache = wrapper.get('[data-testid="platform-quota-3-cache_tokens"]')
      expect(cache.text()).toBe('Cache0% left0 / 0')
      expect(wrapper.get('[data-testid="platform-quota-3"]').attributes('style')).toContain('--pq-cols: 2')
      expect(cache.classes()).toContain('full')
      expect(wrapper.findAll('[data-testid="platform-quota-3"] .meter')).toHaveLength(2)
      expect(wrapper.findAll('[data-testid="platform-quota-3"] .pq-row').map((r) => r.attributes('data-testid'))).toEqual([
        'platform-quota-3-input_tokens',
        'platform-quota-3-cache_tokens',
      ])
      expect(wrapper.get('[data-testid="platform-quota-notoken-3"]').text()).toBe('3 requests had no token counts')
      i18n.global.locale.value = 'zh-CN'
      await flushPromises()
      expect(wrapper.get('[data-testid="platform-quota-3-input_tokens"]').text()).toBe('输入剩余 97%2.5k / 100k')
      wrapper.unmount()

      withQuota({ unit: 'calls', period: 'week', limit: 500, used: 12, no_token_requests: 3, reset_at: '2026-12-23T10:00:00Z' })
      ;({ wrapper } = await mountPage([]))
      expect(wrapper.find('[data-testid="platform-quota-notoken-3"]').exists()).toBe(false)
    })

    it('links to the usage page of this group', async () => {
      const { wrapper } = await mountPage([])
      expect(wrapper.get('[data-testid="usage-link"]').attributes('href')).toBe('/groups/12/usage')
    })
  })
})
