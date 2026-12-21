import { afterEach, beforeEach, describe, expect, it } from 'vitest'
import { enableAutoUnmount, mount } from '@vue/test-utils'
import { createPinia, setActivePinia } from 'pinia'
import { i18n } from '../i18n'
import type { Trace } from '../api/gen/types.gen'
import TraceHeader from './TraceHeader.vue'
import TraceView from './TraceView.vue'
import { PATHS } from '../components/icons'

function trace(over: Partial<Trace> = {}): Trace {
  return {
    v: 3,
    id: 'task1-5',
    task_id: 'task1',
    group_id: 12,
    blueprint_id: 5,
    blueprint_name: 'ad-check',
    version_id: 31,
    version: 3,
    event: 'message',
    trigger: 'auto',
    edited: false,
    started_at: '2026-12-19T10:00:00.120Z',
    duration_ms: 1830,
    outcome: 'ended',
    stopped_folder: false,
    recorded: null,
    labels: [],
    snapshot: {
      v: 1,
      event: 'message',
      chat: { id: -100123, type: 'supergroup' },
      message: {
        id: 42,
        date: 0,
        edit_date: 0,
        text: '排队的那条',
        caption: '',
        entities: null,
        caption_entities: null,
        buttons: null,
        media: null,
        forward_origin: null as never,
        from: { id: 111, name: 'Alice', username: 'alice', is_bot: false, is_premium: false },
        is_automatic_forward: false,
        quote: null,
        reply: null as never,
        sender_chat: null as never,
        via_bot: null as never,
      },
    },
    facts: {},
    profiles: [],
    steps: [{ node_id: 'src', kind: 'event_source', name: '消息源', started_at: '', duration_ms: 0, status: 'ok', port: 'out' }],
    ...over,
  } as Trace
}

const expired = (over: Partial<Trace> = {}) => trace({ outcome: 'expired', kept_for: 'expired', queued_ms: 72_000, duration_ms: 0, version_id: 0, steps: [], ...over })

function mountHeader(t: Trace) {
  return mount(TraceHeader, { props: { trace: t, graph: null }, global: { plugins: [i18n] } })
}

enableAutoUnmount(afterEach)

describe('TraceHeader', () => {
  beforeEach(() => {
    setActivePinia(createPinia())
    i18n.global.locale.value = 'en'
  })

  it('shows how long the task queued beside the start and duration', () => {
    const w = mountHeader(trace({ queued_ms: 42 }))
    expect(w.get('[data-testid="trace-queued"]').text()).toBe('42 ms')
    expect(w.text()).toContain('Queued')
  })

  it('shows an older trace without the new fields as before', () => {
    const w = mountHeader(trace())
    expect(w.find('[data-testid="trace-queued"]').exists()).toBe(false)
    expect(w.find('[data-testid="trace-expired"]').exists()).toBe(false)
    expect(w.get('[data-testid="trace-outcome"]').text()).toContain('Ended normally')
  })

  it('says an expired task was not executed because it queued too long, in a neutral tone', () => {
    const w = mountHeader(expired())
    const v = w.get('[data-testid="trace-outcome"]')
    expect(v.text()).toContain('Expired')
    expect(v.classes()).not.toContain('tone-red')
    expect(w.get('[data-testid="trace-expired"]').text()).toBe('Queued 1 m 12 s, over the limit; not executed')
    expect(w.get('[data-testid="trace-queued"]').text()).toBe('1 m 12 s')
  })

  it('marks an expired task with a neutral clock, not the success check', () => {
    const svg = (html: string) => {
      const el = document.createElementNS('http://www.w3.org/2000/svg', 'svg')
      el.innerHTML = html
      return el.innerHTML
    }
    const icon = (t: Trace) => mountHeader(t).get('[data-testid="trace-outcome"] > svg.icon').element.innerHTML
    expect(icon(expired())).not.toBe(svg(PATHS.check))
    expect(icon(expired())).toBe(svg(PATHS.clock))
    expect(icon(trace())).toBe(svg(PATHS.check))
  })

  it('says it in Chinese', () => {
    i18n.global.locale.value = 'zh-CN'
    const w = mountHeader(expired())
    expect(w.get('[data-testid="trace-outcome"]').text()).toContain('过期放弃')
    expect(w.get('[data-testid="trace-expired"]').text()).toBe('排队 1 m 12 s，超过上限，没有执行')
    expect(w.text()).toContain('排队')
  })

  it('still shows the event snapshot of an expired task, with no steps', () => {
    const w = mount(TraceView, { props: { trace: expired(), graph: null, nodeKinds: null, events: null }, global: { plugins: [i18n], stubs: { BlueprintCanvas: true } } })
    expect(w.text()).toContain('排队的那条')
    expect(w.find('[data-testid="step-0"]').exists()).toBe(false)
  })
})
