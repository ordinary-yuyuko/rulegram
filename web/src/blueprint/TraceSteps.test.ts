import { afterEach, beforeEach, describe, expect, it } from 'vitest'
import { enableAutoUnmount, mount } from '@vue/test-utils'
import { i18n } from '../i18n'
import type { Attempt, Step, Trace } from '../api/gen/types.gen'
import TraceAttempts from './TraceAttempts.vue'
import TraceSteps from './TraceSteps.vue'

function decisionStep(attempts: Attempt[] | null): Step {
  return {
    node_id: 'k1',
    kind: 'decision',
    name: '金钱',
    started_at: '2026-12-19T10:00:00.200Z',
    duration_ms: 4200,
    status: 'ok',
    port: 'out',
    decision: {
      llm_upstream: { kind: 'platform', id: 3, name: 'Jev' },
      images: null as unknown as NonNullable<Step['decision']>['images'],
      model: 'jev-1',
      key_type: 'platform',
      requests: 3,
      input_tokens: 321,
      output_tokens: 12,
      material: {},
      answers: {},
      missing: null,
      response: null,
      response_truncated: false,
      attempts,
    },
  }
}

function trace(attempts: Attempt[] | null): Trace {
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
    edit_date: '',
    started_at: '2026-12-19T10:00:00.120Z',
    duration_ms: 4300,
    outcome: 'ended',
    stopped_folder: false,
    recorded: '',
    labels: [],
    snapshot: null as unknown as Trace['snapshot'],
    facts: null as unknown as Trace['facts'],
    profiles: [],
    steps: [
      { node_id: 'src', kind: 'event_source', name: '消息源', started_at: '', duration_ms: 0, status: 'ok', port: 'out' },
      decisionStep(attempts),
    ],
  }
}

const at = (over: Partial<Attempt>): Attempt => ({ started_at: '2026-12-19T10:00:00.200Z', duration_ms: 820, outcome: 'ok', requests: 1, ...over })

const THREE: Attempt[] = [
  at({ outcome: 'rate_limited', retry_after_ms: 2000 }),
  at({ started_at: '2026-12-19T10:00:03.020Z', duration_ms: 1310, outcome: 'upstream_error' }),
  at({ started_at: '2026-12-19T10:00:05.400Z', duration_ms: 640, outcome: 'upstream_error', stop: 'retries_exhausted' }),
]

function mountSteps(t: Trace) {
  return mount(TraceSteps, { props: { trace: t, graph: null, selected: null }, global: { plugins: [i18n] } })
}

enableAutoUnmount(afterEach)

describe('TraceSteps attempts', () => {
  beforeEach(() => {
    i18n.global.locale.value = 'en'
  })

  it('lists every attempt of a decision step in a small table', () => {
    const w = mountSteps(trace(THREE))
    const box = w.get('[data-testid="attempts-1"]')
    const rows = box.findAll('tbody tr')
    expect(rows).toHaveLength(3)
    expect(rows[0].text()).toContain('1')
    expect(rows[0].text()).toContain('820 ms')
    expect(rows[0].text()).toContain('Rate limited or overloaded')
    expect(rows[0].text()).toContain('2.00 s')
    expect(rows[1].text()).toContain('1.31 s')
    expect(rows[1].text()).toContain('Upstream error')
    expect(box.findAll('thead th').map((th) => th.text())).toEqual(['#', 'Started', 'Took', 'Result', 'Requests', 'retry-after'])
  })

  it('says why it did not try again when the last attempt stopped', () => {
    const w = mountSteps(trace(THREE))
    expect(w.get('[data-testid="attempts-1"] [data-testid="attempts-stop"]').text()).toBe('Not tried again: no retries left')
  })

  it('says when the wait was longer than the task had left', () => {
    const w = mountSteps(trace([at({ outcome: 'rate_limited', retry_after_ms: 60_000, stop: 'wait_exceeds_deadline' })]))
    const box = w.get('[data-testid="attempts-1"]')
    expect(box.find('table').exists()).toBe(true)
    expect(box.get('[data-testid="attempts-stop"]').text()).toBe('Not tried again: the wait is longer than the task has left')
  })

  it('folds a single successful attempt into one line that opens to the table', async () => {
    const w = mountSteps(trace([at({ requests: 2 })]))
    const box = w.get('[data-testid="attempts-1"]')
    expect(box.find('table').exists()).toBe(false)
    const toggle = box.get('[data-testid="attempts-toggle"]')
    expect(toggle.text()).toBe('1 attempt')
    expect(toggle.attributes('aria-expanded')).toBe('false')
    await toggle.trigger('click')
    expect(toggle.attributes('aria-expanded')).toBe('true')
    const rows = box.findAll('tbody tr')
    expect(rows).toHaveLength(1)
    expect(rows[0].text()).toContain('Succeeded')
    expect(rows[0].text()).toContain('2')
    expect(box.find('[data-testid="attempts-stop"]').exists()).toBe(false)
  })

  it('writes on the folded line how long a single attempt waited for the rate limit', () => {
    const w = mountSteps(trace([at({ waited_ms: 1500 })]))
    expect(w.get('[data-testid="attempts-1"] [data-testid="attempts-toggle"]').text()).toBe('1 attempt · waited 1.50 s for the rate limit')
  })

  it('has the rate limit column only when an attempt waited', () => {
    const plain = mountSteps(trace(THREE))
    expect(plain.get('[data-testid="attempts-1"]').findAll('thead th').map((th) => th.text())).not.toContain('Rate limit wait')

    const waited = mountSteps(trace([at({ outcome: 'rate_limited', waited_ms: 300 }), at({ outcome: 'ok' })]))
    const box = waited.get('[data-testid="attempts-1"]')
    expect(box.findAll('thead th').map((th) => th.text())).toContain('Rate limit wait')
    const rows = box.findAll('tbody tr')
    expect(rows[0].text()).toContain('300 ms')
    expect(rows[1].findAll('td')[3].text()).toBe('—')
  })

  it('shows nothing for a decision step without attempts', () => {
    expect(mountSteps(trace(null)).find('[data-testid="attempts-1"]').exists()).toBe(false)
    expect(mountSteps(trace([])).find('[data-testid="attempts-1"]').exists()).toBe(false)
  })

  it('shows the code itself for an outcome it has no text for', () => {
    const w = mountSteps(trace([at({ outcome: 'brand_new_code', stop: 'retries_exhausted' })]))
    expect(w.get('[data-testid="attempts-1"] tbody tr').text()).toContain('brand_new_code')
  })

  it('shows Chinese text', () => {
    i18n.global.locale.value = 'zh-CN'
    const w = mountSteps(trace(THREE))
    expect(w.get('[data-testid="attempts-1"] [data-testid="attempts-stop"]').text()).toBe('没有再试：重试次数用完')
  })
})

describe('TraceAttempts', () => {
  beforeEach(() => {
    i18n.global.locale.value = 'en'
  })

  it('leaves out the requests column when asked to', () => {
    const w = mount(TraceAttempts, {
      props: { attempts: [at({ outcome: 'telegram_rate_limited', requests: undefined, retry_after_ms: 1000 }), at({ requests: undefined })], requests: false, category: 'action' },
      global: { plugins: [i18n] },
    })
    expect(w.findAll('thead th').map((th) => th.text())).toEqual(['#', 'Started', 'Took', 'Result', 'retry-after'])
    expect(w.findAll('tbody tr')[0].text()).toContain('Rate limited by Telegram')
  })
})
