import { afterEach, beforeEach, describe, expect, it } from 'vitest'
import { enableAutoUnmount, mount } from '@vue/test-utils'
import type { BlueprintEvent } from '../../api/gen/types.gen'
import { i18n } from '../../i18n'
import { defaultSourceConfig, type EventKind } from '../config'
import EventSourceInspector from './EventSourceInspector.vue'

const EVENT_OPTIONS: BlueprintEvent[] = [
  { event: 'message', blocks: [], default_blocks: [], vars: [], config_fields: ['edits', 'exclude', 'sender_profile', 'references', 'public_pages', 'images', 'personal_channel'] },
  { event: 'member_join', blocks: [], default_blocks: [], vars: [], config_fields: ['exclude', 'sender_profile', 'references', 'public_pages', 'personal_channel'] },
  { event: 'join_request', blocks: [], default_blocks: [], vars: [], config_fields: ['references', 'public_pages', 'personal_channel'] },
]

function mountInspector(event: EventKind, events: BlueprintEvent[] = EVENT_OPTIONS) {
  return mount(EventSourceInspector, { props: { config: defaultSourceConfig(event), events }, global: { plugins: [i18n] } })
}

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
})
