import { afterEach, beforeEach, describe, expect, it } from 'vitest'
import { enableAutoUnmount, mount } from '@vue/test-utils'
import { defineComponent, h } from 'vue'
import { i18n } from '../../i18n'
import { canvasKey, type CanvasContext } from '../context'
import NodeShell from './NodeShell.vue'

const HandleStub = defineComponent({ name: 'Handle', setup: (_, { slots }) => () => h('i', { class: 'handle' }, slots.default?.()) })

const CONTEXT: CanvasContext = {
  errorCount: () => 0,
  warningCount: () => 0,
  nodeWarnings: () => [],
  portIssues: () => [],
  upstreamName: () => null,
  ports: () => ({ inputs: [{ name: 'in', kind: 'exec_in' }], outputs: [{ name: 'out', kind: 'exec_out' }] }),
  isValidConnection: () => false,
  dragState: () => null,
  link: () => undefined,
  readonly: () => true,
  walk: () => null,
}

function mountShell(props: Record<string, unknown>, context: Partial<CanvasContext> = {}) {
  return mount(NodeShell, {
    props: { id: 'k1', kind: 'decision', name: '金钱', refName: 'd1', ...props },
    slots: { default: () => '2 questions' },
    global: { plugins: [i18n], provide: { [canvasKey as symbol]: { ...CONTEXT, ...context } }, stubs: { Handle: HandleStub } },
  })
}

enableAutoUnmount(afterEach)

describe('NodeShell', () => {
  beforeEach(() => {
    i18n.global.locale.value = 'en'
  })

  it('shows the description under the name with the full text on hover', () => {
    const text = '看消息里有没有谈钱，谈了就交给后面的条件节点判断是不是广告，再决定删不删'
    const w = mountShell({ description: text })
    const desc = w.get('[data-testid="node-description-k1"]')
    expect(desc.text()).toBe(text)
    expect(desc.attributes('title')).toBe(text)
    const order = [...w.element.children].map((c) => c.className.split(' ')[0])
    expect(order.indexOf('bp-node-desc')).toBe(order.indexOf('bp-node-head') + 1)
    expect(order.indexOf('bp-node-desc')).toBeLessThan(order.indexOf('bp-ports'))
  })

  it('renders no description line when there is none', () => {
    expect(mountShell({}).find('[data-testid="node-description-k1"]').exists()).toBe(false)
    expect(mountShell({ description: '' }).find('.bp-node-desc').exists()).toBe(false)
  })

  it('marks a send node awaiting the owner inside the header, without adding a row', async () => {
    const plain = mountShell({ kind: 'send_message', name: 'Warn', refName: undefined })
    const held = mountShell({ kind: 'send_message', name: 'Warn', refName: undefined }, { pendingSend: (id) => id === 'k1' })
    expect(plain.find('[data-testid="node-pending-k1"]').exists()).toBe(false)
    const mark = held.get('.bp-node-head [data-testid="node-pending-k1"]')
    expect(mark.text()).toContain('Awaiting owner')
    expect(mark.attributes('title')).toBe('Awaiting the owner: sends nothing when it runs')
    const rows = (w: typeof plain) => [...w.element.children].map((c) => c.className)
    expect(rows(held)).toEqual(rows(plain))
    i18n.global.locale.value = 'zh-CN'
    await held.vm.$nextTick()
    expect(mark.text()).toContain('待群主启用')
  })

  it('does not mark a node the host does not name', () => {
    expect(mountShell({}, { pendingSend: () => false }).find('[data-testid="node-pending-k1"]').exists()).toBe(false)
  })
})
