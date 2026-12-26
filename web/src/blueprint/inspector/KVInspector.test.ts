import { afterEach, beforeEach, describe, expect, it } from 'vitest'
import { enableAutoUnmount, flushPromises, mount } from '@vue/test-utils'
import { defineComponent, h } from 'vue'
import { i18n } from '../../i18n'
import { canvasKey, ICON, type CanvasContext } from '../context'
import ExprInput from '../ExprInput.vue'
import { changeOp, joinAmount, opsFor, splitAmount } from '../kvOps'
import KVNode from '../nodes/KVNode.vue'
import { OPTIONS } from '../../testing/ports.fixture'
import { mergeConditions, portLookup, portTable } from '../ports'
import KVInspector from './KVInspector.vue'

const LIMITS = { kv_max_wait_min: 2, kv_max_wait_max: 45 }

function mountInspector(kind: 'kv_read' | 'kv_write', config: Record<string, unknown>, extra: Record<string, unknown> = {}) {
  return mount(KVInspector, { props: { kind, config, limits: LIMITS, ...extra }, global: { plugins: [i18n] }, attachTo: document.body })
}

const last = (w: ReturnType<typeof mountInspector>) => w.emitted('update')!.at(-1)![0] as Record<string, unknown>
const input = (w: ReturnType<typeof mountInspector>, testid: string) => w.findAllComponents(ExprInput).find((c) => c.attributes('data-testid') === testid)!

const HandleStub = defineComponent({
  name: 'Handle',
  props: { id: { type: String, default: '' } },
  setup: (props, { slots }) => () => h('i', { class: 'handle', 'data-port': props.id }, slots.default?.()),
})

function mountNode(kind: 'kv_read' | 'kv_write', config: Record<string, unknown>, ctx: Partial<CanvasContext> = {}) {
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
    props: { id: 'w1', type: kind, data: { name: '', ref: 'kvdb1', config }, selected: false } as never,
    global: { plugins: [i18n], provide: { [canvasKey as symbol]: context }, stubs: { Handle: HandleStub } },
  })
}

enableAutoUnmount(afterEach)

describe('kvOps', () => {
  it('keeps the fields both ops use and drops the rest when the op changes', () => {
    expect(changeOp({ op: 'set', key: 'k', value: 'v', if: 'absent', expiry: 'seconds', expires_in: '60', max_wait: 5 }, 'hash_set')).toEqual({ op: 'hash_set', key: 'k', field: '', value: 'v', max_wait: 5 })
    expect(changeOp({ op: 'hash_set', key: 'k', field: 'f', value: 'v', max_wait: 10 }, 'incr')).toEqual({ op: 'incr', key: 'k', amount: '1', max_wait: 10 })
    expect(changeOp({ op: 'get', key: 'k', max_wait: 10 }, 'set')).toEqual({ op: 'set', key: 'k', value: '', if: 'always', expiry: 'clear', max_wait: 10 })
    expect(changeOp({ op: 'set_add', key: 'k', member: 'm', max_wait: 10 }, 'set_has')).toEqual({ op: 'set_has', key: 'k', member: 'm', max_wait: 10 })
  })

  it('splits a signed amount into add or take away and joins it back', () => {
    for (const a of ['1', '-1', '25', '-{{ src.sender.id }}', '{{ n }}', '-', '', '--3']) expect(joinAmount(splitAmount(a))).toBe(a)
    expect(splitAmount('-5')).toEqual({ dec: true, n: '5' })
    expect(splitAmount(undefined)).toEqual({ dec: false, n: '1' })
  })

  it('splits the ops into single value, set and table for each node kind', () => {
    expect(opsFor(false, 'value')).toEqual(['get', 'exists', 'ttl'])
    expect(opsFor(false, 'hash')).toEqual(['hash_get', 'hash_has', 'hash_size'])
    expect(opsFor(true, 'value')).toEqual(['set', 'delete', 'incr', 'expire', 'persist'])
    expect(opsFor(true, 'set')).toEqual(['set_add', 'set_remove'])
  })
})

describe('KVInspector', () => {
  beforeEach(() => {
    i18n.global.locale.value = 'en'
  })

  it('edits the key as a template and the node gains a data input once the check names src.sender', async () => {
    const w = mountInspector('kv_write', { op: 'incr', key: '', amount: '1', max_wait: 10 })
    await flushPromises()
    const key = input(w, 'kv-key')
    expect(key.props('template')).toBe(true)
    expect(w.get('[data-testid="kv-key"]').classes()).toContain('template')
    key.vm.$emit('update:modelValue', 'warn:{{ src.sender.id }}')
    const config = { op: 'incr', key: 'warn:{{ src.sender.id }}', amount: '1', max_wait: 10 }
    expect(last(w)).toEqual(config)
    expect(w.text()).not.toMatch(/valkey/i)

    const table = portTable(OPTIONS)
    const node = { id: 'w1', type: 'kv_write', data: { ref: 'kvdb1', config } }
    const inputs = mergeConditions(new Map(), { w1: { inputs: [{ port: 'src.sender', node: 'src', var: 'sender', type: 'participant', from: 5, to: 24 }] } })
    const after = portLookup([node], table, { inputs, edges: [] })
    const n = mountNode('kv_write', config, { ports: (id) => after(id)! })
    expect(n.findAll('.handle').map((x) => x.attributes('data-port'))).toEqual(['in', 'src.sender', 'out', 'result'])
  })

  it('shows only the read ops on a read node, grouped, with the command name as small help', () => {
    const w = mountInspector('kv_read', { op: 'get', key: 'a', max_wait: 10 })
    const select = w.get('[data-testid="kv-op"]')
    expect(select.findAll('optgroup').map((g) => g.attributes('label'))).toEqual(['String', 'Set', 'Hash'])
    expect(select.findAll('option').map((o) => o.attributes('value'))).toEqual(['get', 'exists', 'ttl', 'set_has', 'set_size', 'hash_get', 'hash_has', 'hash_size'])
    expect(w.get('[data-testid="kv-op-hint"] code').text()).toBe('GET')
    expect(w.find('[data-testid="kv-presence-note"]').exists()).toBe(false)
    expect(w.get('[data-testid="kv-result"]').findAll('dt').map((d) => d.text())).toEqual(['exists', 'value', 'number', 'bool'])
  })

  it('changes the op, keeps the key and drops the fields the new op does not use', async () => {
    const w = mountInspector('kv_write', { op: 'set_add', key: 'seen', member: '{{ src.sender.id }}', max_wait: 10 })
    await w.get('[data-testid="kv-op"]').setValue('hash_set')
    expect(last(w)).toEqual({ op: 'hash_set', key: 'seen', field: '', value: '', max_wait: 10 })
  })

  it('shows only the fields of the op', () => {
    const w = mountInspector('kv_write', { op: 'hash_incr', key: 'k', field: 'f', amount: '1', max_wait: 10 })
    expect(w.findAll('[data-testid^="kv-field-"]').map((f) => f.attributes('data-testid'))).toEqual(['kv-field-key', 'kv-field-field', 'kv-field-amount'])
    expect(w.get('[data-testid="kv-op-hint"] code').text()).toBe('HINCRBY')
  })

  it('stores take away as a negative amount', async () => {
    const w = mountInspector('kv_write', { op: 'incr', key: 'k', amount: '3', max_wait: 10 })
    expect(w.get('[data-testid="kv-inc"]').attributes('aria-checked')).toBe('true')
    await w.get('[data-testid="kv-dec"]').trigger('click')
    expect(last(w)).toEqual({ op: 'incr', key: 'k', amount: '-3', max_wait: 10 })
    await w.setProps({ config: last(w) })
    expect(w.get('[data-testid="kv-dec"]').attributes('aria-checked')).toBe('true')
    expect(input(w, 'kv-amount').props('modelValue')).toBe('3')
    input(w, 'kv-amount').vm.$emit('update:modelValue', '{{ n }}')
    expect(last(w).amount).toBe('-{{ n }}')
  })

  it('moves the amount errors past the minus sign', () => {
    const w = mountInspector('kv_write', { op: 'incr', key: 'k', amount: '-x', max_wait: 10 }, { issues: [{ path: 'config/amount', code: 'kv_not_integer', from: 0, to: 2 }] })
    expect(input(w, 'kv-amount').props('errors')).toEqual([{ path: 'config/amount', code: 'kv_not_integer', from: 0, to: 1 }])
    expect(w.get('[data-testid="kv-amount-issues"]').text()).toContain('integer')
  })

  it('sets the condition and the expiry of a set, and asks for seconds only when it expires', async () => {
    const base = { op: 'set', key: 'k', value: 'v', if: 'always', expiry: 'clear', max_wait: 10 }
    const w = mountInspector('kv_write', base)
    expect(w.find('[data-testid="kv-expires_in"]').exists()).toBe(false)
    await w.get('[data-testid="kv-if-absent"]').trigger('click')
    expect(last(w)).toEqual({ ...base, if: 'absent' })
    await w.get('[data-testid="kv-expiry-seconds"]').trigger('click')
    expect(last(w)).toEqual({ ...base, expiry: 'seconds', expires_in: '3600' })
    await w.setProps({ config: last(w) })
    expect(input(w, 'kv-expires_in').props('template')).toBe(true)
    await w.get('[data-testid="kv-expiry-keep"]').trigger('click')
    expect(last(w)).toEqual({ ...base, expiry: 'keep' })
    expect(w.get('[data-testid="kv-result"]').findAll('dt').map((d) => d.text())).toEqual(['ok', 'full'])
  })

  it('puts errors and warnings under their own field and the rest under the form', () => {
    const w = mountInspector(
      'kv_write',
      { op: 'set_add', key: 'a b', member: 'm', max_wait: 10 },
      {
        issues: [{ path: 'config/key', code: 'kv_key_invalid', from: 0, to: 3 }],
        warnings: [
          { path: 'config/op', code: 'group_kv_disabled' },
          { path: 'config/key', code: 'kv_key_free_text' },
        ],
      },
    )
    expect(input(w, 'kv-key').props('invalid')).toBe(true)
    expect(w.get('[data-testid="kv-key-issues"]').text()).toContain('Invalid key name')
    expect(w.get('[data-testid="kv-key-issues"] [data-testid="issue-slice"]').text()).toBe('a b')
    expect(w.get('[data-testid="kv-key-warnings"]').findAll('li')).toHaveLength(1)
    expect(w.get('[data-testid="kv-warnings"]').findAll('li')).toHaveLength(1)
    expect(w.find('[data-testid="kv-member-issues"]').exists()).toBe(false)
  })

  it('takes the range of the longest wait from the limits', async () => {
    const w = mountInspector('kv_read', { op: 'get', key: 'a', max_wait: 10 })
    const wait = w.get('[data-testid="kv-max-wait"]')
    expect(wait.attributes('min')).toBe('2')
    expect(wait.attributes('max')).toBe('45')
    expect(w.get('[data-testid="kv-max-wait-hint"]').text()).toContain('2–45')
    await wait.setValue('30')
    expect(last(w)).toEqual({ op: 'get', key: 'a', max_wait: 30 })
  })

  it('puts the max wait errors under the max wait', () => {
    const w = mountInspector('kv_read', { op: 'get', key: 'a', max_wait: 99 }, { issues: [{ path: 'config/max_wait', code: 'out_of_range' }] })
    expect(w.get('[data-testid="kv-max-wait"]').attributes('aria-invalid')).toBe('true')
    expect(w.get('[data-testid="kv-max-wait-issues"]').text()).toContain('Out of the allowed range')
  })

  it('says to keep yes or no in whether a member is there on a write node', () => {
    const w = mountInspector('kv_write', { op: 'set', key: '', value: '', max_wait: 10 })
    expect(w.get('[data-testid="kv-presence-note"]').text()).toContain('Contains')
  })

  it('disables every control when read-only', async () => {
    const w = mountInspector('kv_write', { op: 'incr', key: 'a', amount: '1', max_wait: 10 }, { readonly: true })
    await flushPromises()
    for (const c of w.findAllComponents(ExprInput)) expect(c.props('readonly')).toBe(true)
    expect(w.get('[data-testid="kv-op"]').attributes('disabled')).toBeDefined()
    expect(w.get('[data-testid="kv-dec"]').attributes('disabled')).toBeDefined()
    expect(w.get('[data-testid="kv-max-wait"]').attributes('disabled')).toBeDefined()
  })

  it('shows Chinese text', () => {
    i18n.global.locale.value = 'zh-CN'
    const w = mountInspector('kv_write', { op: 'incr', key: '', amount: '1', max_wait: 10 })
    expect(w.text()).toContain('最长等待')
    expect(w.text()).toContain('计数加减')
    expect(w.get('[data-testid="kv-op"]').findAll('optgroup').map((g) => g.attributes('label'))).toEqual(['字符串', '集合', '哈希'])
    expect(w.text()).not.toMatch(/数据库|存储|配额|超时|valkey/i)
  })
})

describe('KVNode', () => {
  beforeEach(() => {
    i18n.global.locale.value = 'en'
  })

  it('shows the op in words and the fields, and has its own icon for read and write', () => {
    expect(ICON.kv_read).not.toBe(ICON.kv_write)
    const w = mountNode('kv_write', { op: 'set', key: 'note:{{ src.sender.id }}', value: '{{ src.sender.name }}\nsaid hi', expiry: 'clear', if: 'always', max_wait: 10 })
    const summary = w.get('[data-testid="node-kv-w1"]')
    expect(summary.get('.bp-node-kv-op').text()).toBe('Set')
    expect(summary.get('code').text()).toBe('note:{{ src.sender.id }} = {{ src.sender.name }} said hi')
    expect(summary.get('code').classes()).toContain('mono')
    expect(w.get('.bp-node').classes()).toContain('cat-data')
  })

  it('shows the signed amount of a count', () => {
    i18n.global.locale.value = 'zh-CN'
    expect(mountNode('kv_write', { op: 'incr', key: 'warn:1', amount: '1', max_wait: 10 }).get('.bp-node-kv-op').text()).toBe('计数 +1')
    expect(mountNode('kv_write', { op: 'hash_incr', key: 'k', field: 'f', amount: '-2', max_wait: 10 }).get('[data-testid="node-kv-w1"]').text()).toBe('字段计数 −2k · f')
  })

  it('says the key is empty when there is none', () => {
    const w = mountNode('kv_read', { op: 'get', key: '', max_wait: 10 })
    expect(w.get('[data-testid="node-kv-empty-w1"]').text()).toBe('No key yet')
  })
})
