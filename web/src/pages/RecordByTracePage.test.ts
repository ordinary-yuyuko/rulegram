import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { enableAutoUnmount, flushPromises, mount } from '@vue/test-utils'
import { createMemoryHistory, createRouter } from 'vue-router'
import { i18n } from '../i18n'
import RecordByTracePage from './RecordByTracePage.vue'

const api = vi.hoisted(() => ({ findExecutionRecordByTrace: vi.fn() }))
vi.mock('../api/gen/sdk.gen', () => api)

async function mountPage() {
  const router = createRouter({
    history: createMemoryHistory(),
    routes: [
      { path: '/groups/:groupId/records/by-trace/:traceId', component: RecordByTracePage },
      { path: '/groups/:groupId/records/:recordId', name: 'executionRecord', component: { template: '<div data-testid="detail" />' } },
      { path: '/groups/:groupId/records', component: { template: '<div />' } },
    ],
  })
  await router.push('/groups/12/records/by-trace/task9-5')
  const wrapper = mount({ template: '<RouterView />' }, { global: { plugins: [router, i18n] } })
  await flushPromises()
  return { wrapper, router }
}

enableAutoUnmount(afterEach)

describe('RecordByTracePage', () => {
  beforeEach(() => {
    i18n.global.locale.value = 'en'
    api.findExecutionRecordByTrace.mockReset()
  })

  it('replaces itself with the record detail when the record is found', async () => {
    api.findExecutionRecordByTrace.mockResolvedValue({ data: { record_id: 1001 }, response: new Response(null, { status: 200 }) })
    const { router } = await mountPage()
    expect(api.findExecutionRecordByTrace).toHaveBeenCalledWith({ path: { group_id: 12, trace_id: 'task9-5' } })
    expect(router.currentRoute.value.fullPath).toBe('/groups/12/records/1001')
  })

  it('says the run left no execution record and links back to the list on 404', async () => {
    api.findExecutionRecordByTrace.mockResolvedValue({ data: undefined, error: { status: 404 }, response: new Response(null, { status: 404 }) })
    const { wrapper, router } = await mountPage()
    expect(router.currentRoute.value.fullPath).toBe('/groups/12/records/by-trace/task9-5')
    expect(wrapper.get('[data-testid="trace-record-not-found"]').text()).toContain('This run left no execution record')
    expect(wrapper.get('[data-testid="trace-record-back"]').attributes('href')).toBe('/groups/12/records')
  })
})
