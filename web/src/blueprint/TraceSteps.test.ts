import { afterEach, beforeEach, describe, expect, it } from 'vitest'
import { enableAutoUnmount, mount } from '@vue/test-utils'
import { i18n } from '../i18n'
import type { ActionRecipient, ActionStep, Attempt, Step, Trace } from '../api/gen/types.gen'
import TraceAttempts from './TraceAttempts.vue'
import TraceSteps from './TraceSteps.vue'
import { dateTime } from '../format'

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

function actionStep(action: ActionStep): Step {
  return { node_id: 'a1', kind: action.action, name: '', started_at: '2026-12-19T10:00:05.000Z', duration_ms: 1200, status: 'ok', port: 'out', action }
}

function action(over: Partial<ActionStep>): ActionStep {
  return {
    action: 'ban',
    delete_after: null,
    effective: '',
    error: null as unknown as ActionStep['error'],
    mentions: null,
    message_id: null,
    raw: '',
    reads: null,
    reason: '',
    recipients: null,
    reply_to: null,
    result: 'ok',
    seconds: null,
    target: null as unknown as ActionStep['target'],
    text: '',
    truncated: false,
    ...over,
  }
}

function actionTrace(a: ActionStep): Trace {
  const base = trace(null)
  return { ...base, steps: [base.steps![0], actionStep(a)] }
}

const recipient = (id: number, attempts: Attempt[] | null): ActionRecipient => ({ id, name: `admin ${id}`, merged: 0, reason: '', result: 'ok', attempts })

describe('TraceSteps waiting for the rate limit', () => {
  beforeEach(() => {
    i18n.global.locale.value = 'en'
  })

  function limitWaitTrace(attempts: Attempt[] | null): Trace {
    const t = trace(attempts)
    t.outcome = 'failed'
    t.steps![1] = { ...t.steps![1], status: 'failed', port: null, error: { category: 'timeout', reason: 'limit_wait' } }
    return t
  }

  it('says the step timed out waiting for the rate limit and has no attempts', () => {
    const w = mountSteps(limitWaitTrace(null))
    const err = w.get('[data-testid="step-1"] [data-testid="step-error"]').text()
    expect(err).toContain('Timed out · Timed out waiting for the rate limit')
    expect(err).toContain('limit_wait')
    expect(w.find('[data-testid="attempts-1"]').exists()).toBe(false)
  })

  it('names an attempt that stopped at the rate limit', () => {
    const w = mountSteps(limitWaitTrace([at({ outcome: 'limit_wait', requests: 1, waited_ms: 2500 })]))
    const box = w.get('[data-testid="attempts-1"]')
    expect(box.findAll('thead th').map((th) => th.text())).toContain('Rate limit wait')
    const row = box.get('tbody tr')
    expect(row.text()).toContain('Timed out waiting for the rate limit')
    expect(row.text()).toContain('2.50 s')
  })

  it('shows Chinese text', () => {
    i18n.global.locale.value = 'zh-CN'
    const w = mountSteps(limitWaitTrace(null))
    expect(w.get('[data-testid="step-1"] [data-testid="step-error"]').text()).toContain('等限流超时')
  })
})

describe('TraceSteps action attempts', () => {
  beforeEach(() => {
    i18n.global.locale.value = 'en'
  })

  it('lists the attempts of an action step without a requests column', () => {
    const w = mountSteps(actionTrace(action({ attempts: [at({ outcome: 'telegram_rate_limited', requests: undefined, retry_after_ms: 1000 }), at({ requests: undefined })] })))
    const box = w.get('[data-testid="action-1-attempts"]')
    expect(box.findAll('thead th').map((th) => th.text())).toEqual(['#', 'Started', 'Took', 'Result', 'retry-after'])
    const rows = box.findAll('tbody tr')
    expect(rows).toHaveLength(2)
    expect(rows[0].text()).toContain('Rate limited by Telegram')
    expect(rows[0].text()).toContain('1.00 s')
    expect(rows[1].text()).toContain('Succeeded')
  })

  it('shows the stop line of an action that ran out of retries', () => {
    const w = mountSteps(
      actionTrace(
        action({
          result: 'rate_limited',
          reason: 'rate_limited',
          attempts: [at({ outcome: 'telegram_rate_limited', requests: undefined }), at({ outcome: 'telegram_rate_limited', requests: undefined }), at({ outcome: 'telegram_rate_limited', requests: undefined, stop: 'retries_exhausted' })],
        }),
      ),
    )
    const box = w.get('[data-testid="action-1-attempts"]')
    expect(box.findAll('tbody tr')).toHaveLength(3)
    expect(box.get('[data-testid="attempts-stop"]').text()).toBe('Not tried again: no retries left')
  })

  it('gives every admin of a DM its own attempts', async () => {
    const w = mountSteps(
      actionTrace(
        action({
          action: 'dm_admins',
          text: 'hi',
          recipients: [
            recipient(7, [at({ outcome: 'telegram_rate_limited', requests: undefined, retry_after_ms: 3000 }), at({ requests: undefined, duration_ms: 95 })]),
            recipient(8, [at({ requests: undefined, duration_ms: 64 })]),
            recipient(9, null),
          ],
        }),
      ),
    )
    expect(w.find('[data-testid="action-1-attempts"]').exists()).toBe(false)

    const first = w.get('[data-testid="action-1-recipient-7-attempts"]')
    const rows = first.findAll('tbody tr')
    expect(rows).toHaveLength(2)
    expect(rows[0].text()).toContain('Rate limited by Telegram')
    expect(rows[0].text()).toContain('3.00 s')
    expect(rows[1].text()).toContain('95 ms')
    expect(first.findAll('thead th').map((th) => th.text())).not.toContain('Requests')

    const second = w.get('[data-testid="action-1-recipient-8-attempts"]')
    expect(second.find('table').exists()).toBe(false)
    await second.get('[data-testid="attempts-toggle"]').trigger('click')
    expect(second.findAll('tbody tr')).toHaveLength(1)
    expect(second.get('tbody tr').text()).toContain('64 ms')

    expect(w.find('[data-testid="action-1-recipient-9-attempts"]').exists()).toBe(false)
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

describe('TraceSteps quota used up', () => {
  beforeEach(() => {
    i18n.global.locale.value = 'en'
  })

  function quotaTrace(resetAt?: string): Trace {
    const t = trace(null)
    t.outcome = 'failed'
    const step = t.steps![1]
    t.steps![1] = {
      ...step,
      status: 'failed',
      port: null,
      error: { category: 'quota', reason: 'quota_exhausted' },
      decision: { ...step.decision!, requests: 0, input_tokens: null, output_tokens: null, ...(resetAt ? { quota_reset_at: resetAt } : {}) },
    }
    return t
  }

  it('says the quota is used up and when it resets', () => {
    const resetAt = '2026-12-28T00:00:00Z'
    const w = mountSteps(quotaTrace(resetAt))
    const err = w.get('[data-testid="step-1"] [data-testid="step-error"]').text()
    expect(err).toContain('Quota used up')
    expect(err).toContain('quota_exhausted')
    expect(w.get('[data-testid="step-1-quota-reset"]').text()).toBe(`resets ${dateTime(resetAt)}`)
  })

  it('leaves out the reset time when there is none', () => {
    const w = mountSteps(quotaTrace())
    expect(w.get('[data-testid="step-1"] [data-testid="step-error"]').text()).toContain('Quota used up')
    expect(w.find('[data-testid="step-1-quota-reset"]').exists()).toBe(false)
  })

  it('shows Chinese text', () => {
    i18n.global.locale.value = 'zh-CN'
    const resetAt = '2026-12-28T00:00:00Z'
    const w = mountSteps(quotaTrace(resetAt))
    expect(w.get('[data-testid="step-1"] [data-testid="step-error"]').text()).toContain('额度已用完')
    expect(w.get('[data-testid="step-1-quota-reset"]').text()).toBe(`${dateTime(resetAt)} 重置`)
  })
})
