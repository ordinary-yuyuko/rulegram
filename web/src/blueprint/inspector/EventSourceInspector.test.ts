import { afterEach, beforeEach, describe, expect, it } from 'vitest'
import { enableAutoUnmount, mount } from '@vue/test-utils'
import { i18n } from '../../i18n'
import { defaultSourceConfig, type EventKind } from '../config'
import EventSourceInspector from './EventSourceInspector.vue'

function mountInspector(event: EventKind) {
  return mount(EventSourceInspector, { props: { config: defaultSourceConfig(event) }, global: { plugins: [i18n] } })
}

const switches = (w: ReturnType<typeof mountInspector>) => w.findAll('input.rg-switch').map((i) => i.attributes('data-testid'))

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

  it('shows the switches of each event', () => {
    expect(switches(mountInspector('message'))).toEqual([
      'source-edits',
      'source-exclude-admins',
      'source-exclude-bots',
      'source-exclude-channel_forwards',
      'source-sender_profile',
    ])
    expect(switches(mountInspector('member_join'))).toEqual(['source-exclude-bots', 'source-exclude-added_by_admins', 'source-sender_profile'])
    expect(mountInspector('message').find('[data-testid="source-join-request-hint"]').exists()).toBe(false)
  })

  it('has no switches for join requests and shows the permission hint', () => {
    const w = mountInspector('join_request')
    expect(switches(w)).toEqual([])
    expect(w.get('[data-testid="source-join-request-hint"]').text()).toContain('Invite users')
  })

  it('resets to the join request defaults', async () => {
    const w = mountInspector('message')
    await w.get('[data-testid="source-event-join_request"]').trigger('click')
    expect(w.emitted('update')![0][0]).toEqual({ event: 'join_request' })
  })
})
