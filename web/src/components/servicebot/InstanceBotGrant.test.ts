import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { enableAutoUnmount, flushPromises, mount } from '@vue/test-utils'
import { i18n } from '../../i18n'
import InstanceBotGrant from './InstanceBotGrant.vue'

const api = vi.hoisted(() => ({ getInstanceBotGrant: vi.fn(), setInstanceBotGrant: vi.fn() }))
vi.mock('../../api/gen/sdk.gen', () => api)

const messageSuccess = vi.hoisted(() => vi.fn())
vi.mock('naive-ui', async (orig) => ({
  ...(await orig<typeof import('naive-ui')>()),
  useMessage: () => ({ success: messageSuccess }),
}))

function ok(data: unknown) {
  return { data, response: new Response(null, { status: 200 }) }
}

enableAutoUnmount(afterEach)

describe('InstanceBotGrant', () => {
  beforeEach(() => {
    i18n.global.locale.value = 'en'
    messageSuccess.mockReset()
    api.getInstanceBotGrant.mockReset().mockResolvedValue(ok({ exception: null, default: false, effective: false }))
    api.setInstanceBotGrant.mockReset().mockResolvedValue(ok({ exception: true, default: false, effective: true }))
  })

  async function mountIt() {
    const w = mount(InstanceBotGrant, { props: { groupId: 12 }, global: { plugins: [i18n] } })
    await flushPromises()
    return w
  }

  it('moves between the choices with the arrow keys', async () => {
    const w = await mountIt()
    const follow = w.get('[data-testid="instance-bot-grant-default"]')
    expect(follow.attributes('role')).toBe('radio')
    expect(follow.get('.rg-seg-note').text()).toBe('(Not allowed)')
    expect(w.find('[data-testid="instance-bot-grant-allow"] .rg-seg-note').exists()).toBe(false)
    expect(follow.attributes('tabindex')).toBe('0')
    expect(w.get('[data-testid="instance-bot-grant-allow"]').attributes('tabindex')).toBe('-1')
    await follow.trigger('keydown', { key: 'ArrowRight' })
    await flushPromises()
    expect(api.setInstanceBotGrant).toHaveBeenCalledWith({ path: { group_id: 12 }, body: { exception: true } })
  })

  it('says so when the choice is saved', async () => {
    const w = await mountIt()
    await w.get('[data-testid="instance-bot-grant-allow"]').trigger('click')
    await flushPromises()
    expect(messageSuccess).toHaveBeenCalledWith('Instance bot setting saved')
    expect(w.get('[data-testid="instance-bot-grant-effective"]').text()).toBe('Allowed')
  })
})
