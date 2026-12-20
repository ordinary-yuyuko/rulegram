import { afterEach, beforeEach, describe, expect, it } from 'vitest'
import { enableAutoUnmount, mount } from '@vue/test-utils'
import type { BlueprintEvent, GrantSet } from '../../api/gen/types.gen'
import { i18n } from '../../i18n'
import { defaultSourceConfig, type EventKind, type SourceConfig } from '../config'
import type { Issue } from '../issues'
import EventSourceInspector from './EventSourceInspector.vue'

const EVENT_OPTIONS: BlueprintEvent[] = [
  { event: 'message', blocks: [], default_blocks: [], vars: [], config_fields: ['edits', 'exclude', 'sender_profile', 'references', 'public_pages', 'images', 'personal_channel'] },
  { event: 'member_join', blocks: [], default_blocks: [], vars: [], config_fields: ['exclude', 'sender_profile', 'references', 'public_pages', 'personal_channel'] },
  { event: 'join_request', blocks: [], default_blocks: [], vars: [], config_fields: ['references', 'public_pages', 'personal_channel'] },
]

function mountInspector(event: EventKind, events: BlueprintEvent[] = EVENT_OPTIONS) {
  return mount(EventSourceInspector, { props: { config: defaultSourceConfig(event), events }, global: { plugins: [i18n] } })
}

const ALL: GrantSet = { references: true, public_pages: true, images: true, personal_channel: true, image_storage: true }

function mountGranted(config: SourceConfig, grants: GrantSet, warnings: Issue[] = []) {
  return mount(EventSourceInspector, { props: { config, events: EVENT_OPTIONS, grants, warnings }, global: { plugins: [i18n] } })
}

const box = (w: { get: (s: string) => { element: Element } }, id: string) => w.get(`[data-testid="source-${id}"]`).element as HTMLInputElement

const ids = (w: ReturnType<typeof mountInspector>, scope = '') => w.findAll(`${scope} input.rg-switch`).map((i) => i.attributes('data-testid'))

enableAutoUnmount(afterEach)

describe('EventSourceInspector', () => {
  beforeEach(() => {
    i18n.global.locale.value = 'en'
  })

  it('offers the three events', () => {
    const w = mountInspector('message')
    expect(w.findAll('[role="radio"]').map((b) => b.attributes('data-testid'))).toEqual([
      'source-event-message',
      'source-event-member_join',
      'source-event-join_request',
    ])
  })

  it('draws the switches of each event from its config_fields, enrichment last', () => {
    const message = mountInspector('message')
    expect(ids(message)).toEqual([
      'source-edits',
      'source-exclude-admins',
      'source-exclude-bots',
      'source-exclude-channel_forwards',
      'source-sender_profile',
      'source-references',
      'source-public_pages',
      'source-images',
      'source-personal_channel',
    ])
    expect(ids(message, '[data-testid="source-enrich"]')).toEqual(['source-references', 'source-public_pages', 'source-images', 'source-personal_channel'])
    expect(message.get('[data-testid="source-enrich"] > .label').text()).toBe('Material enrichment')
    expect(message.find('[data-testid="source-join-request-hint"]').exists()).toBe(false)

    expect(ids(mountInspector('member_join'))).toEqual([
      'source-exclude-bots',
      'source-exclude-added_by_admins',
      'source-sender_profile',
      'source-references',
      'source-public_pages',
      'source-personal_channel',
    ])

    const join = mountInspector('join_request')
    expect(ids(join)).toEqual(['source-references', 'source-public_pages', 'source-personal_channel'])
    expect(join.get('[data-testid="source-join-request-hint"]').text()).toContain('Invite users')
  })

  it('only draws the fields the options list', () => {
    const w = mountInspector('message', [{ ...EVENT_OPTIONS[0], config_fields: ['sender_profile', 'images'] }])
    expect(ids(w)).toEqual(['source-sender_profile', 'source-images'])
    expect(ids(mountInspector('message', []))).toEqual([])
  })

  it('labels the enrichment switches and starts them off', () => {
    const w = mountInspector('message')
    const labels = w.findAll('[data-testid="source-enrich"] .bp-switch span').map((s) => s.text())
    expect(labels).toEqual(['Mentioned and linked profiles', 't.me public pages', 'Images', 'Personal channels'])
    for (const id of ['references', 'public_pages', 'images', 'personal_channel']) {
      expect((w.get(`[data-testid="source-${id}"]`).element as HTMLInputElement).checked).toBe(false)
    }
  })

  it('says beside images which images are sent and that the LLM upstream must allow them', () => {
    const row = mountInspector('message').get('[data-testid="source-images"]').element.closest('.bp-switch-row')!
    expect(row.querySelector('.hint')!.textContent).toBe(
      'Only the current message’s images and the sender’s are sent. The LLM upstream used must have “Allow images” on, or none are sent.',
    )
  })

  it('says beside personal channels that it is looked up only when read and is nil when there is none', () => {
    for (const event of ['message', 'member_join', 'join_request'] as const) {
      const row = mountInspector(event).get('[data-testid="source-personal_channel"]').element.closest('.bp-switch-row')!
      expect(row.querySelector('.hint')!.textContent).toBe(
        'Looked up only when an expression or template reads personal_channel. It is nil when the participant has no personal channel, so compare it with nil first.',
      )
    }
  })

  it('turns an enrichment switch on', async () => {
    const w = mountInspector('member_join')
    await w.get('[data-testid="source-references"]').setValue(true)
    expect(w.emitted('update')![0][0]).toEqual({ ...defaultSourceConfig('member_join'), references: true })
  })

  it('resets to the join request defaults', async () => {
    const w = mountInspector('message')
    await w.get('[data-testid="source-event-join_request"]').trigger('click')
    expect(w.emitted('update')![0][0]).toEqual({ event: 'join_request', references: false, public_pages: false, personal_channel: false })
  })

  it('disables the switches this group is not granted and says Root has to allow them', () => {
    const w = mountGranted(defaultSourceConfig('message'), { ...ALL, images: false, personal_channel: false })
    expect(box(w, 'images').disabled).toBe(true)
    expect(box(w, 'personal_channel').disabled).toBe(true)
    expect(box(w, 'references').disabled).toBe(false)
    expect(w.get('[data-testid="grant-images"]').text()).toBe('Needs Root to allow it')
    expect(w.get('[data-testid="grant-personal_channel"]').text()).toBe('Needs Root to allow it')
    expect(w.find('[data-testid="grant-references"]').exists()).toBe(false)
  })

  it('lets a switch that is on but no longer granted be turned off, and not on again', async () => {
    const on = { ...defaultSourceConfig('message'), images: true }
    const warnings: Issue[] = [{ path: 'config/images', code: 'not_granted', param: 'images' }]
    const w = mountGranted(on, { ...ALL, images: false }, warnings)
    expect(box(w, 'images').checked).toBe(true)
    expect(box(w, 'images').disabled).toBe(false)
    expect(w.get('[data-testid="not-granted-images"]').text()).toContain('It will be turned off on save')
    await w.get('[data-testid="source-images"]').setValue(false)
    expect(w.emitted('update')![0][0]).toEqual({ ...on, images: false })

    await w.setProps({ config: { ...on, images: false }, warnings: [] })
    expect(box(w, 'images').checked).toBe(false)
    expect(box(w, 'images').disabled).toBe(true)
    expect(w.find('[data-testid="not-granted-images"]').exists()).toBe(false)
    expect(w.get('[data-testid="grant-images"]').text()).toBe('Needs Root to allow it')
  })

  it('leaves every switch usable when everything is granted', () => {
    const w = mountGranted({ ...defaultSourceConfig('message'), references: true }, ALL)
    for (const id of ['references', 'public_pages', 'images', 'personal_channel']) expect(box(w, id).disabled).toBe(false)
    expect(w.findAll('[data-testid^="grant-"]')).toHaveLength(0)
  })

  it('greys out public pages while mentioned and linked profiles are off', async () => {
    const w = mountGranted(defaultSourceConfig('message'), ALL)
    expect(box(w, 'public_pages').disabled).toBe(true)
    expect(w.get('[data-testid="enrich-row-public_pages"]').classes()).toContain('is-idle')
    expect(w.get('[data-testid="needs-references"]').text()).toBe('Turn on mentioned and linked profiles first')

    await w.setProps({ config: { ...defaultSourceConfig('message'), references: true } })
    expect(box(w, 'public_pages').disabled).toBe(false)
    expect(w.get('[data-testid="enrich-row-public_pages"]').classes()).not.toContain('is-idle')
    expect(w.find('[data-testid="needs-references"]').exists()).toBe(false)
  })

  it('still lets public pages be turned off while mentioned and linked profiles are off', async () => {
    const on = { ...defaultSourceConfig('message'), public_pages: true }
    const w = mountGranted(on, ALL)
    expect(box(w, 'public_pages').disabled).toBe(false)
    expect(w.get('[data-testid="needs-references"]').text()).toBe('Turn on mentioned and linked profiles first')
    await w.get('[data-testid="source-public_pages"]').setValue(false)
    expect(w.emitted('update')![0][0]).toEqual({ ...on, public_pages: false })
  })

  it('says why public pages have no effect in both languages', () => {
    expect(i18n.global.t('graphWarning.public_pages_inactive')).toMatch(/mentioned and linked profiles/i)
    i18n.global.locale.value = 'zh-CN'
    expect(i18n.global.t('graphWarning.public_pages_inactive')).toContain('提及与链接的资料')
  })
})
