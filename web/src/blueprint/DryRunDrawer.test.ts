import { afterEach, beforeEach, describe, expect, it } from 'vitest'
import { enableAutoUnmount, mount } from '@vue/test-utils'
import { defineComponent, h } from 'vue'
import { i18n } from '../i18n'
import type { Graph, Step, Trace } from '../api/gen/types.gen'
import DryRunDrawer from './DryRunDrawer.vue'

const Drawer = defineComponent({
  name: 'NDrawer',
  props: { show: Boolean, width: String, showMask: { type: [Boolean, String], default: true } },
  setup(props, { slots }) {
    return () => (props.show ? h('div', { 'data-testid': 'drawer', 'data-width': props.width, 'data-mask': String(props.showMask) }, slots.default?.()) : null)
  },
})
const Content = defineComponent({
  name: 'NDrawerContent',
  setup(_, { slots }) {
    return () => h('div', [slots.header?.(), slots.default?.()])
  },
})

const GRAPH: Graph = { schema: 2, nodes: [], edges: [] }

function trace(steps: Step[], outcome: Trace['outcome'] = 'ended'): Trace {
  return {
    v: 3,
    id: 'dry-1',
    task_id: 'dry',
    group_id: 12,
    blueprint_id: 5,
    blueprint_name: 'ad-check',
    version_id: 31,
    version: 3,
    event: 'message',
    trigger: 'dry_run',
    edited: false,
    edit_date: '',
    started_at: '2026-12-19T10:00:00.120Z',
    duration_ms: 10,
    outcome,
    stopped_folder: false,
    recorded: '',
    labels: [],
    snapshot: null as unknown as Trace['snapshot'],
    facts: null as unknown as Trace['facts'],
    profiles: [],
    steps,
  }
}

const STEPS: Step[] = [
  { node_id: 'src', kind: 'event_source', name: '消息源', started_at: '', duration_ms: 0, status: 'ok', port: 'out' },
  { node_id: 'del', kind: 'delete_message', name: '删除', started_at: '', duration_ms: 0, status: 'failed', port: null, error: { category: 'action', reason: 'forbidden' } },
]

function mountDrawer(props: Partial<{ trace: Trace; stale: boolean }> = {}) {
  return mount(DryRunDrawer, {
    props: { show: true, trace: trace(STEPS, 'failed'), graph: GRAPH, ...props },
    global: { plugins: [i18n], stubs: { NDrawer: Drawer, Drawer, NDrawerContent: Content, DrawerContent: Content } },
  })
}

enableAutoUnmount(afterEach)

describe('DryRunDrawer', () => {
  beforeEach(() => {
    i18n.global.locale.value = 'en'
    Element.prototype.scrollIntoView = () => {}
  })

  it('opens narrow without a mask and widens on demand', async () => {
    const w = mountDrawer()
    const d = w.get('[data-testid="drawer"]')
    expect(d.attributes('data-width')).toBe('min(480px, 100vw)')
    expect(d.attributes('data-mask')).toBe('false')
    const btn = w.get('[data-testid="dry-run-widen"]')
    expect(btn.attributes('aria-label')).toBe('Widen to the full view')
    expect(btn.attributes('aria-pressed')).toBe('false')
    await btn.trigger('click')
    expect(w.get('[data-testid="drawer"]').attributes('data-width')).toBe('max(70vw, min(100vw, 760px))')
    expect(w.get('[data-testid="dry-run-widen"]').attributes('aria-label')).toBe('Back to the narrow view')
  })

  it('marks a result that is out of date', () => {
    expect(mountDrawer().find('[data-testid="dry-run-stale"]').exists()).toBe(false)
    const w = mountDrawer({ stale: true })
    const badge = w.get('[data-testid="dry-run-stale"]')
    expect(badge.text()).toBe('Out of date')
    expect(badge.attributes('title')).toContain('graph changed')
    expect(badge.classes()).toContain('tone-warning')
  })

  it('tells the page which node a focused step belongs to', async () => {
    const w = mountDrawer()
    await w.findAll('.tv-step-title')[0].trigger('focus')
    expect(w.emitted('locate')).toEqual([['src']])
  })

  it('jumps to the failed step from the verdict', async () => {
    const w = mountDrawer()
    await w.get('[data-testid="trace-show-failed"]').trigger('click')
    expect(w.emitted('locate')).toEqual([['del']])
    expect(w.get('[data-testid="step-1"]').classes()).toContain('focused')
  })
})
