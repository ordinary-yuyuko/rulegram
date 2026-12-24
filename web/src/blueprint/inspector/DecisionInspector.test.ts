import { afterEach, beforeEach, describe, expect, it } from 'vitest'
import { enableAutoUnmount, mount } from '@vue/test-utils'
import type { BlueprintOptions } from '../../api/gen/types.gen'
import { i18n } from '../../i18n'
import type { DecisionConfig } from '../config'
import type { Issue } from '../issues'
import DecisionInspector from './DecisionInspector.vue'

const OPTIONS: BlueprintOptions = {
  service_kinds: [],
  send_kinds: ['send_message', 'dm_admins'],
  node_kinds: [],
  events: [{ event: 'message', blocks: ['sender', 'reply', 'message'], default_blocks: ['message', 'sender'], config_fields: ['edits', 'exclude', 'sender_profile', 'references', 'public_pages', 'images', 'personal_channel'], vars: [] }],
  type_groups: {},
  llm_upstreams: { platform: [], group: [] },
  limits: { nodes: 50, questions: 20, options: 255, instructions: 1000, name: 32, label: 32, ref: 32, expr: 1000, description: 200, mute_seconds: 31622400, template: 2000, delete_after: 169200, mentions: 20, dm_recipients: 50, labels_per_node: 10, labels_per_record: 10, node_description: 120, kv_max_wait_min: 1, kv_max_wait_max: 60 },
  grants: { references: false, public_pages: false, images: false, personal_channel: false, image_storage: false },
}

function yesNo(extra: Record<string, unknown> = {}): DecisionConfig {
  return { blocks: ['message'], questions: [{ name: 'money', type: 'yes_no', instructions: 'Is this about money?', options: [], ...extra }] }
}

// The inspector only emits; the editor feeds the new config back. Do the same here.
function mountInspector(config: DecisionConfig, issues: Issue[] = []) {
  const wrapper = mount(DecisionInspector, {
    props: { config, options: OPTIONS, event: 'message', issues },
    global: { plugins: [i18n] },
  })
  const last = () => wrapper.emitted('update')!.at(-1)![0] as DecisionConfig
  return {
    wrapper,
    last,
    async apply() {
      await wrapper.setProps({ config: last() })
    },
  }
}

enableAutoUnmount(afterEach)

describe('DecisionInspector', () => {
  beforeEach(() => {
    i18n.global.locale.value = 'en'
  })

  it('lays a question out as question ID, question, type, then what counts as yes and no', () => {
    const { wrapper } = mountInspector(yesNo())
    const labels = wrapper.get('[data-testid="question-0"]').findAll('.rg-field > .label').map((l) => l.text())
    expect(labels).toEqual(['Question ID', 'Question', 'Type', 'What counts as “yes”', 'What counts as “no”'])
    expect(wrapper.get('[data-testid="question-0-name"]').attributes('placeholder')).toBe('money')
    expect(wrapper.get('[data-testid="question-0"]').text()).toContain('“blueprint ref name.question ID”')
    expect(wrapper.get('[data-testid="question-0-criteria"]').text()).toContain('Both can be left empty.')
  })

  it('titles a question by its content, or by its number while the content is empty, and folds it away', async () => {
    const config: DecisionConfig = {
      blocks: ['message'],
      questions: [
        { name: 'money', type: 'yes_no', instructions: '  Is this about money?  ', options: [] },
        { name: 'q2', type: 'yes_no', instructions: '', options: [] },
      ],
    }
    const { wrapper } = mountInspector(config, [{ path: 'config/questions/1/instructions', code: 'required' }])
    expect(wrapper.get('[data-testid="question-0-title"]').text()).toBe('Is this about money?')
    expect(wrapper.get('[data-testid="question-0-toggle"]').attributes('title')).toBe('Is this about money?')
    expect(wrapper.get('[data-testid="question-1-title"]').text()).toBe('Question 2')

    const toggle = wrapper.get('[data-testid="question-1-toggle"]')
    expect(toggle.attributes('aria-expanded')).toBe('true')
    expect(wrapper.find('[data-testid="question-1-flag"]').exists()).toBe(false)
    await toggle.trigger('click')
    expect(toggle.attributes('aria-expanded')).toBe('false')
    expect(wrapper.find('[data-testid="question-1-name"]').exists()).toBe(false)
    expect(wrapper.find('[data-testid="question-1-flag"]').exists()).toBe(true)
    expect(wrapper.find('[data-testid="question-0-name"]').exists()).toBe(true)
    await toggle.trigger('click')
    expect(wrapper.find('[data-testid="question-1-name"]').exists()).toBe(true)
  })

  it('writes the yes and no texts, and drops one when it is emptied', async () => {
    const q = mountInspector(yesNo())
    await q.wrapper.get('[data-testid="question-0-yes"]').setValue('Mentions a transfer')
    expect(q.last().questions![0]).toMatchObject({ yes: 'Mentions a transfer' })
    await q.apply()
    await q.wrapper.get('[data-testid="question-0-no"]').setValue('Just chatting')
    await q.apply()
    expect(q.last().questions![0]).toMatchObject({ yes: 'Mentions a transfer', no: 'Just chatting' })
    await q.wrapper.get('[data-testid="question-0-yes"]').setValue('')
    expect(q.last().questions![0]).not.toHaveProperty('yes')
    expect(q.last().questions![0]).toMatchObject({ no: 'Just chatting' })
  })

  it('seeds two options for a choice question and keeps each type’s texts when switching back and forth', async () => {
    const q = mountInspector(yesNo({ yes: 'Mentions a transfer' }))
    await q.wrapper.get('[data-testid="question-0-type"]').setValue('choice')
    let saved = q.last().questions![0]
    expect(saved.type).toBe('choice')
    expect(saved.options).toEqual([
      { name: 'o1', description: '' },
      { name: 'o2', description: '' },
    ])
    expect(saved).not.toHaveProperty('yes')
    expect(saved).not.toHaveProperty('no')
    await q.apply()

    const opts = q.wrapper.get('[data-testid="question-0-options"]')
    expect(opts.findAll('.rg-field > .label').map((l) => l.text())).toEqual(['Option name', 'Option description', 'Option name', 'Option description'])
    expect(q.wrapper.get('[data-testid="question-0-option-0-remove"]').attributes('disabled')).toBeDefined()
    await q.wrapper.get('[data-testid="question-0-option-1-description"]').setValue('Asks for money back')
    await q.apply()
    await q.wrapper.get('[data-testid="question-0-add-option"]').trigger('click')
    await q.apply()
    expect(q.last().questions![0].options).toHaveLength(3)
    expect(q.wrapper.get('[data-testid="question-0-option-0-remove"]').attributes('disabled')).toBeUndefined()

    await q.wrapper.get('[data-testid="question-0-type"]').setValue('yes_no')
    saved = q.last().questions![0]
    expect(saved).toMatchObject({ type: 'yes_no', options: [], yes: 'Mentions a transfer' })
    await q.apply()
    expect((q.wrapper.get('[data-testid="question-0-yes"]').element as HTMLTextAreaElement).value).toBe('Mentions a transfer')

    await q.wrapper.get('[data-testid="question-0-type"]').setValue('choice')
    saved = q.last().questions![0]
    expect(saved.options).toHaveLength(3)
    expect(saved.options![1]).toEqual({ name: 'o2', description: 'Asks for money back' })
    expect(saved).not.toHaveProperty('yes')
  })

  it('explains too few options and puts the yes and no errors on their fields', () => {
    const choice: DecisionConfig = {
      blocks: ['message'],
      questions: [
        { name: 'kind', type: 'choice', instructions: 'Which kind?', options: [{ name: 'o1', description: '' }] },
        { name: 'money', type: 'yes_no', instructions: 'Money?', options: [], yes: 'x' },
      ],
    }
    const { wrapper } = mountInspector(choice, [
      { path: 'config/questions/0/options', code: 'out_of_range' },
      { path: 'config/questions/1/yes', code: 'too_long' },
    ])
    expect(wrapper.get('[data-testid="question-0-options-error"]').text()).toBe('A choice question needs 2 to 255 options')
    expect(wrapper.get('[data-testid="question-1-yes"]').attributes('aria-invalid')).toBe('true')
    expect(wrapper.get('[data-testid="question-1-no"]').attributes('aria-invalid')).toBe('false')
  })

  it('offers to clear yes and no texts left on a choice question', async () => {
    const q = mountInspector({
      blocks: ['message'],
      questions: [{ name: 'kind', type: 'choice', instructions: 'Which kind?', yes: 'left over', options: [{ name: 'a', description: '' }, { name: 'b', description: '' }] }],
    }, [{ path: 'config/questions/0/yes', code: 'not_applicable' }])
    const notice = q.wrapper.get('[data-testid="question-0-stray-criteria"]')
    expect(notice.text()).toContain('Choice questions do not use them')
    await notice.get('button').trigger('click')
    expect(q.last().questions![0]).not.toHaveProperty('yes')
    await q.apply()
    expect(q.wrapper.find('[data-testid="question-0-stray-criteria"]').exists()).toBe(false)
  })

  it('says under the LLM upstream that no images will be sent when the check reports images_not_allowed', () => {
    const options: BlueprintOptions = {
      ...OPTIONS,
      llm_upstreams: { platform: [{ id: 3, name: 'Jev', protocol: 'jev', allow_images: false, usable: true, reason: null, presets: [] }], group: [] },
    }
    const config = { ...yesNo(), llm_upstream: { kind: 'platform' as const, id: 3 } }
    const warned = mount(DecisionInspector, {
      props: { config, options, event: 'message', warnings: [{ path: 'config/llm_upstream', code: 'images_not_allowed' }] },
      global: { plugins: [i18n] },
    })
    const note = warned.get('[data-testid="decision-images-not-allowed"]')
    expect(note.text()).toBe('This LLM upstream does not allow images, so no images will be sent')
    expect(note.element.previousElementSibling?.getAttribute('data-testid')).toBe('decision-upstream')

    const quiet = mount(DecisionInspector, {
      props: { config, options, event: 'message', warnings: [{ path: 'config/llm_upstream', code: 'not_granted' }] },
      global: { plugins: [i18n] },
    })
    expect(quiet.find('[data-testid="decision-images-not-allowed"]').exists()).toBe(false)
  })

  it('shows every field disabled and no editing buttons when read-only', () => {
    const wrapper = mount(DecisionInspector, {
      props: { config: yesNo(), options: OPTIONS, event: 'message', readonly: true },
      global: { plugins: [i18n] },
    })
    for (const f of wrapper.findAll('[data-testid="question-0"] input, [data-testid="question-0"] textarea, [data-testid="question-0"] select')) {
      expect(f.attributes('disabled'), f.attributes('data-testid')).toBeDefined()
    }
    expect(wrapper.find('[data-testid="add-question"]').exists()).toBe(false)
  })
  it('explains a platform LLM upstream whose quota for this group is 0', () => {
    const options: BlueprintOptions = {
      ...OPTIONS,
      llm_upstreams: { platform: [{ id: 3, name: 'Jev', protocol: 'jev', allow_images: false, usable: false, reason: 'quota_zero', presets: [] }], group: [] },
    }
    const wrapper = mount(DecisionInspector, {
      props: { config: { ...yesNo(), llm_upstream: { kind: 'platform' as const, id: 3 } }, options, event: 'message' },
      global: { plugins: [i18n] },
    })
    expect(wrapper.get('[data-testid="decision-upstream-reason"]').text()).toBe('This group\'s quota on this platform LLM upstream is 0')
    expect(wrapper.get('[data-testid="decision-upstream"]').text()).toContain('Jev (unavailable)')
    i18n.global.locale.value = 'zh-CN'
    const zh = mount(DecisionInspector, {
      props: { config: { ...yesNo(), llm_upstream: { kind: 'platform' as const, id: 3 } }, options, event: 'message' },
      global: { plugins: [i18n] },
    })
    expect(zh.get('[data-testid="decision-upstream-reason"]').text()).toBe('这个群在这个平台LLM上游上的额度为 0')
  })

  describe('protocol lock while importing', () => {
    const options: BlueprintOptions = {
      ...OPTIONS,
      llm_upstreams: {
        platform: [
          { id: 3, name: 'Jev', protocol: 'jev', allow_images: false, usable: true, reason: null, presets: [{ id: 11, display_name: 'Jev default' }] },
          { id: 4, name: 'GPT', protocol: 'openai-compatible', allow_images: false, usable: true, reason: null, presets: [{ id: 12, display_name: 'gpt' }] },
        ],
        group: [
          { id: 7, name: 'Own Claude', protocol: 'anthropic-compatible', allow_images: false, usable: true, reason: null },
          { id: 8, name: 'Own GPT', protocol: 'openai-compatible', allow_images: false, usable: true, reason: null },
        ],
      },
    }
    const choices = (w: ReturnType<typeof mount>) => w.get('[data-testid="decision-upstream"]').findAll('option').map((o) => o.attributes('value')).filter(Boolean)
    const mountWith = (config: DecisionConfig, importing: boolean, opts = options) =>
      mount(DecisionInspector, { props: { config, options: opts, event: 'message', importing }, global: { plugins: [i18n] } })

    it('lists only the LLM upstreams of the protocol the node was exported with, and says why', () => {
      const w = mountWith({ ...yesNo(), protocol: 'openai-compatible' }, true)
      expect(choices(w)).toEqual(['platform:4', 'group:8'])
      expect(w.get('[data-testid="decision-protocol-lock"]').text()).toBe('This node was exported using OpenAI-compatible, so only LLM upstreams of that protocol can be picked.')
    })

    it('says why the list is empty when no LLM upstream has that protocol', () => {
      const w = mountWith({ ...yesNo(), protocol: 'gemini' }, true)
      expect(choices(w)).toEqual([])
      expect(w.get('[data-testid="decision-protocol-lock"]').text()).toBe('This node was exported using gemini, and this group has no LLM upstream of that protocol. Skip this blueprint, or add such an LLM upstream first.')
    })

    it('lists everything without a protocol, or outside an import', () => {
      expect(choices(mountWith(yesNo(), true))).toEqual(['platform:3', 'platform:4', 'group:7', 'group:8'])
      const outside = mountWith({ ...yesNo(), protocol: 'jev' }, false)
      expect(choices(outside)).toEqual(['platform:3', 'platform:4', 'group:7', 'group:8'])
      expect(outside.find('[data-testid="decision-protocol-lock"]').exists()).toBe(false)
    })

    it('keeps the protocol in the config after picking', async () => {
      const w = mountWith({ ...yesNo(), protocol: 'jev' }, true)
      await w.get('[data-testid="decision-upstream"]').setValue('platform:3')
      const out = w.emitted('update')!.at(-1)![0] as DecisionConfig
      expect(out).toMatchObject({ protocol: 'jev', llm_upstream: { kind: 'platform', id: 3 }, model: { preset_id: 11 } })
    })
  })
})
