import { afterEach, beforeEach, describe, expect, it } from 'vitest'
import { enableAutoUnmount, flushPromises, mount } from '@vue/test-utils'
import { defineComponent, h } from 'vue'
import { i18n } from '../../i18n'
import { canvasKey, ICON, type CanvasContext } from '../context'
import ExprInput from '../ExprInput.vue'
import KVNode from '../nodes/KVNode.vue'
import { OPTIONS } from '../ports.fixture'
import { mergeConditions, portLookup, portTable } from '../ports'
import KVInspector from './KVInspector.vue'

const LIMITS = { kv_max_wait_min: 2, kv_max_wait_max: 45 }

function mountInspector(kind: 'kv_read' | 'kv_write', config: Record<string, unknown>, extra: Record<string, unknown> = {}) {
  return mount(KVInspector, { props: { kind, config, limits: LIMITS, ...extra }, global: { plugins: [i18n] }, attachTo: document.body })
}

const last = (w: ReturnType<typeof mountInspector>) => w.emitted('update')!.at(-1)![0] as Record<string, unknown>

const HandleStub = defineComponent({
  name: 'Handle',
  props: { id: { type: String, default: '' } },
  setup: (props, { slots }) => () => h('i', { class: 'handle', 'data-port': props.id }, slots.default?.()),
})

function mountNode(kind: 'kv_read' | 'kv_write', command: string, ctx: Partial<CanvasContext> = {}) {
  const context: CanvasContext = {
    errorCount: () => 0,
    warningCount: () => 0,
    nodeWarnings: () => [],
    portIssues: () => [],
    upstreamName: () => null,
    ports: () => ({ inputs: [], outputs: [] }),
    isValidConnection: () => false,
    dragState: () => null,
    link: () => undefined,
    readonly: () => true,
    walk: () => null,
    ...ctx,
  }
  return mount(KVNode, {
    props: { id: 'w1', type: kind, data: { name: '', ref: 'kvdb1', config: { command, max_wait: 10 } }, selected: false } as never,
    global: { plugins: [i18n], provide: { [canvasKey as symbol]: context }, stubs: { Handle: HandleStub } },
  })
}

enableAutoUnmount(afterEach)

describe('KVInspector', () => {
  beforeEach(() => {
    i18n.global.locale.value = 'en'
  })

  it('edits the command in template mode and the node gains a data input once the check names src.sender', async () => {
    const w = mountInspector('kv_write', { command: '', max_wait: 10 })
    await flushPromises()
    const input = w.getComponent(ExprInput)
    expect(input.props('template')).toBe(true)
    expect(w.get('[data-testid="kv-command"]').classes()).toContain('template')
    const command = 'INCR warn:{{ src.sender.id }}'
    input.vm.$emit('update:modelValue', command)
    expect(last(w)).toEqual({ command, max_wait: 10 })
    expect(w.get('[data-testid="kv-command-hint"]').text()).toContain('valkey-cli')

    const table = portTable(OPTIONS)
    const node = { id: 'w1', type: 'kv_write', data: { ref: 'kvdb1', config: { command, max_wait: 10 } } }
    const before = portLookup([node], table, { inputs: new Map(), edges: [] })
    expect(before('w1')!.inputs.map((p) => p.name)).toEqual(['in'])
    const inputs = mergeConditions(new Map(), { w1: { inputs: [{ port: 'src.sender', node: 'src', var: 'sender', type: 'participant', from: 10, to: 29 }] } })
    const after = portLookup([node], table, { inputs, edges: [] })
    expect(after('w1')!.inputs.map((p) => [p.name, p.type])).toEqual([
      ['in', undefined],
      ['src.sender', 'participant'],
    ])
    const n = mountNode('kv_write', command, { ports: (id) => after(id)! })
    expect(n.findAll('.handle').map((x) => x.attributes('data-port'))).toEqual(['in', 'src.sender', 'out', 'result'])
    expect(n.get('.bp-port-cell.in .bp-port-label.mono').text()).toBe('src.sender')
  })

  it('takes the range of the longest wait from the limits', async () => {
    const w = mountInspector('kv_read', { command: 'GET a', max_wait: 10 })
    const wait = w.get('[data-testid="kv-max-wait"]')
    expect(wait.attributes('min')).toBe('2')
    expect(wait.attributes('max')).toBe('45')
    expect((wait.element as HTMLInputElement).value).toBe('10')
    expect(w.get('[data-testid="kv-max-wait-hint"]').text()).toContain('2–45')
    await wait.setValue('30')
    expect(last(w)).toEqual({ command: 'GET a', max_wait: 30 })
  })

  it('puts the max wait errors under the max wait', () => {
    const w = mountInspector('kv_read', { command: 'GET a', max_wait: 99 }, { issues: [{ path: 'config/max_wait', code: 'out_of_range' }] })
    expect(w.get('[data-testid="kv-max-wait"]').attributes('aria-invalid')).toBe('true')
    expect(w.get('[data-testid="kv-max-wait-issues"]').text()).toContain('Out of the allowed range')
  })

  it('lists only the read commands on a read KV node', async () => {
    const w = mountInspector('kv_read', { command: '', max_wait: 10 })
    const box = w.get('[data-testid="kv-commands"]')
    const names = box.findAll('tbody tr td:first-child').map((td) => td.text())
    expect(names).toEqual(['GET', 'EXISTS', 'TTL', 'SISMEMBER', 'SCARD', 'HGET', 'HEXISTS', 'HLEN'])
    expect(box.text()).not.toContain('SET')
    expect(w.find('[data-testid="kv-presence-note"]').exists()).toBe(false)
  })

  it('lists only the write commands on a write KV node and says to keep yes or no in whether a key is there', () => {
    const w = mountInspector('kv_write', { command: '', max_wait: 10 })
    const names = w.get('[data-testid="kv-commands"]').findAll('tbody tr td:first-child').map((td) => td.text())
    expect(names).toContain('SET')
    expect(names).toContain('HINCRBY')
    expect(names).not.toContain('GET')
    expect(names).not.toContain('HGET')
    expect(w.get('[data-testid="kv-presence-note"]').text()).toContain('SADD')
  })

  it('shows the command errors with the slice and the warnings under the command', async () => {
    const w = mountInspector(
      'kv_write',
      { command: 'SET a', max_wait: 10 },
      {
        issues: [{ path: 'config/command', code: 'kv_arity', from: 0, to: 5 }],
        warnings: [
          { path: 'config/command', code: 'group_kv_disabled' },
          { path: 'config/command', code: 'kv_key_free_text' },
        ],
      },
    )
    await flushPromises()
    expect(w.get('[data-testid="kv-command-issues"]').text()).toContain('wrong number of arguments')
    expect(w.get('[data-testid="kv-command-issues"] [data-testid="issue-slice"]').text()).toBe('SET a')
    expect(w.get('[data-testid="kv-command-warnings"]').findAll('li')).toHaveLength(2)
  })

  it('disables both fields when read-only', async () => {
    const w = mountInspector('kv_read', { command: 'GET a', max_wait: 10 }, { readonly: true })
    await flushPromises()
    expect(w.getComponent(ExprInput).props('readonly')).toBe(true)
    expect(w.get('[data-testid="kv-max-wait"]').attributes('disabled')).toBeDefined()
  })

  it('shows Chinese text', () => {
    i18n.global.locale.value = 'zh-CN'
    const w = mountInspector('kv_write', { command: '', max_wait: 10 })
    expect(w.text()).toContain('最长等待')
    expect(w.text()).toContain('能用的命令')
    expect(w.text()).not.toMatch(/数据库|存储|配额|超时/)
  })
})

describe('KVNode', () => {
  beforeEach(() => {
    i18n.global.locale.value = 'en'
  })

  it('shows the start of the command and has its own icon for read and write', () => {
    expect(ICON.kv_read).not.toBe(ICON.kv_write)
    const command = 'SET note:{{ src.sender.id }}\n"{{ src.sender.name }} said hi" EX 600'
    const w = mountNode('kv_write', command)
    const summary = w.get('[data-testid="node-command-w1"]')
    expect(summary.text()).toBe('SET note:{{ src.sender.id }} "{{ src.sender.name }} said hi" EX 600')
    expect(summary.attributes('title')).toBe(command)
    expect(summary.classes()).toContain('mono')
    expect(w.get('.bp-node').classes()).toContain('cat-data')
  })

  it('says the command is empty when there is none', () => {
    const w = mountNode('kv_read', '')
    expect(w.find('[data-testid="node-command-w1"]').exists()).toBe(false)
    expect(w.get('[data-testid="node-command-empty-w1"]').text()).toBe('No command yet')
  })
})
