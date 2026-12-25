import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { enableAutoUnmount, flushPromises, mount } from '@vue/test-utils'
import { createPinia, setActivePinia } from 'pinia'
import { createMemoryHistory, createRouter } from 'vue-router'
import { i18n } from '../i18n'
import RootLLMUpstreamsPage from './RootLLMUpstreamsPage.vue'

const api = vi.hoisted(() => ({
  listLlmUpstreams: vi.fn(),
  createLlmUpstream: vi.fn(),
  getLlmUpstream: vi.fn(),
  updateLlmUpstream: vi.fn(),
  deleteLlmUpstream: vi.fn(),
  deleteLlmUpstreamKey: vi.fn(),
  createLlmUpstreamPreset: vi.fn(),
  updateLlmUpstreamPreset: vi.fn(),
  deleteLlmUpstreamPreset: vi.fn(),
  testLlmUpstream: vi.fn(),
  listLlmUpstreamTemplates: vi.fn(),
  createLlmUpstreamTemplate: vi.fn(),
  updateLlmUpstreamTemplate: vi.fn(),
  deleteLlmUpstreamTemplate: vi.fn(),
  testLlmUpstreamTemplate: vi.fn(),
  getLlmUpstreamSettings: vi.fn(),
  setLlmUpstreamSettings: vi.fn(),
  listLlmUpstreamGroupQuotas: vi.fn(),
  setLlmUpstreamGroupQuota: vi.fn(),
  deleteLlmUpstreamGroupQuota: vi.fn(),
  listAllGroups: vi.fn(),
  getMe: vi.fn(),
}))
vi.mock('../api/gen/sdk.gen', () => api)

type DialogOptions = { title: string; content: () => unknown; positiveText: string; onPositiveClick: () => unknown }
const dialogWarning = vi.hoisted(() => vi.fn())
const dialogError = vi.hoisted(() => vi.fn())
vi.mock('naive-ui', async (orig) => ({
  ...(await orig<typeof import('naive-ui')>()),
  useDialog: () => ({ warning: dialogWarning, error: dialogError }),
  useMessage: () => ({ success: vi.fn() }),
}))

const ROOT = { telegram_id: 999, display_name: 'Root' }
const STAMP = { created_by: ROOT, updated_by: ROOT, created_at: '2026-12-19T10:00:00Z', updated_at: '2026-12-19T10:05:00Z' }

const DEEPSEEK = {
  id: 3,
  name: 'DeepSeek',
  protocol: 'openai-compatible',
  base_url: 'https://api.deepseek.com',
  enabled: true,
  has_key: true,
  key_last4: '9f2c',
  allow_images: true,
  preset_count: 1,
  retry: { timeout_ms: null, max_retries: null, retry_backoff_ms: null } as Record<string, number | null>,
  effective: { timeout_ms: 30000, max_retries: 2, retry_backoff_ms: 1000 },
  limits: { max_concurrency: null, per_minute: null } as Record<string, number | null>,
  quota: { unit: null, period: null, limit: null, input_tokens: null, output_tokens: null, cache_tokens: null } as Record<string, string | number | null>,
  warnings: [] as string[],
  ...STAMP,
}
const JEV = { ...DEEPSEEK, id: 4, name: 'Jev', protocol: 'jev', base_url: 'https://api.typesafe.ai', has_key: false, key_last4: null, allow_images: false, preset_count: 0, enabled: false }
const PRESET = {
  id: 11,
  display_name: 'DeepSeek low',
  model_id: 'deepseek-chat',
  extra_params: '{"reasoning_effort":"low"}',
  created_at: STAMP.created_at,
  updated_at: STAMP.updated_at,
}
const TEMPLATE = { id: 2, name: 'DeepSeek BYOK', protocol: 'openai-compatible', base_url: 'https://api.deepseek.com', enabled: true, group_count: 3, ...STAMP }

const IDENTITY = { enabled: true, referer: 'https://github.com/madousho-ai/madoumaki', title: 'Madoumaki', default_referer: 'https://github.com/madousho-ai/madoumaki', default_title: 'Madoumaki' }

function settings(identity: Partial<typeof IDENTITY> = {}, over: Record<string, unknown> = {}) {
  return { group_llm_upstream_limit: 10, group_custom_base_url: false, group_proxy: '', program_identity: { ...IDENTITY, ...identity }, updated_by: null, updated_at: null, ...over }
}

function detail(c: typeof DEEPSEEK | typeof JEV, presets: unknown[] = []) {
  return { ...c, presets }
}

function res(data: unknown, status = 200) {
  return { data, response: new Response(null, { status }) }
}

function failed(status: number, reason?: string, errors: unknown[] = []) {
  const headers = reason ? { 'X-Madoumaki-Reason': reason } : undefined
  return { data: undefined, error: { status, errors }, response: new Response(null, { status, headers }) }
}

function testResult(over: Record<string, unknown> = {}) {
  return {
    result: 'ok',
    duration_ms: 182,
    upstream_status: 200,
    models: ['deepseek-chat', 'deepseek-reasoner'],
    timed_out: false,
    retry_after_seconds: 0,
    detail: null,
    ...over,
  }
}

async function mountPage() {
  const router = createRouter({ history: createMemoryHistory(), routes: [{ path: '/root/llm-upstreams', component: RootLLMUpstreamsPage }] })
  await router.push('/root/llm-upstreams')
  await router.isReady()
  const wrapper = mount(RootLLMUpstreamsPage, { global: { plugins: [router, i18n] } })
  await flushPromises()
  return wrapper
}

async function openLLMUpstream(wrapper: Awaited<ReturnType<typeof mountPage>>, id: number) {
  await wrapper.get(`[data-testid="llm-upstream-edit-${id}"]`).trigger('click')
  await flushPromises()
}

enableAutoUnmount(afterEach)

describe('RootLLMUpstreamsPage', () => {
  beforeEach(() => {
    setActivePinia(createPinia())
    i18n.global.locale.value = 'en'
    for (const fn of Object.values(api)) fn.mockReset()
    dialogWarning.mockReset()
    dialogError.mockReset()
    dialogWarning.mockReturnValue({})
    dialogError.mockReturnValue({})
    api.listLlmUpstreams.mockResolvedValue(res({ items: [DEEPSEEK, JEV] }))
    api.listLlmUpstreamTemplates.mockResolvedValue(res({ items: [TEMPLATE] }))
    api.getLlmUpstreamSettings.mockResolvedValue(res(settings()))
    api.listLlmUpstreamGroupQuotas.mockResolvedValue(res({ items: [] }))
    api.getLlmUpstream.mockImplementation(({ path }: { path: { llm_upstream_id: number } }) =>
      Promise.resolve(res(path.llm_upstream_id === 3 ? detail(DEEPSEEK, [PRESET]) : detail(JEV))),
    )
  })

  it('renders the platform LLM upstream and LLM upstream template lists', async () => {
    const wrapper = await mountPage()
    const deepseek = wrapper.get('[data-testid="llm-upstream-3"]').text()
    expect(deepseek).toContain('DeepSeek')
    expect(deepseek).toContain('OpenAI-compatible')
    expect(deepseek).toContain('••••9f2c')
    expect(deepseek).toContain('1')
    const jev = wrapper.get('[data-testid="llm-upstream-4"]')
    expect(jev.text()).toContain('No platform key')
    expect((wrapper.get('[data-testid="llm-upstream-toggle-4"]').element as HTMLInputElement).checked).toBe(false)

    const tpl = wrapper.get('[data-testid="template-2"]').text()
    expect(tpl).toContain('DeepSeek BYOK')
    expect(tpl).toContain('https://api.deepseek.com')
    expect(tpl).toContain('3')
    expect((wrapper.get('[data-testid="limit-input"]').element as HTMLInputElement).value).toBe('10')
  })

  it('marks the platform LLM upstreams that allow images', async () => {
    const wrapper = await mountPage()
    expect(wrapper.get('[data-testid="llm-upstream-images-3"]').text()).toBe('Allows images')
    expect(wrapper.find('[data-testid="llm-upstream-images-4"]').exists()).toBe(false)
  })

  it('has an allow images switch, off for a new platform LLM upstream, sent on create', async () => {
    api.createLlmUpstream.mockResolvedValue(res(detail({ ...JEV, id: 5, name: 'Vision', allow_images: true }), 201))
    const wrapper = await mountPage()
    await wrapper.get('[data-testid="llm-upstream-add"]').trigger('click')
    await flushPromises()
    const allow = wrapper.get('[data-testid="llm-upstream-allow-images"]')
    expect((allow.element as HTMLInputElement).checked).toBe(false)
    expect(wrapper.get('[data-testid="llm-upstream-form"]').text()).toContain('If it doesn’t, turning this on makes decision nodes fail.')
    await wrapper.get('[data-testid="llm-upstream-name"]').setValue('Vision')
    await wrapper.get('[data-testid="llm-upstream-base-url"]').setValue('https://api.typesafe.ai')
    await allow.setValue(true)
    await wrapper.get('[data-testid="llm-upstream-form"]').trigger('submit')
    await flushPromises()
    expect(api.createLlmUpstream).toHaveBeenCalledWith({
      body: { name: 'Vision', protocol: 'openai-compatible', base_url: 'https://api.typesafe.ai', allow_images: true },
    })
    expect(wrapper.get('[data-testid="llm-upstream-images-5"]').text()).toBe('Allows images')
  })

  it('sends only allow_images when the switch is the one change', async () => {
    api.updateLlmUpstream.mockResolvedValue(res(detail({ ...DEEPSEEK, allow_images: false }, [PRESET])))
    const wrapper = await mountPage()
    await openLLMUpstream(wrapper, 3)
    const allow = wrapper.get('[data-testid="llm-upstream-allow-images"]')
    expect((allow.element as HTMLInputElement).checked).toBe(true)
    expect(wrapper.find('[data-testid="unsaved"]').exists()).toBe(false)
    await allow.setValue(false)
    expect(wrapper.find('[data-testid="unsaved"]').exists()).toBe(true)
    await wrapper.get('[data-testid="llm-upstream-form"]').trigger('submit')
    await flushPromises()
    expect(api.updateLlmUpstream).toHaveBeenCalledWith({ path: { llm_upstream_id: 3 }, body: { allow_images: false } })
    expect(wrapper.find('[data-testid="llm-upstream-images-3"]').exists()).toBe(false)
  })

  it('disables test connection while the form has unsaved changes', async () => {
    const wrapper = await mountPage()
    await openLLMUpstream(wrapper, 3)
    const test = () => wrapper.get('[data-testid="test"]')
    expect(test().attributes('disabled')).toBeUndefined()

    await wrapper.get('[data-testid="llm-upstream-name"]').setValue('DeepSeek 2')
    expect(test().attributes('disabled')).toBeDefined()
    expect(wrapper.get('[data-testid="test-dirty"]').text()).toContain('Save before testing')

    await wrapper.get('[data-testid="llm-upstream-name"]').setValue('DeepSeek')
    expect(test().attributes('disabled')).toBeUndefined()

    api.testLlmUpstream.mockResolvedValue(res(testResult()))
    await test().trigger('click')
    await flushPromises()
    expect(api.testLlmUpstream).toHaveBeenCalledWith({ path: { llm_upstream_id: 3 } })
    expect(wrapper.get('[data-testid="test-headline"]').text()).toBe('Connected')
    expect(wrapper.find('[data-testid="create-presets"]').exists()).toBe(false)
  })

  it('fetches models next to the presets and creates presets from the picked ones', async () => {
    const wrapper = await mountPage()
    await openLLMUpstream(wrapper, 3)
    const fetchButton = () => wrapper.get('[data-testid="preset-fetch"]')
    await wrapper.get('[data-testid="llm-upstream-name"]').setValue('DeepSeek 2')
    expect(fetchButton().attributes('disabled')).toBeDefined()
    await wrapper.get('[data-testid="llm-upstream-name"]').setValue('DeepSeek')

    api.testLlmUpstream.mockResolvedValue(res(testResult()))
    api.createLlmUpstreamPreset.mockImplementation(({ body }: { body: { model_id: string } }) => Promise.resolve(res({ ...PRESET, id: 20, ...body }, 201)))
    await fetchButton().trigger('click')
    await flushPromises()
    expect(api.testLlmUpstream).toHaveBeenCalledWith({ path: { llm_upstream_id: 3 } })

    await wrapper.get('[data-testid="pick-deepseek-chat"]').setValue(true)
    await wrapper.get('[data-testid="pick-deepseek-reasoner"]').setValue(true)
    await wrapper.get('[data-testid="create-presets"]').trigger('click')
    await flushPromises()
    expect(api.createLlmUpstreamPreset).toHaveBeenCalledTimes(2)
    expect(api.createLlmUpstreamPreset).toHaveBeenCalledWith({ path: { llm_upstream_id: 3 }, body: { display_name: 'deepseek-chat', model_id: 'deepseek-chat' } })
    expect(api.createLlmUpstreamPreset).toHaveBeenCalledWith({
      path: { llm_upstream_id: 3 },
      body: { display_name: 'deepseek-reasoner', model_id: 'deepseek-reasoner' },
    })
    expect(wrapper.find('[data-testid="preset-fetched"]').exists()).toBe(false)
    expect(wrapper.get('[data-testid="pick-notice"]').text()).toContain('Created 2')
  })

  it('narrows the fetched models with a search box and selects only the ones found', async () => {
    api.testLlmUpstream.mockResolvedValue(res(testResult({ models: ['openai/gpt-5', 'anthropic/claude-opus', 'openai/gpt-5-mini', 'google/gemini'] })))
    api.createLlmUpstreamPreset.mockImplementation(({ body }: { body: { model_id: string } }) => Promise.resolve(res({ ...PRESET, id: 20, ...body }, 201)))
    const wrapper = await mountPage()
    await openLLMUpstream(wrapper, 3)
    await wrapper.get('[data-testid="preset-fetch"]').trigger('click')
    await flushPromises()
    expect(wrapper.get('[data-testid="pick-count"]').text()).toBe('4 / 4')

    await wrapper.get('[data-testid="pick-search"]').setValue('OPENAI gpt')
    expect(wrapper.find('[data-testid="pick-google/gemini"]').exists()).toBe(false)
    expect(wrapper.get('[data-testid="pick-count"]').text()).toBe('2 / 4')
    expect(wrapper.get('[data-testid="pick-all"]').text()).toBe('Select all found')
    await wrapper.get('[data-testid="pick-all"]').trigger('click')

    await wrapper.get('[data-testid="pick-search"]').setValue('nothing-like-this')
    expect(wrapper.get('[data-testid="pick-no-match"]').text()).toContain('No model matches')
    await wrapper.get('[data-testid="pick-search"]').setValue('')
    expect(wrapper.get('[data-testid="create-presets"]').text()).toBe('Create model presets (2)')
    await wrapper.get('[data-testid="create-presets"]').trigger('click')
    await flushPromises()
    expect(api.createLlmUpstreamPreset.mock.calls.map(([a]) => a.body.model_id)).toEqual(['openai/gpt-5', 'openai/gpt-5-mini'])
  })

  it('reuses the models of a test that just succeeded when fetching hits the cooldown', async () => {
    const wrapper = await mountPage()
    await openLLMUpstream(wrapper, 3)
    api.testLlmUpstream.mockResolvedValueOnce(res(testResult()))
    await wrapper.get('[data-testid="test"]').trigger('click')
    await flushPromises()
    api.testLlmUpstream.mockResolvedValueOnce(res(testResult({ result: 'cooldown', retry_after_seconds: 4, duration_ms: null, upstream_status: null, models: null })))
    await wrapper.get('[data-testid="preset-fetch"]').trigger('click')
    await flushPromises()
    expect(wrapper.find('[data-testid="pick-deepseek-chat"]').exists()).toBe(true)
  })

  it('shows each test result, telling a timeout from an unreachable address', async () => {
    const wrapper = await mountPage()
    await openLLMUpstream(wrapper, 3)
    const cases: [Record<string, unknown>, string][] = [
      [{ result: 'timeout_network', timed_out: true, duration_ms: null, upstream_status: null, models: null }, 'Timed out'],
      [{ result: 'timeout_network', timed_out: false, duration_ms: null, upstream_status: null, models: null }, 'Address unreachable'],
      [{ result: 'cooldown', retry_after_seconds: 4, duration_ms: null, upstream_status: null, models: null }, 'Try again shortly'],
      [{ result: 'no_model_list', upstream_status: 404, models: null }, 'This service does not list models'],
    ]
    for (const [over, headline] of cases) {
      api.testLlmUpstream.mockResolvedValueOnce(res(testResult(over)))
      await wrapper.get('[data-testid="test"]').trigger('click')
      await flushPromises()
      expect(wrapper.get('[data-testid="test-headline"]').text()).toBe(headline)
    }
    expect(wrapper.get('[data-testid="test-result"]').text()).toContain('check the base URL')
  })

  it('asks before clearing the platform key and resends with confirm_clear_key', async () => {
    const wrapper = await mountPage()
    await openLLMUpstream(wrapper, 3)
    api.updateLlmUpstream.mockResolvedValueOnce(failed(409, 'key_will_be_cleared'))
    await wrapper.get('[data-testid="llm-upstream-base-url"]').setValue('https://api.other.example')
    await wrapper.get('[data-testid="llm-upstream-form"]').trigger('submit')
    await flushPromises()

    expect(api.updateLlmUpstream).toHaveBeenCalledWith({ path: { llm_upstream_id: 3 }, body: { base_url: 'https://api.other.example' } })
    expect(dialogWarning).toHaveBeenCalledTimes(1)
    const opts = dialogWarning.mock.calls[0][0] as DialogOptions
    expect(opts.title).toBe('Changing the host clears the platform key')
    const body = mount({ render: opts.content as () => never })
    expect(body.text()).toContain('different host')
    body.unmount()

    api.updateLlmUpstream.mockResolvedValueOnce(
      res(detail({ ...DEEPSEEK, base_url: 'https://api.other.example', has_key: false, key_last4: null }, [PRESET])),
    )
    await opts.onPositiveClick()
    await flushPromises()
    expect(api.updateLlmUpstream).toHaveBeenLastCalledWith({
      path: { llm_upstream_id: 3 },
      body: { base_url: 'https://api.other.example', confirm_clear_key: true },
    })
    expect(wrapper.get('[data-testid="llm-upstream-3"]').text()).toContain('No platform key')
  })

  it('submits extra_params exactly as typed', async () => {
    const raw = '{ "seed": 12345678901234567890,\n  "temperature": 0 }'
    api.createLlmUpstreamPreset.mockResolvedValue(res({ ...PRESET, id: 12 }, 201))
    const wrapper = await mountPage()
    await openLLMUpstream(wrapper, 3)
    await wrapper.get('[data-testid="preset-add"]').trigger('click')
    await wrapper.get('[data-testid="preset-display-name"]').setValue('Seeded')
    await wrapper.get('[data-testid="preset-model-id"]').setValue('deepseek-chat')
    await wrapper.get('[data-testid="preset-extra"]').setValue(raw)
    expect(wrapper.get('[data-testid="extra-hint"]').text()).toContain('A JSON object')
    await wrapper.get('[data-testid="preset-form"]').trigger('submit')
    await flushPromises()
    expect(api.createLlmUpstreamPreset).toHaveBeenCalledWith({
      path: { llm_upstream_id: 3 },
      body: { display_name: 'Seeded', model_id: 'deepseek-chat', extra_params: raw },
    })
  })

  it('shows field errors from the server by code', async () => {
    api.createLlmUpstreamPreset.mockResolvedValue(
      failed(422, 'invalid_input', [{ location: 'body.extra_params.model', message: 'protected_field' }]),
    )
    const wrapper = await mountPage()
    await openLLMUpstream(wrapper, 3)
    await wrapper.get('[data-testid="preset-add"]').trigger('click')
    await wrapper.get('[data-testid="preset-display-name"]').setValue('X')
    await wrapper.get('[data-testid="preset-model-id"]').setValue('x')
    await wrapper.get('[data-testid="preset-extra"]').setValue('{"model":"x"}')
    await wrapper.get('[data-testid="preset-form"]').trigger('submit')
    await flushPromises()
    const text = wrapper.get('[data-testid="preset-form"]').text()
    expect(text).toContain('Some input is invalid')
    expect(text).toContain('model is a protected field')
  })

  it('has no extra request parameters field on jev LLM upstreams', async () => {
    api.createLlmUpstreamPreset.mockResolvedValue(res({ ...PRESET, id: 13, extra_params: '{}' }, 201))
    const wrapper = await mountPage()
    await openLLMUpstream(wrapper, 4)
    await wrapper.get('[data-testid="preset-add"]').trigger('click')
    expect(wrapper.find('[data-testid="preset-extra-field"]').exists()).toBe(false)
    expect(wrapper.find('[data-testid="preset-extra"]').exists()).toBe(false)
    await wrapper.get('[data-testid="preset-display-name"]').setValue('Jev default')
    await wrapper.get('[data-testid="preset-model-id"]').setValue('jev-1')
    await wrapper.get('[data-testid="preset-form"]').trigger('submit')
    await flushPromises()
    expect(api.createLlmUpstreamPreset).toHaveBeenCalledWith({ path: { llm_upstream_id: 4 }, body: { display_name: 'Jev default', model_id: 'jev-1' } })
  })

  it('offers all five protocols in a dropdown, grouped by kind, with OpenRouter examples', async () => {
    api.createLlmUpstream.mockResolvedValue(res(detail({ ...JEV, id: 5, name: 'OR', protocol: 'openrouter-llm', base_url: 'https://openrouter.ai/api/v1' }), 201))
    const wrapper = await mountPage()
    await wrapper.get('[data-testid="llm-upstream-add"]').trigger('click')
    await flushPromises()
    const select = wrapper.get('[data-testid="llm-upstream-protocol-select"]')
    const groups = select.findAll('optgroup')
    expect(groups.map((g) => g.attributes('label'))).toEqual(['LLM protocols', 'Decision protocols (answers with probabilities)'])
    expect(groups.map((g) => g.findAll('option').map((o) => o.text()))).toEqual([
      ['OpenAI-compatible', 'Anthropic-compatible', 'OpenRouter'],
      ['JEV/Decision', 'OpenRouter Decisions'],
    ])
    expect(select.findAll('option').map((o) => o.attributes('value')).sort()).toEqual(
      ['anthropic-compatible', 'jev', 'openai-compatible', 'openrouter-decisions', 'openrouter-llm'],
    )
    await select.setValue('openrouter-llm')
    expect(wrapper.get('[data-testid="llm-upstream-base-url"]').attributes('placeholder')).toBe('https://openrouter.ai/api/v1')
    await wrapper.get('[data-testid="llm-upstream-name"]').setValue('OR')
    await wrapper.get('[data-testid="llm-upstream-base-url"]').setValue('https://openrouter.ai/api/v1')
    await wrapper.get('[data-testid="llm-upstream-form"]').trigger('submit')
    await flushPromises()
    expect(api.createLlmUpstream).toHaveBeenCalledWith({
      body: { name: 'OR', protocol: 'openrouter-llm', base_url: 'https://openrouter.ai/api/v1', allow_images: false },
    })
    expect(wrapper.get('[data-testid="llm-upstream-5"]').text()).toContain('OpenRouter')
  })

  it('warns that images on OpenRouter Decisions only work for some models', async () => {
    const wrapper = await mountPage()
    await wrapper.get('[data-testid="llm-upstream-add"]').trigger('click')
    await flushPromises()
    expect(wrapper.find('[data-testid="allow-images-caveat"]').exists()).toBe(false)
    await wrapper.get('[data-testid="llm-upstream-protocol-select"]').setValue('openrouter-decisions')
    expect(wrapper.get('[data-testid="allow-images-caveat"]').text()).toContain('only models like TypeSafe jev accept images')
    await wrapper.get('[data-testid="llm-upstream-protocol-select"]').setValue('jev')
    expect(wrapper.find('[data-testid="allow-images-caveat"]').exists()).toBe(false)
  })

  it('treats OpenRouter Decisions presets like jev: no extra request parameters', async () => {
    const ORD = { ...JEV, id: 6, name: 'ORD', protocol: 'openrouter-decisions', base_url: 'https://openrouter.ai/api/v1' }
    const ORL = { ...JEV, id: 7, name: 'ORL', protocol: 'openrouter-llm', base_url: 'https://openrouter.ai/api/v1' }
    api.listLlmUpstreams.mockResolvedValue(res({ items: [ORD, ORL] }))
    api.getLlmUpstream.mockImplementation(({ path }: { path: { llm_upstream_id: number } }) => Promise.resolve(res(detail(path.llm_upstream_id === 6 ? ORD : ORL))))
    const wrapper = await mountPage()
    await openLLMUpstream(wrapper, 6)
    await wrapper.get('[data-testid="preset-add"]').trigger('click')
    expect(wrapper.find('[data-testid="preset-extra-field"]').exists()).toBe(false)
    expect(wrapper.get('[data-testid="jev-note"]').text()).toBe('LLM upstreams with a decision protocol have no extra request parameters.')

    await openLLMUpstream(wrapper, 7)
    await wrapper.get('[data-testid="preset-add"]').trigger('click')
    expect(wrapper.find('[data-testid="preset-extra-field"]').exists()).toBe(true)
    expect(wrapper.get('[data-testid="preset-extra-field"]').text()).toContain('{"temperature": 0}')
  })

  it('puts an enable switch back when saving it fails', async () => {
    api.updateLlmUpstream.mockResolvedValue(failed(500))
    api.updateLlmUpstreamTemplate.mockResolvedValue(failed(500))
    const wrapper = await mountPage()
    await wrapper.get('[data-testid="llm-upstream-toggle-3"]').setValue(false)
    await flushPromises()
    expect((wrapper.get('[data-testid="llm-upstream-toggle-3"]').element as HTMLInputElement).checked).toBe(true)
    expect(wrapper.find('[data-testid="llm-upstreams-notice"]').exists()).toBe(true)
    await wrapper.get('[data-testid="template-toggle-2"]').setValue(false)
    await flushPromises()
    expect((wrapper.get('[data-testid="template-toggle-2"]').element as HTMLInputElement).checked).toBe(true)
  })

  it('marks the row being edited', async () => {
    const wrapper = await mountPage()
    await openLLMUpstream(wrapper, 3)
    expect(wrapper.get('[data-testid="llm-upstream-3"]').classes()).toContain('is-selected')
    await wrapper.get('[data-testid="template-edit-2"]').trigger('click')
    expect(wrapper.get('[data-testid="template-2"]').classes()).toContain('is-selected')
  })

  it('asks before switching to another platform LLM upstream with unsaved changes', async () => {
    const wrapper = await mountPage()
    await openLLMUpstream(wrapper, 3)
    await wrapper.get('[data-testid="llm-upstream-name"]').setValue('Changed')
    await openLLMUpstream(wrapper, 4)
    expect(dialogWarning).toHaveBeenCalledTimes(1)
    expect((wrapper.get('[data-testid="llm-upstream-name"]').element as HTMLInputElement).value).toBe('Changed')
    dialogWarning.mock.calls[0][0].onPositiveClick()
    await flushPromises()
    expect((wrapper.get('[data-testid="llm-upstream-name"]').element as HTMLInputElement).value).toBe('Jev')
  })

  it('counts a half-filled preset form as unsaved changes', async () => {
    const wrapper = await mountPage()
    await openLLMUpstream(wrapper, 3)
    await wrapper.get('[data-testid="preset-add"]').trigger('click')
    await openLLMUpstream(wrapper, 4)
    expect(dialogWarning).not.toHaveBeenCalled()
    await openLLMUpstream(wrapper, 3)
    await wrapper.get('[data-testid="preset-add"]').trigger('click')
    await wrapper.get('[data-testid="preset-display-name"]').setValue('Half')
    await wrapper.get('[data-testid="editor-close"]').trigger('click')
    expect(dialogWarning).toHaveBeenCalledTimes(1)
    dialogWarning.mock.calls[0][0].onNegativeClick()
    await flushPromises()
    expect((wrapper.get('[data-testid="preset-display-name"]').element as HTMLInputElement).value).toBe('Half')
    await openLLMUpstream(wrapper, 4)
    expect(dialogWarning).toHaveBeenCalledTimes(2)
  })

  it('asks before closing or adding over unsaved changes, and stays when told to', async () => {
    const wrapper = await mountPage()
    await openLLMUpstream(wrapper, 3)
    await wrapper.get('[data-testid="llm-upstream-name"]').setValue('Changed')
    await wrapper.get('[data-testid="editor-close"]').trigger('click')
    dialogWarning.mock.calls[0][0].onNegativeClick()
    await flushPromises()
    expect(wrapper.find('[data-testid="llm-upstream-editor"]').exists()).toBe(true)
    await wrapper.get('[data-testid="llm-upstream-add"]').trigger('click')
    expect(dialogWarning).toHaveBeenCalledTimes(2)
    await wrapper.get('[data-testid="discard"]').trigger('click')
    await wrapper.get('[data-testid="editor-close"]').trigger('click')
    await flushPromises()
    expect(dialogWarning).toHaveBeenCalledTimes(2)
    expect(wrapper.find('[data-testid="llm-upstream-editor"]').exists()).toBe(false)
  })

  it('asks before switching templates with unsaved changes', async () => {
    const wrapper = await mountPage()
    await wrapper.get('[data-testid="template-edit-2"]').trigger('click')
    await wrapper.get('[data-testid="template-name"]').setValue('Changed')
    await wrapper.get('[data-testid="template-close"]').trigger('click')
    expect(dialogWarning).toHaveBeenCalledTimes(1)
    expect(wrapper.find('[data-testid="template-editor"]').exists()).toBe(true)
  })

  it('shows the LLM upstream picked last when an earlier one loads late', async () => {
    let late: (v: unknown) => void = () => {}
    api.getLlmUpstream.mockImplementationOnce(() => new Promise((r) => (late = r)))
    const wrapper = await mountPage()
    await openLLMUpstream(wrapper, 3)
    await openLLMUpstream(wrapper, 4)
    late(res(detail(DEEPSEEK, [PRESET])))
    await flushPromises()
    expect((wrapper.get('[data-testid="llm-upstream-name"]').element as HTMLInputElement).value).toBe('Jev')
  })

  it('drops a load error when moving on to a new platform LLM upstream', async () => {
    api.getLlmUpstream.mockResolvedValueOnce(failed(500))
    const wrapper = await mountPage()
    await openLLMUpstream(wrapper, 3)
    expect(wrapper.find('[data-testid="editor-load-error"]').exists()).toBe(true)
    await wrapper.get('[data-testid="llm-upstream-add"]').trigger('click')
    await flushPromises()
    expect(wrapper.find('[data-testid="editor-load-error"]').exists()).toBe(false)
  })

  it('moves focus into the editor and back to the edit button on close', async () => {
    const router = createRouter({ history: createMemoryHistory(), routes: [{ path: '/root/llm-upstreams', component: RootLLMUpstreamsPage }] })
    await router.push('/root/llm-upstreams')
    const wrapper = mount(RootLLMUpstreamsPage, { global: { plugins: [router, i18n] }, attachTo: document.body })
    await flushPromises()
    const edit = wrapper.get('[data-testid="llm-upstream-edit-3"]')
    ;(edit.element as HTMLElement).focus()
    await edit.trigger('click')
    await flushPromises()
    expect(document.activeElement?.closest('[data-testid="llm-upstream-editor"]')).not.toBeNull()
    await wrapper.get('[data-testid="editor-close"]').trigger('click')
    await flushPromises()
    expect(document.activeElement).toBe(wrapper.get('[data-testid="llm-upstream-edit-3"]').element)
  })

  it('checks the required fields of a new platform LLM upstream before sending', async () => {
    const wrapper = await mountPage()
    await wrapper.get('[data-testid="llm-upstream-add"]').trigger('click')
    await flushPromises()
    await wrapper.get('[data-testid="llm-upstream-form"]').trigger('submit')
    await flushPromises()
    expect(api.createLlmUpstream).not.toHaveBeenCalled()
    expect(wrapper.get('[data-testid="llm-upstream-name-error"]').text()).toBe('Required')
    expect(wrapper.get('[data-testid="llm-upstream-base-url-error"]').text()).toBe('Required')
    expect(wrapper.get('[data-testid="llm-upstream-name"]').attributes('aria-required')).toBe('true')
  })

  it('checks the required fields of a new template and a new preset before sending', async () => {
    const wrapper = await mountPage()
    await wrapper.get('[data-testid="template-add"]').trigger('click')
    await wrapper.get('[data-testid="template-form"]').trigger('submit')
    await flushPromises()
    expect(api.createLlmUpstreamTemplate).not.toHaveBeenCalled()
    expect(wrapper.get('[data-testid="template-name-error"]').text()).toBe('Required')
    expect(wrapper.get('[data-testid="template-base-url-error"]').text()).toBe('Required')

    await openLLMUpstream(wrapper, 3)
    await wrapper.get('[data-testid="preset-add"]').trigger('click')
    await wrapper.get('[data-testid="preset-form"]').trigger('submit')
    await flushPromises()
    expect(api.createLlmUpstreamPreset).not.toHaveBeenCalled()
    expect(wrapper.get('[data-testid="preset-display-name-error"]').text()).toBe('Required')
    expect(wrapper.get('[data-testid="preset-model-id-error"]').text()).toBe('Required')
  })

  it('says why picked models were not created, in the reader’s language', async () => {
    api.testLlmUpstream.mockResolvedValue(res(testResult()))
    api.createLlmUpstreamPreset.mockResolvedValue(failed(409, 'duplicate'))
    const wrapper = await mountPage()
    await openLLMUpstream(wrapper, 3)
    await wrapper.get('[data-testid="preset-fetch"]').trigger('click')
    await flushPromises()
    await wrapper.get('[data-testid="pick-deepseek-chat"]').setValue(true)
    await wrapper.get('[data-testid="pick-deepseek-reasoner"]').setValue(true)
    await wrapper.get('[data-testid="create-presets"]').trigger('click')
    await flushPromises()
    const text = wrapper.get('[data-testid="pick-notice"]').text()
    expect(text).not.toContain('（')
    expect(text).not.toContain('、')
    expect(text).toMatch(/deepseek-chat \(.+\) and deepseek-reasoner \(.+\)/)
  })

  it('deletes a platform LLM upstream after confirming and closes its editor', async () => {
    api.deleteLlmUpstream.mockResolvedValue({ data: undefined, response: new Response(null, { status: 204 }) })
    const wrapper = await mountPage()
    await openLLMUpstream(wrapper, 4)
    api.listLlmUpstreams.mockResolvedValue(res({ items: [DEEPSEEK] }))
    await wrapper.get('[data-testid="llm-upstream-delete-4"]').trigger('click')
    expect(api.deleteLlmUpstream).not.toHaveBeenCalled()
    const opts = dialogError.mock.calls[0][0] as DialogOptions
    await opts.onPositiveClick()
    await flushPromises()
    expect(api.deleteLlmUpstream).toHaveBeenCalledWith({ path: { llm_upstream_id: 4 } })
    expect(wrapper.find('[data-testid="llm-upstream-4"]').exists()).toBe(false)
    expect(wrapper.find('[data-testid="llm-upstream-name"]').exists()).toBe(false)
  })

  it('tells Root a LLM upstream template in use can only be disabled', async () => {
    api.deleteLlmUpstreamTemplate.mockResolvedValue(failed(409, 'template_in_use'))
    const wrapper = await mountPage()
    await wrapper.get('[data-testid="template-delete-2"]').trigger('click')
    const opts = dialogError.mock.calls[0][0] as DialogOptions
    await opts.onPositiveClick()
    await flushPromises()
    expect(wrapper.get('[data-testid="templates-notice"]').text()).toContain('Disable it instead')
  })

  it('shows not found when the API answers 404', async () => {
    api.listLlmUpstreams.mockResolvedValue(failed(404))
    api.listLlmUpstreamTemplates.mockResolvedValue(failed(404))
    api.getLlmUpstreamSettings.mockResolvedValue(failed(404))
    const wrapper = await mountPage()
    expect(wrapper.get('[data-testid="not-found"]').text()).toContain('Not found')
    expect(wrapper.find('[data-testid="llm-upstreams-panel"]').exists()).toBe(false)
  })
  describe('group BYOK upstream settings', () => {
    const input = (wrapper: Awaited<ReturnType<typeof mountPage>>, id: string) => wrapper.get(`[data-testid="${id}"]`).element as HTMLInputElement
    const submit = (wrapper: Awaited<ReturnType<typeof mountPage>>) => wrapper.get('[data-testid="byok-panel"] form').trigger('submit')

    it('puts the limit, the own base URL switch and the proxy in one panel', async () => {
      const wrapper = await mountPage()
      const panel = wrapper.get('[data-testid="byok-panel"]')
      expect(panel.get('h2').text()).toBe('Group BYOK upstream settings')
      expect(panel.findAll('.item').map((i) => i.attributes('data-testid'))).toEqual(['byok-limit', 'byok-custom', 'byok-proxy'])
      expect(input(wrapper, 'limit-input').value).toBe('10')
      expect(input(wrapper, 'custom-base-url').checked).toBe(false)
      expect(input(wrapper, 'proxy-input').value).toBe('')
      expect(wrapper.get('[data-testid="proxy-none"]').text()).toBe('Empty: no proxy')
      expect(panel.text()).toContain('send requests to any address')
      expect(panel.text()).toContain('Platform LLM upstreams never use it')
      expect(wrapper.get('[data-testid="byok-save"]').attributes('disabled')).toBeDefined()
      i18n.global.locale.value = 'zh-CN'
      await flushPromises()
      expect(panel.get('h2').text()).toBe('群 BYOK 上游设置')
    })

    it('sends only the fields that changed', async () => {
      api.setLlmUpstreamSettings.mockResolvedValue(res(settings({}, { group_custom_base_url: true, group_proxy: 'socks5://user:xxxxx@127.0.0.1:1080' })))
      const wrapper = await mountPage()
      await wrapper.get('[data-testid="custom-base-url"]').setValue(true)
      await wrapper.get('[data-testid="proxy-input"]').setValue('  socks5://user:pass@127.0.0.1:1080 ')
      expect(wrapper.find('[data-testid="custom-base-url-off"]').exists()).toBe(false)
      await submit(wrapper)
      await flushPromises()
      expect(api.setLlmUpstreamSettings).toHaveBeenCalledWith({ body: { group_custom_base_url: true, group_proxy: 'socks5://user:pass@127.0.0.1:1080' } })
      expect(input(wrapper, 'proxy-input').value).toBe('socks5://user:xxxxx@127.0.0.1:1080')
      expect(wrapper.get('[data-testid="proxy-password"]').text()).toContain('shown as xxxxx')
      expect(wrapper.get('[data-testid="byok-save"]').attributes('disabled')).toBeDefined()
    })

    it('keeps the redacted proxy out of the request when only the limit changes', async () => {
      api.getLlmUpstreamSettings.mockResolvedValue(res(settings({}, { group_proxy: 'socks5h://u:xxxxx@proxy.example.com:1080' })))
      api.setLlmUpstreamSettings.mockResolvedValue(res(settings({}, { group_llm_upstream_limit: 20, group_proxy: 'socks5h://u:xxxxx@proxy.example.com:1080' })))
      const wrapper = await mountPage()
      await wrapper.get('[data-testid="limit-input"]').setValue('20')
      await submit(wrapper)
      await flushPromises()
      expect(api.setLlmUpstreamSettings).toHaveBeenCalledWith({ body: { group_llm_upstream_limit: 20 } })
    })

    it('warns before turning the own base URL switch off, and clears the proxy with an empty string', async () => {
      api.getLlmUpstreamSettings.mockResolvedValue(res(settings({}, { group_custom_base_url: true, group_proxy: 'http://127.0.0.1:7890' })))
      api.setLlmUpstreamSettings.mockResolvedValue(res(settings()))
      const wrapper = await mountPage()
      await wrapper.get('[data-testid="custom-base-url"]').setValue(false)
      expect(wrapper.get('[data-testid="custom-base-url-off"]').text()).toContain('become unavailable at once')
      await wrapper.get('[data-testid="proxy-input"]').setValue('')
      await submit(wrapper)
      await flushPromises()
      expect(api.setLlmUpstreamSettings).toHaveBeenCalledWith({ body: { group_custom_base_url: false, group_proxy: '' } })
      expect(wrapper.find('[data-testid="custom-base-url-off"]').exists()).toBe(false)
    })

    it('checks the proxy scheme before sending, and shows the error the server gives', async () => {
      const wrapper = await mountPage()
      await wrapper.get('[data-testid="proxy-input"]').setValue('ftp://127.0.0.1:21')
      await submit(wrapper)
      await flushPromises()
      expect(api.setLlmUpstreamSettings).not.toHaveBeenCalled()
      expect(wrapper.get('[data-testid="proxy-error"]').text()).toContain('start with http://, https://, socks5:// or socks5h://')

      api.setLlmUpstreamSettings.mockResolvedValue(failed(422, 'invalid_input', [{ location: 'body.group_proxy', message: 'too_long' }]))
      await wrapper.get('[data-testid="proxy-input"]').setValue(`socks5://${'a'.repeat(600)}:1080`)
      await submit(wrapper)
      await flushPromises()
      expect(wrapper.get('[data-testid="proxy-error"]').text()).toBe('Too long: at most 512 characters')
      expect(wrapper.find('[data-testid="byok-error"]').exists()).toBe(false)
    })

    it('fills the proxy from an example', async () => {
      const wrapper = await mountPage()
      await wrapper.get('[data-testid="byok-proxy"] .rg-example').trigger('click')
      expect(input(wrapper, 'proxy-input').value).toBe('socks5://127.0.0.1:1080')
      expect(wrapper.get('[data-testid="byok-save"]').attributes('disabled')).toBeUndefined()
    })
  })

  describe('program identity', () => {
    it('shows the saved identity with its defaults and the headers it sends', async () => {
      api.getLlmUpstreamSettings.mockResolvedValue(res(settings({ referer: 'https://bot.example.com', title: 'My Bot' })))
      const wrapper = await mountPage()
      expect((wrapper.get('[data-testid="identity-enabled"]').element as HTMLInputElement).checked).toBe(true)
      expect((wrapper.get('[data-testid="identity-referer"]').element as HTMLInputElement).value).toBe('https://bot.example.com')
      expect((wrapper.get('[data-testid="identity-title"]').element as HTMLInputElement).value).toBe('My Bot')
      expect(wrapper.get('[data-testid="identity-panel"]').text()).toContain('Affects the User-Agent of every LLM upstream')
      expect(wrapper.get('[data-testid="identity-panel"]').text()).toContain('Leave empty for the default https://github.com/madousho-ai/madoumaki')
      const preview = wrapper.get('[data-testid="identity-preview"]').text()
      expect(preview).toContain('HTTP-Referer: https://bot.example.com')
      expect(preview).toContain('X-OpenRouter-Title: My Bot')
      expect(preview).toContain('User-Agent: madoumaki/')
      expect(wrapper.get('[data-testid="identity-save"]').attributes('disabled')).toBeDefined()
    })

    it('turns the identity off and sends only that, keeping the saved address and name', async () => {
      api.setLlmUpstreamSettings.mockResolvedValue(res(settings({ enabled: false })))
      const wrapper = await mountPage()
      await wrapper.get('[data-testid="identity-enabled"]').setValue(false)
      expect(wrapper.get('[data-testid="identity-preview-off"]').text()).toBe('No program identity and no User-Agent.')
      expect(wrapper.get('[data-testid="identity-referer"]').attributes('disabled')).toBeDefined()
      await wrapper.get('[data-testid="identity-panel"] form').trigger('submit')
      await flushPromises()
      expect(api.setLlmUpstreamSettings).toHaveBeenCalledWith({
        body: { program_identity: { enabled: false, referer: 'https://github.com/madousho-ai/madoumaki', title: 'Madoumaki' } },
      })
      expect((wrapper.get('[data-testid="identity-enabled"]').element as HTMLInputElement).checked).toBe(false)
      expect(wrapper.get('[data-testid="identity-save"]').attributes('disabled')).toBeDefined()
    })

    it('restores each field to its default', async () => {
      api.getLlmUpstreamSettings.mockResolvedValue(res(settings({ referer: 'https://bot.example.com', title: 'My Bot' })))
      api.setLlmUpstreamSettings.mockResolvedValue(res(settings()))
      const wrapper = await mountPage()
      await wrapper.get('[data-testid="identity-referer-restore"]').trigger('click')
      expect((wrapper.get('[data-testid="identity-referer"]').element as HTMLInputElement).value).toBe('https://github.com/madousho-ai/madoumaki')
      expect(wrapper.get('[data-testid="identity-referer-restore"]').attributes('disabled')).toBeDefined()
      await wrapper.get('[data-testid="identity-title"]').setValue('')
      expect(wrapper.get('[data-testid="identity-preview"]').text()).toContain('X-OpenRouter-Title: Madoumaki')
      expect(wrapper.get('[data-testid="identity-title-restore"]').attributes('disabled')).toBeDefined()
      await wrapper.get('[data-testid="identity-panel"] form').trigger('submit')
      await flushPromises()
      expect(api.setLlmUpstreamSettings).toHaveBeenCalledWith({
        body: { program_identity: { enabled: true, referer: 'https://github.com/madousho-ai/madoumaki', title: '' } },
      })
      expect((wrapper.get('[data-testid="identity-title"]').element as HTMLInputElement).value).toBe('Madoumaki')
    })

    it('shows server errors under the matching field', async () => {
      api.setLlmUpstreamSettings.mockResolvedValue(
        failed(422, undefined, [
          { location: 'body.program_identity.referer', message: 'invalid_url' },
          { location: 'body.program_identity.title', message: 'invalid_title' },
        ]),
      )
      const wrapper = await mountPage()
      await wrapper.get('[data-testid="identity-referer"]').setValue('ftp://x')
      await wrapper.get('[data-testid="identity-title"]').setValue('机器人')
      await wrapper.get('[data-testid="identity-panel"] form').trigger('submit')
      await flushPromises()
      expect(wrapper.get('[data-testid="identity-referer-error"]').text()).toContain('Not a valid address')
      expect(wrapper.get('[data-testid="identity-title-error"]').text()).toBe('English letters, digits, spaces and common symbols only.')
    })
  })

  describe('retry group', () => {
    const field = (wrapper: Awaited<ReturnType<typeof mountPage>>, name: string) => wrapper.get(`[data-testid="retry-${name}"]`)

    it('puts the effective values in the placeholders and says empty uses the default', async () => {
      const wrapper = await mountPage()
      await openLLMUpstream(wrapper, 3)
      const group = wrapper.get('[data-testid="retry-fields"]')
      expect(group.element.tagName).toBe('FIELDSET')
      expect(group.get('legend').text()).toBe('Retries')
      expect(field(wrapper, 'timeout_ms').attributes('placeholder')).toBe('30')
      expect(field(wrapper, 'max_retries').attributes('placeholder')).toBe('2')
      expect(field(wrapper, 'retry_backoff_ms').attributes('placeholder')).toBe('1')
      for (const name of ['timeout_ms', 'max_retries', 'retry_backoff_ms']) {
        expect((field(wrapper, name).element as HTMLInputElement).value).toBe('')
        expect(wrapper.get(`[data-testid="retry-${name}-default"]`).text()).toBe('Leave empty to use the default')
      }
      expect(wrapper.find('[data-testid="retry-warning"]').exists()).toBe(false)
    })

    it('sends the whole group in milliseconds, backoff with one decimal', async () => {
      api.updateLlmUpstream.mockResolvedValue(
        res(detail({ ...DEEPSEEK, retry: { timeout_ms: 5000, max_retries: 0, retry_backoff_ms: null }, effective: { timeout_ms: 5000, max_retries: 0, retry_backoff_ms: 1000 } }, [PRESET])),
      )
      const wrapper = await mountPage()
      await openLLMUpstream(wrapper, 3)
      await field(wrapper, 'timeout_ms').setValue('5')
      await field(wrapper, 'max_retries').setValue('0')
      expect(wrapper.find('[data-testid="retry-timeout_ms-default"]').exists()).toBe(false)
      expect(wrapper.find('[data-testid="retry-retry_backoff_ms-default"]').exists()).toBe(true)
      expect(wrapper.find('[data-testid="unsaved"]').exists()).toBe(true)
      await wrapper.get('[data-testid="llm-upstream-form"]').trigger('submit')
      await flushPromises()
      expect(api.updateLlmUpstream).toHaveBeenCalledWith({
        path: { llm_upstream_id: 3 },
        body: { retry: { timeout_ms: 5000, max_retries: 0, retry_backoff_ms: null } },
      })
      expect((field(wrapper, 'timeout_ms').element as HTMLInputElement).value).toBe('5')
      expect((field(wrapper, 'max_retries').element as HTMLInputElement).value).toBe('0')

      api.updateLlmUpstream.mockResolvedValue(res(detail({ ...DEEPSEEK, retry: { timeout_ms: null, max_retries: null, retry_backoff_ms: 1500 } }, [PRESET])))
      await field(wrapper, 'timeout_ms').setValue('')
      await field(wrapper, 'max_retries').setValue('')
      await field(wrapper, 'retry_backoff_ms').setValue('1.5')
      await wrapper.get('[data-testid="llm-upstream-form"]').trigger('submit')
      await flushPromises()
      expect(api.updateLlmUpstream).toHaveBeenLastCalledWith({
        path: { llm_upstream_id: 3 },
        body: { retry: { timeout_ms: null, max_retries: null, retry_backoff_ms: 1500 } },
      })
    })

    it('sends retry on create only when something was filled in', async () => {
      api.createLlmUpstream.mockResolvedValue(res(detail({ ...JEV, id: 5, name: 'Fast', retry: { timeout_ms: 10000, max_retries: null, retry_backoff_ms: null } }), 201))
      const wrapper = await mountPage()
      await wrapper.get('[data-testid="llm-upstream-add"]').trigger('click')
      await flushPromises()
      expect(wrapper.find('[data-testid="retry-fields"]').exists()).toBe(true)
      await wrapper.get('[data-testid="llm-upstream-name"]').setValue('Fast')
      await wrapper.get('[data-testid="llm-upstream-base-url"]').setValue('https://api.typesafe.ai')
      await field(wrapper, 'timeout_ms').setValue('10')
      await wrapper.get('[data-testid="llm-upstream-form"]').trigger('submit')
      await flushPromises()
      expect(api.createLlmUpstream).toHaveBeenCalledWith({
        body: {
          name: 'Fast',
          protocol: 'openai-compatible',
          base_url: 'https://api.typesafe.ai',
          allow_images: false,
          retry: { timeout_ms: 10000, max_retries: null, retry_backoff_ms: null },
        },
      })
    })

    it('does not send what is not a number', async () => {
      const wrapper = await mountPage()
      await openLLMUpstream(wrapper, 3)
      await field(wrapper, 'timeout_ms').setValue('1.5')
      await field(wrapper, 'retry_backoff_ms').setValue('0.25')
      await wrapper.get('[data-testid="llm-upstream-form"]').trigger('submit')
      await flushPromises()
      expect(api.updateLlmUpstream).not.toHaveBeenCalled()
      expect(wrapper.get('[data-testid="retry-timeout_ms-error"]').text()).toBe('Enter a whole number')
      expect(wrapper.get('[data-testid="retry-retry_backoff_ms-error"]').text()).toBe('At most one decimal place')
    })

    it('shows the warning after saving and marks the LLM upstream in the list', async () => {
      api.updateLlmUpstream.mockResolvedValue(
        res(
          detail(
            { ...DEEPSEEK, retry: { timeout_ms: 60000, max_retries: null, retry_backoff_ms: null }, effective: { timeout_ms: 60000, max_retries: 2, retry_backoff_ms: 1000 }, warnings: ['retries_exceed_task_timeout'] },
            [PRESET],
          ),
        ),
      )
      const wrapper = await mountPage()
      expect(wrapper.find('[data-testid="llm-upstream-warn-3"]').exists()).toBe(false)
      await openLLMUpstream(wrapper, 3)
      await field(wrapper, 'timeout_ms').setValue('60')
      await wrapper.get('[data-testid="llm-upstream-form"]').trigger('submit')
      await flushPromises()
      expect(wrapper.get('[data-testid="retry-warning"]').text()).toContain('With these settings, retries may not finish in time')
      expect(wrapper.get('[data-testid="llm-upstream-warn-3"]').text()).toContain('Retries may run out of time')
    })

    it('marks LLM upstreams with warnings in the list on load', async () => {
      api.listLlmUpstreams.mockResolvedValue(res({ items: [{ ...DEEPSEEK, warnings: ['retries_exceed_task_timeout'] }, JEV] }))
      const wrapper = await mountPage()
      expect(wrapper.find('[data-testid="llm-upstream-warn-3"]').exists()).toBe(true)
      expect(wrapper.find('[data-testid="llm-upstream-warn-4"]').exists()).toBe(false)
    })

    it('shows body.retry.* field errors under the matching input', async () => {
      api.updateLlmUpstream.mockResolvedValue(
        failed(422, 'invalid_input', [
          { location: 'body.retry.max_retries', message: 'out_of_range' },
          { location: 'body.retry.timeout_ms', message: 'out_of_range' },
        ]),
      )
      const wrapper = await mountPage()
      await openLLMUpstream(wrapper, 3)
      await field(wrapper, 'timeout_ms').setValue('500')
      await field(wrapper, 'max_retries').setValue('9')
      await wrapper.get('[data-testid="llm-upstream-form"]').trigger('submit')
      await flushPromises()
      expect(wrapper.get('[data-testid="form-error"]').text()).toContain('Some input is invalid')
      expect(wrapper.get('[data-testid="form-error"]').text()).not.toContain('retry')
      expect(wrapper.get('[data-testid="retry-max_retries-error"]').text()).toBe('Enter a whole number from 0 to 5')
      expect(wrapper.get('[data-testid="retry-timeout_ms-error"]').text()).toBe('Must be between 1 and 120 seconds')
      expect(wrapper.find('[data-testid="retry-retry_backoff_ms-error"]').exists()).toBe(false)
      expect(field(wrapper, 'max_retries').attributes('aria-invalid')).toBe('true')
    })
  })

  describe('limits group', () => {
    const field = (wrapper: Awaited<ReturnType<typeof mountPage>>, name: string) => wrapper.get(`[data-testid="limits-${name}"]`)

    it('is its own group where empty means unlimited', async () => {
      api.getLlmUpstream.mockResolvedValue(res(detail({ ...DEEPSEEK, limits: { max_concurrency: 3, per_minute: null } }, [PRESET])))
      const wrapper = await mountPage()
      await openLLMUpstream(wrapper, 3)
      const group = wrapper.get('[data-testid="limits-fields"]')
      expect(group.element.tagName).toBe('FIELDSET')
      expect(group.get('legend').text()).toBe('Rate limits')
      expect(group.text()).toContain('Max concurrency')
      expect(group.text()).toContain('Requests per minute')
      expect((field(wrapper, 'max_concurrency').element as HTMLInputElement).value).toBe('3')
      expect((field(wrapper, 'per_minute').element as HTMLInputElement).value).toBe('')
      expect(field(wrapper, 'per_minute').attributes('placeholder')).toBe('Unlimited')
      expect(wrapper.find('[data-testid="limits-max_concurrency-unlimited"]').exists()).toBe(false)
      expect(wrapper.get('[data-testid="limits-per_minute-unlimited"]').text()).toBe('Leave empty for no limit')
    })

    it('sends the whole group only when it changed, and leaves retry alone', async () => {
      api.updateLlmUpstream.mockResolvedValue(res(detail({ ...DEEPSEEK, limits: { max_concurrency: null, per_minute: 120 } }, [PRESET])))
      const wrapper = await mountPage()
      await openLLMUpstream(wrapper, 3)
      await field(wrapper, 'per_minute').setValue('120')
      expect(wrapper.find('[data-testid="unsaved"]').exists()).toBe(true)
      await wrapper.get('[data-testid="llm-upstream-form"]').trigger('submit')
      await flushPromises()
      expect(api.updateLlmUpstream).toHaveBeenCalledWith({
        path: { llm_upstream_id: 3 },
        body: { limits: { max_concurrency: null, per_minute: 120 } },
      })
      expect((field(wrapper, 'per_minute').element as HTMLInputElement).value).toBe('120')
      expect(wrapper.find('[data-testid="unsaved"]').exists()).toBe(false)

      api.updateLlmUpstream.mockResolvedValue(res(detail({ ...DEEPSEEK, name: 'DS', limits: { max_concurrency: null, per_minute: 120 } }, [PRESET])))
      await wrapper.get('[data-testid="llm-upstream-name"]').setValue('DS')
      await wrapper.get('[data-testid="llm-upstream-form"]').trigger('submit')
      await flushPromises()
      expect(api.updateLlmUpstream).toHaveBeenLastCalledWith({ path: { llm_upstream_id: 3 }, body: { name: 'DS' } })
    })

    it('clears a limit by sending null for the emptied field', async () => {
      api.getLlmUpstream.mockResolvedValue(res(detail({ ...DEEPSEEK, limits: { max_concurrency: 4, per_minute: 60 } }, [PRESET])))
      api.updateLlmUpstream.mockResolvedValue(res(detail({ ...DEEPSEEK, limits: { max_concurrency: null, per_minute: 60 } }, [PRESET])))
      const wrapper = await mountPage()
      await openLLMUpstream(wrapper, 3)
      await field(wrapper, 'max_concurrency').setValue('')
      await wrapper.get('[data-testid="llm-upstream-form"]').trigger('submit')
      await flushPromises()
      expect(api.updateLlmUpstream).toHaveBeenCalledWith({
        path: { llm_upstream_id: 3 },
        body: { limits: { max_concurrency: null, per_minute: 60 } },
      })
    })

    it('sends limits on create only when something was filled in', async () => {
      api.createLlmUpstream.mockResolvedValue(res(detail({ ...JEV, id: 5, name: 'Fast', limits: { max_concurrency: 2, per_minute: null } }), 201))
      const wrapper = await mountPage()
      await wrapper.get('[data-testid="llm-upstream-add"]').trigger('click')
      await flushPromises()
      await wrapper.get('[data-testid="llm-upstream-name"]').setValue('Fast')
      await wrapper.get('[data-testid="llm-upstream-base-url"]').setValue('https://api.typesafe.ai')
      await field(wrapper, 'max_concurrency').setValue('2')
      await wrapper.get('[data-testid="llm-upstream-form"]').trigger('submit')
      await flushPromises()
      expect(api.createLlmUpstream).toHaveBeenCalledWith({
        body: {
          name: 'Fast',
          protocol: 'openai-compatible',
          base_url: 'https://api.typesafe.ai',
          allow_images: false,
          limits: { max_concurrency: 2, per_minute: null },
        },
      })
    })

    it('does not send what is not a whole number', async () => {
      const wrapper = await mountPage()
      await openLLMUpstream(wrapper, 3)
      await field(wrapper, 'max_concurrency').setValue('2.5')
      await field(wrapper, 'per_minute').setValue('abc')
      await wrapper.get('[data-testid="llm-upstream-form"]').trigger('submit')
      await flushPromises()
      expect(api.updateLlmUpstream).not.toHaveBeenCalled()
      expect(wrapper.get('[data-testid="limits-max_concurrency-error"]').text()).toBe('Enter a whole number')
      expect(wrapper.get('[data-testid="limits-per_minute-error"]').text()).toBe('Enter a number')
    })

    it('shows body.limits.* field errors under the matching input', async () => {
      api.updateLlmUpstream.mockResolvedValue(
        failed(422, 'invalid_input', [
          { location: 'body.limits.max_concurrency', message: 'out_of_range' },
          { location: 'body.limits.per_minute', message: 'out_of_range' },
        ]),
      )
      const wrapper = await mountPage()
      await openLLMUpstream(wrapper, 3)
      await field(wrapper, 'max_concurrency').setValue('101')
      await field(wrapper, 'per_minute').setValue('6001')
      await wrapper.get('[data-testid="llm-upstream-form"]').trigger('submit')
      await flushPromises()
      expect(wrapper.get('[data-testid="form-error"]').text()).toContain('Some input is invalid')
      expect(wrapper.get('[data-testid="form-error"]').text()).not.toContain('limits')
      expect(wrapper.get('[data-testid="limits-max_concurrency-error"]').text()).toBe('Enter a whole number from 1 to 100')
      expect(wrapper.get('[data-testid="limits-per_minute-error"]').text()).toBe('Enter a whole number from 1 to 6000')
      expect(field(wrapper, 'per_minute').attributes('aria-invalid')).toBe('true')
    })
  })
  describe('quota group', () => {
    const OPEN = { unit: null, period: null, limit: null, input_tokens: null, output_tokens: null, cache_tokens: null }
    const LIMITED = { ...OPEN, unit: 'calls', period: 'week', limit: 3 }

    it('is its own group with a switch in the legend; off hides the amount, unit and period', async () => {
      const wrapper = await mountPage()
      await openLLMUpstream(wrapper, 3)
      const group = wrapper.get('[data-testid="quota-fields"]')
      expect(group.element.tagName).toBe('FIELDSET')
      expect(group.get('legend span').text()).toBe('Quota')
      const toggle = group.get('legend input[data-testid="quota-mode"]')
      expect(toggle.attributes('role')).toBe('switch')
      expect((toggle.element as HTMLInputElement).checked).toBe(false)
      expect(group.get('legend').text()).toContain('Unlimited')
      for (const f of ['limit', 'unit', 'period']) expect(wrapper.find(`[data-testid="quota-${f}"]`).exists()).toBe(false)
    })

    it('shows a saved quota and sends unit null when switched to unlimited', async () => {
      api.getLlmUpstream.mockResolvedValue(res(detail({ ...DEEPSEEK, quota: LIMITED }, [PRESET])))
      api.updateLlmUpstream.mockResolvedValue(res(detail(DEEPSEEK, [PRESET])))
      const wrapper = await mountPage()
      await openLLMUpstream(wrapper, 3)
      expect((wrapper.get('[data-testid="quota-limit"]').element as HTMLInputElement).value).toBe('3')
      expect(wrapper.get('[data-testid="quota-unit-calls"]').attributes('aria-checked')).toBe('true')
      expect(wrapper.get('[data-testid="quota-period-week"]').attributes('aria-checked')).toBe('true')
      await wrapper.get('[data-testid="quota-mode"]').setValue(false)
      expect(wrapper.find('[data-testid="quota-limit"]').exists()).toBe(false)
      await wrapper.get('[data-testid="llm-upstream-form"]').trigger('submit')
      await flushPromises()
      expect(dialogWarning).not.toHaveBeenCalled()
      expect(api.updateLlmUpstream).toHaveBeenCalledWith({
        path: { llm_upstream_id: 3 },
        body: { quota: OPEN },
      })
    })

    it('takes 0 calls as the amount and sends the whole group, leaving retry and limits alone', async () => {
      const ZERO_MONTH = { ...OPEN, unit: 'calls', period: 'month', limit: 0 }
      api.updateLlmUpstream.mockResolvedValue(res(detail({ ...DEEPSEEK, quota: ZERO_MONTH }, [PRESET])))
      const wrapper = await mountPage()
      await openLLMUpstream(wrapper, 3)
      await wrapper.get('[data-testid="quota-mode"]').setValue(true)
      expect(wrapper.get('[data-testid="quota-unit-calls"]').attributes('aria-checked')).toBe('true')
      expect(wrapper.get('[data-testid="quota-period-week"]').attributes('aria-checked')).toBe('true')
      await wrapper.get('[data-testid="quota-limit"]').setValue('0')
      expect(wrapper.find('[data-testid="quota-limit-zero"]').exists()).toBe(true)
      await wrapper.get('[data-testid="quota-period-month"]').trigger('click')
      expect(wrapper.find('[data-testid="unsaved"]').exists()).toBe(true)
      await wrapper.get('[data-testid="llm-upstream-form"]').trigger('submit')
      await flushPromises()
      expect(api.updateLlmUpstream).toHaveBeenCalledWith({ path: { llm_upstream_id: 3 }, body: { quota: ZERO_MONTH } })
      expect(wrapper.find('[data-testid="unsaved"]').exists()).toBe(false)
    })

    it('splits a token quota into input, output and cache, cache unlimited by default', async () => {
      const TOKENS = { ...OPEN, unit: 'tokens', period: 'month', input_tokens: 1000, output_tokens: 0, cache_tokens: -1 }
      api.updateLlmUpstream.mockResolvedValue(res(detail({ ...DEEPSEEK, quota: TOKENS }, [PRESET])))
      const wrapper = await mountPage()
      await openLLMUpstream(wrapper, 3)
      await wrapper.get('[data-testid="quota-mode"]').setValue(true)
      await wrapper.get('[data-testid="quota-limit"]').setValue('7')
      await wrapper.get('[data-testid="quota-unit-tokens"]').trigger('click')
      expect(wrapper.find('[data-testid="quota-limit"]').exists()).toBe(false)
      expect((wrapper.get('[data-testid="quota-cache_tokens"]').element as HTMLInputElement).value).toBe('-1')
      await wrapper.get('[data-testid="quota-input_tokens"]').setValue('1000')
      await wrapper.get('[data-testid="quota-output_tokens"]').setValue('0')
      await wrapper.get('[data-testid="quota-period-month"]').trigger('click')
      await wrapper.get('[data-testid="llm-upstream-form"]').trigger('submit')
      await flushPromises()
      expect(api.updateLlmUpstream).toHaveBeenCalledWith({ path: { llm_upstream_id: 3 }, body: { quota: TOKENS } })
      expect((wrapper.get('[data-testid="quota-output_tokens"]').element as HTMLInputElement).value).toBe('0')
    })

    it('keeps the calls amount when switching the unit back and forth', async () => {
      const wrapper = await mountPage()
      await openLLMUpstream(wrapper, 3)
      await wrapper.get('[data-testid="quota-mode"]').setValue(true)
      await wrapper.get('[data-testid="quota-limit"]').setValue('7')
      await wrapper.get('[data-testid="quota-unit-tokens"]').trigger('click')
      await wrapper.get('[data-testid="quota-unit-calls"]').trigger('click')
      expect((wrapper.get('[data-testid="quota-limit"]').element as HTMLInputElement).value).toBe('7')
    })

    it('checks each token kind and refuses all three unlimited before sending', async () => {
      const wrapper = await mountPage()
      await openLLMUpstream(wrapper, 3)
      await wrapper.get('[data-testid="quota-mode"]').setValue(true)
      await wrapper.get('[data-testid="quota-unit-tokens"]').trigger('click')
      await wrapper.get('[data-testid="quota-input_tokens"]').setValue('-2')
      await wrapper.get('[data-testid="llm-upstream-form"]').trigger('submit')
      await flushPromises()
      expect(wrapper.get('[data-testid="quota-input_tokens-error"]').text()).toBe('Enter -1, or a whole number from 0 to 10^15')
      expect(wrapper.get('[data-testid="quota-output_tokens-error"]').text()).toBe('Enter a number')
      await wrapper.get('[data-testid="quota-input_tokens"]').setValue('-1')
      await wrapper.get('[data-testid="quota-output_tokens"]').setValue('-1')
      await wrapper.get('[data-testid="llm-upstream-form"]').trigger('submit')
      await flushPromises()
      expect(wrapper.get('[data-testid="quota-all-error"]').text()).toBe('If all three are unlimited, choose Unlimited instead')
      expect(api.updateLlmUpstream).not.toHaveBeenCalled()
    })

    it('shows body.quota token errors and all_unlimited under the token row', async () => {
      api.updateLlmUpstream.mockResolvedValue(
        failed(422, 'invalid_input', [
          { location: 'body.quota.cache_tokens', message: 'out_of_range' },
          { location: 'body.quota', message: 'all_unlimited' },
        ]),
      )
      const wrapper = await mountPage()
      await openLLMUpstream(wrapper, 3)
      await wrapper.get('[data-testid="quota-mode"]').setValue(true)
      await wrapper.get('[data-testid="quota-unit-tokens"]').trigger('click')
      await wrapper.get('[data-testid="quota-input_tokens"]').setValue('5')
      await wrapper.get('[data-testid="quota-output_tokens"]').setValue('5')
      await wrapper.get('[data-testid="llm-upstream-form"]').trigger('submit')
      await flushPromises()
      expect(wrapper.get('[data-testid="quota-cache_tokens-error"]').text()).toBe('Enter -1, or a whole number from 0 to 10^15')
      expect(wrapper.get('[data-testid="quota-all-error"]').text()).toBe('If all three are unlimited, choose Unlimited instead')
      expect(wrapper.get('[data-testid="form-error"]').text()).not.toContain('quota')
    })

    it('does not send the quota when only the name changed', async () => {
      api.getLlmUpstream.mockResolvedValue(res(detail({ ...DEEPSEEK, quota: LIMITED }, [PRESET])))
      api.updateLlmUpstream.mockResolvedValue(res(detail({ ...DEEPSEEK, name: 'DS', quota: LIMITED }, [PRESET])))
      const wrapper = await mountPage()
      await openLLMUpstream(wrapper, 3)
      await wrapper.get('[data-testid="llm-upstream-name"]').setValue('DS')
      await wrapper.get('[data-testid="llm-upstream-form"]').trigger('submit')
      await flushPromises()
      expect(api.updateLlmUpstream).toHaveBeenCalledWith({ path: { llm_upstream_id: 3 }, body: { name: 'DS' } })
    })

    it('sends the quota on create only when limited', async () => {
      api.createLlmUpstream.mockResolvedValue(res(detail({ ...JEV, id: 5, name: 'Fast', quota: LIMITED }), 201))
      const wrapper = await mountPage()
      await wrapper.get('[data-testid="llm-upstream-add"]').trigger('click')
      await flushPromises()
      expect(wrapper.find('[data-testid="group-quotas"]').exists()).toBe(false)
      await wrapper.get('[data-testid="llm-upstream-name"]').setValue('Fast')
      await wrapper.get('[data-testid="llm-upstream-base-url"]').setValue('https://api.typesafe.ai')
      await wrapper.get('[data-testid="quota-mode"]').setValue(true)
      await wrapper.get('[data-testid="quota-limit"]').setValue('3')
      await wrapper.get('[data-testid="llm-upstream-form"]').trigger('submit')
      await flushPromises()
      expect(api.createLlmUpstream).toHaveBeenCalledWith({
        body: { name: 'Fast', protocol: 'openai-compatible', base_url: 'https://api.typesafe.ai', allow_images: false, quota: LIMITED },
      })
    })

    it('does not send an amount that is not a whole number', async () => {
      const wrapper = await mountPage()
      await openLLMUpstream(wrapper, 3)
      await wrapper.get('[data-testid="quota-mode"]').setValue(true)
      await wrapper.get('[data-testid="quota-limit"]').setValue('1.5')
      await wrapper.get('[data-testid="llm-upstream-form"]').trigger('submit')
      await flushPromises()
      expect(api.updateLlmUpstream).not.toHaveBeenCalled()
      expect(wrapper.get('[data-testid="quota-limit-error"]').text()).toBe('Enter a whole number')
      await wrapper.get('[data-testid="quota-limit"]').setValue('')
      await wrapper.get('[data-testid="llm-upstream-form"]').trigger('submit')
      await flushPromises()
      expect(api.updateLlmUpstream).not.toHaveBeenCalled()
      expect(wrapper.get('[data-testid="quota-limit-error"]').text()).toBe('Enter a number')
    })

    it('shows body.quota.* field errors under the matching input', async () => {
      api.updateLlmUpstream.mockResolvedValue(failed(422, 'invalid_input', [{ location: 'body.quota.limit', message: 'out_of_range' }]))
      const wrapper = await mountPage()
      await openLLMUpstream(wrapper, 3)
      await wrapper.get('[data-testid="quota-mode"]').setValue(true)
      await wrapper.get('[data-testid="quota-limit"]').setValue('9999999999999999')
      await wrapper.get('[data-testid="llm-upstream-form"]').trigger('submit')
      await flushPromises()
      expect(wrapper.get('[data-testid="form-error"]').text()).not.toContain('quota')
      expect(wrapper.get('[data-testid="quota-limit-error"]').text()).toBe('Enter a whole number from 0 to 10^15')
      expect(wrapper.get('[data-testid="quota-limit"]').attributes('aria-invalid')).toBe('true')
    })

    it('has no per-group exception list; exceptions live on the group home page', async () => {
      const wrapper = await mountPage()
      await openLLMUpstream(wrapper, 3)
      expect(wrapper.find('[data-testid="group-quotas"]').exists()).toBe(false)
      expect(api.listLlmUpstreamGroupQuotas).not.toHaveBeenCalled()
    })
  })
})
