import { Faker, base, en } from '@faker-js/faker'
import { HttpResponse, type HttpHandler } from 'msw'
import { createMswHandlers, type MswHandlerFactories } from '../api/gen/msw.gen'
import * as fakes from '../api/gen/@faker-js/faker.gen'
import type { GetMeResponses, PollLoginRequestResponses } from '../api/gen/types.gen'
import * as fx from './fixtures'

const SEED = 20261222
const ANON_KEY = 'rulegram-mock-anonymous'

function hash(text: string): number {
  let h = SEED
  for (let i = 0; i < text.length; i++) h = (Math.imul(h, 31) + text.charCodeAt(i)) | 0
  return h >>> 0
}

type FakeFn = (options?: { faker?: Faker }) => unknown
const fakeTable = fakes as unknown as Record<string, FakeFn | undefined>

// 每个请求按 方法+路径+查询 重新播种，保证同一 URL 每次得到同样的假数据，截图可复现
function fakeHandler(key: keyof MswHandlerFactories, factory: MswHandlerFactories[keyof MswHandlerFactories]): HttpHandler {
  const prefix = 'fake' + key[0].toUpperCase() + key.slice(1) + 'Response'
  const status = [200, 201].find((s) => fakeTable[prefix + s])
  const make = status ? fakeTable[prefix + status] : undefined
  return (factory as (r: unknown) => HttpHandler)(({ request }: { request: Request }) => {
    if (!make) return new HttpResponse(null, { status: 204 })
    const url = new URL(request.url)
    const faker = new Faker({ locale: [en, base] })
    faker.seed(hash(request.method + url.pathname + url.search))
    faker.setDefaultRefDate(new Date('2026-12-22T10:00:00Z'))
    return HttpResponse.json(make({ faker }) as object, { status })
  })
}

const anonymous = () => sessionStorage.getItem(ANON_KEY) === '1'

export function buildHandlers(): HttpHandler[] {
  const { pick } = createMswHandlers({ baseUrl: '' })
  const id = (params: Record<string, unknown>, name: string) => Number(params[name])

  const overrides: HttpHandler[] = [
    pick.getMe(() =>
      anonymous()
        ? HttpResponse.json({ title: 'Unauthorized', status: 401 }, { status: 401 })
        : HttpResponse.json<GetMeResponses[200]>(fx.ME),
    ),
    pick.createLoginRequest({ body: fx.LOGIN_REQUEST, status: 201 }),
    pick.pollLoginRequest(() => {
      sessionStorage.removeItem(ANON_KEY)
      return HttpResponse.json<PollLoginRequestResponses[200]>({ status: 'confirmed' })
    }),
    pick.logout(() => {
      sessionStorage.setItem(ANON_KEY, '1')
      return new HttpResponse(null, { status: 204 })
    }),
    pick.deleteAllSessions(() => {
      sessionStorage.setItem(ANON_KEY, '1')
      return new HttpResponse(null, { status: 204 })
    }),
    pick.getBotStatus({ body: fx.BOT_STATUS }),
    pick.listSessions({ body: { sessions: fx.SESSIONS } }),
    pick.listMyGroups({ body: { items: fx.MY_GROUPS } }),
    pick.getGroup(({ params }) => HttpResponse.json(fx.group(id(params, 'group_id')))),
    pick.getGroupRetention({ body: fx.RETENTION }),
    pick.listBlueprints({ body: fx.BLUEPRINTS }),
    pick.getBlueprint(({ params }) => HttpResponse.json(fx.blueprint(id(params, 'blueprint_id')))),
    pick.getBlueprintOptions({ body: fx.BLUEPRINT_OPTIONS }),
    pick.listBlueprintVersions({ body: fx.BLUEPRINT_VERSIONS }),
    pick.listBlueprintTraces({ body: { items: [], total: 0 } }),
    pick.checkBlueprintGraph({ body: { errors: [], warnings: [], ref_inputs: {}, scope: {} } }),
    pick.listExecutionRecords({ body: { items: fx.RECORDS, total: fx.RECORDS.length } }),
    pick.getExecutionRecord({ body: fx.RECORD }),
    pick.findExecutionRecordByTrace({ body: { record_id: fx.RECORD_ID } }),
    pick.listActionLogs({ body: { items: fx.ACTION_LOGS, total: fx.ACTION_LOGS.length } }),
    pick.listActionFailures({ body: { items: [] } }),
    pick.listQuotaFailures({ body: { items: [] } }),
    pick.getGroupUsage(({ params }) => HttpResponse.json(fx.usage([id(params, 'group_id')]))),
    pick.getRootUsage({ body: fx.usage(fx.MY_GROUPS.map((g) => g.id)) }),
    pick.listGroupLlmUpstreams({ body: fx.GROUP_UPSTREAMS }),
    pick.listLlmUpstreams({ body: fx.PLATFORM_UPSTREAMS }),
    pick.getLlmUpstream({ body: fx.PLATFORM_UPSTREAM_DETAIL }),
    pick.listLlmUpstreamTemplates({ body: fx.TEMPLATES }),
    pick.getLlmUpstreamSettings({ body: fx.UPSTREAM_SETTINGS }),
    pick.listRecordExports({ body: fx.RECORD_EXPORTS }),
    pick.listAllGroups({ body: fx.ALL_GROUPS }),
    pick.listAllowlist({ body: fx.ALLOWLIST }),
    pick.listAdmissionRequests({ body: fx.ADMISSION_REQUESTS }),
    pick.getAccessMode({ body: fx.ACCESS_MODE }),
    pick.getBlueprintSettings({ body: fx.BLUEPRINT_SETTINGS }),
    pick.getGrantDefaults({ body: fx.GRANT_DEFAULTS }),
    pick.getGroupGrants({ body: fx.GROUP_GRANTS }),
    pick.getRetentionSettings({ body: fx.RETENTION_SETTINGS }),
    pick.getRecordExportSettings({ body: fx.RECORD_EXPORT_SETTINGS }),
    pick.getProfileCache({ body: fx.PROFILE_CACHE }),
  ]

  const fallbacks = (Object.keys(pick) as (keyof MswHandlerFactories)[]).map((key) => fakeHandler(key, pick[key]))
  return [...overrides, ...fallbacks]
}
