import { Faker, base, en } from '@faker-js/faker'
import { HttpResponse, http, type HttpHandler } from 'msw'
import { createMswHandlers, type MswHandlerFactories } from '../api/gen/msw.gen'
import * as fakes from '../api/gen/@faker-js/faker.gen'
import type {
  GetMeResponses,
  PollLoginRequestResponses,
} from '../api/gen/types.gen'
import { blueprintFile, folderFile } from './export'
import * as fx from './fixtures'
import { graphScope } from './scope'

const SEED = 20261222
const ANON_KEY = 'madoumaki-mock-anonymous'

function hash(text: string): number {
  let h = SEED
  for (let i = 0; i < text.length; i++) h = (Math.imul(h, 31) + text.charCodeAt(i)) | 0
  return h >>> 0
}

type FakeFn = (options?: { faker?: Faker }) => unknown
const fakeTable = fakes as unknown as Record<string, FakeFn | undefined>

// 每个请求按 方法+路径+查询 重新播种，保证同一 URL 每次得到同样的假数据，截图可复现
function fakeHandler(key: keyof MswHandlerFactories, factory: MswHandlerFactories[keyof MswHandlerFactories]): HttpHandler {
  const prefix = `fake${key[0].toUpperCase()}${key.slice(1)}Response`
  const status = [200, 201].find((s) => fakeTable[`${prefix}${s}`])
  const make = status ? fakeTable[`${prefix}${status}`] : undefined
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

function problem(status: number, title: string, reason?: string) {
  return HttpResponse.json({ title, status }, { status, headers: reason ? { 'X-Madoumaki-Reason': reason } : undefined })
}

function handlerParts() {
  const { pick } = createMswHandlers({ baseUrl: '' })
  const id = (params: Record<string, unknown>, name: string) => Number(params[name])

  const overrides: HttpHandler[] = [
    http.get(`${import.meta.env.BASE_URL}healthz`, () => HttpResponse.json({ status: 'ok' })),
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
    pick.listBlueprintTraces(({ params, request }) => {
      const event = new URL(request.url).searchParams.get('event')
      const items = id(params, 'group_id') === fx.KV_BUSY_GROUP_ID && id(params, 'blueprint_id') === fx.KV_BLUEPRINT_ID ? (fx.KV_TRACES.items ?? []) : []
      const shown = items.filter((t) => !event || t.event === event)
      return HttpResponse.json({ items: shown, total: shown.length })
    }),
    pick.getBlueprintTrace(({ params }) =>
      HttpResponse.json(
        params.trace_id === fx.KV_TRACE_ID
          ? { trace: fx.KV_TRACE, graph: fx.KV_GRAPH }
          : params.trace_id === fx.JOIN_TRACE_ID
            ? { trace: fx.JOIN_TRACE, graph: fx.JOIN_GRAPH }
            : { trace: fx.RECORD.trace, graph: fx.GRAPH },
      ),
    ),
    pick.runBlueprintDryRun(({ params }) => {
      const bid = id(params, 'blueprint_id')
      const trace = bid === fx.KV_BLUEPRINT_ID ? fx.KV_DRY_RUN : bid === fx.JOIN_BLUEPRINT_ID ? fx.JOIN_DRY_RUN : { ...fx.RECORD.trace, trigger: 'dry_run' as const }
      return HttpResponse.json({ trace })
    }),
    pick.checkBlueprintGraph(async ({ request }) => {
      const { graph } = await request.json()
      const join = graph.nodes?.some((n) => n.kind === 'event_source' && n.config?.event === 'join_request')
      const protocolOf = (ref: { kind: 'platform' | 'group'; id: number }) => fx.BLUEPRINT_OPTIONS.llm_upstreams?.[ref.kind]?.find((u) => u.id === ref.id)?.protocol
      return HttpResponse.json({ errors: [], warnings: [], ref_inputs: join ? fx.JOIN_REF_INPUTS : {}, scope: graphScope(graph, protocolOf) })
    }),
    pick.exportBlueprint(({ params }) => HttpResponse.json(blueprintFile(id(params, 'blueprint_id')))),
    pick.exportBlueprintFolder(({ params }) => {
      const f = folderFile(id(params, 'folder_id'))
      return f ? HttpResponse.json(f) : problem(409, 'Conflict', 'folder_empty')
    }),
    pick.listExecutionRecords(({ request }) => {
      const q = new URL(request.url).searchParams
      const bid = q.get('blueprint_id')
      const labels = q.getAll('label')
      const since = q.get('since')
      const until = q.get('until')
      const all = fx.RECORDS.filter(
        (r) =>
          (!bid || r.blueprint_id === Number(bid)) &&
          (!q.get('event') || r.event === q.get('event')) &&
          (!labels.length || (r.labels ?? []).some((l) => labels.includes(l))) &&
          (!since || r.created_at >= since) &&
          (!until || r.created_at <= until),
      )
      const page = Number(q.get('page') ?? 1)
      const limit = Number(q.get('limit') ?? 50)
      return HttpResponse.json({ items: all.slice((page - 1) * limit, page * limit), total: all.length })
    }),
    pick.getExecutionRecord(({ params }) => {
      const rid = id(params, 'record_id')
      return HttpResponse.json(rid === fx.KV_RECORD_ID ? fx.KV_RECORD : rid === fx.JOIN_RECORD_ID ? fx.JOIN_RECORD : fx.RECORD)
    }),
    pick.findExecutionRecordByTrace({ body: { record_id: fx.RECORD_ID } }),
    pick.listActionLogs({ body: { items: fx.ACTION_LOGS, total: fx.ACTION_LOGS.length } }),
    pick.listActionFailures({ body: { items: [] } }),
    pick.listQuotaFailures({ body: { items: [] } }),
    pick.listFailedTraces(({ params }) =>
      HttpResponse.json({ items: id(params, 'group_id') === fx.KV_BUSY_GROUP_ID ? [{ blueprint_id: fx.KV_BLUEPRINT_ID, count: 2 }] : [] }),
    ),
    pick.clearBlueprintTraces(() => new HttpResponse(null, { status: 204 })),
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
    pick.getLookupBudgetDefaults({ body: fx.LOOKUP_BUDGET }),
    pick.getGroupLookupBudget({ body: fx.GROUP_LOOKUP_BUDGET }),
    pick.getGroupServiceBot({ body: fx.SERVICE_BOT }),
    pick.setGroupServiceBot(async ({ request }) => {
      const { kind, bot_id } = (await request.json())
      const c = fx.SERVICE_BOT.candidates?.find((x) => x.kind === kind && x.bot_id === bot_id)
      if (!c || kind === 'instance') return HttpResponse.json(fx.SERVICE_BOT)
      return HttpResponse.json({
        ...fx.SERVICE_BOT,
        current: { ...c, owner: { telegram_id: 42, display_name: '路人甲' }, status: 'present', is_admin: false, reads_all_messages: false, dm_link: `https://t.me/${c.username}` },
      })
    }),
    pick.clearGroupServiceBot({ body: fx.SERVICE_BOT_UNBOUND }),
    pick.setServiceBotDelegation(async ({ request }) => HttpResponse.json((await request.json()))),
    pick.setSendNodesDelegation(async ({ request }) => HttpResponse.json((await request.json()))),
    pick.enableSendNodes(async ({ request }) => {
      const { base_version } = (await request.json())
      return HttpResponse.json(
        { version: { ...fx.BLUEPRINT_VERSIONS.items?.[0], version: base_version + 1 }, warnings: [], turned_off: [], pending_send_nodes: [] },
        { status: 201 },
      )
    }),
    pick.getInstanceBotGrant({ body: fx.INSTANCE_BOT_GRANT }),
    pick.setInstanceBotGrant(async ({ request }) => {
      const { exception } = (await request.json())
      return HttpResponse.json({ exception, default: false, effective: exception ?? false })
    }),
    pick.previewAccessMode({ body: fx.ACCESS_MODE_PREVIEW }),
    pick.listMyBots({ body: fx.MY_BOTS }),
    pick.getMyBot(({ params }) => HttpResponse.json(fx.myBot(id(params, 'bot_id')))),
    pick.getMyBotImpact({ body: fx.MY_BOT_IMPACT }),
    pick.deleteMyBot(() => new HttpResponse(null, { status: 204 })),
    pick.setMyBotGrant(() => new HttpResponse(null, { status: 204 })),
    pick.unbindMyBot(() => new HttpResponse(null, { status: 204 })),
    pick.retryMyBot(() => problem(409, 'Conflict', 'not_occupied')),
    pick.listUserBots({ body: fx.USER_BOTS }),
    pick.getBotLeader({ body: fx.BOT_LEADER }),
    pick.setUserBotDisabled(async ({ request }) => HttpResponse.json((await request.json()))),
    pick.getBotRegistrant(({ params }) => HttpResponse.json(fx.botRegistrant(id(params, 'tg_id')))),
    pick.setBotRegistrant(async ({ params, request }) =>
      HttpResponse.json({ ...fx.botRegistrant(id(params, 'tg_id')), ...((await request.json())) }),
    ),
    pick.getBotSettings({ body: fx.BOT_SETTINGS }),
    pick.setBotSettings(async ({ request }) => HttpResponse.json((await request.json()))),
    pick.getRetentionSettings({ body: fx.RETENTION_SETTINGS }),
    pick.getRecordExportSettings({ body: fx.RECORD_EXPORT_SETTINGS }),
    pick.getProfileCache({ body: fx.PROFILE_CACHE }),
    pick.getGroupKv(({ params }) => HttpResponse.json(fx.kvStatus(id(params, 'group_id')))),
    pick.listGroupKvEntries(({ request }) => {
      const q = new URL(request.url).searchParams
      return HttpResponse.json(fx.kvEntries(q.get('prefix') ?? '', Number(q.get('page') ?? 1), Number(q.get('limit') ?? 50)))
    }),
    pick.getGroupKvEntry(({ request }) => {
      const e = fx.kvEntry(new URL(request.url).searchParams.get('name') ?? '')
      return e ? HttpResponse.json(e) : problem(404, 'Not Found')
    }),
    pick.listGroupKvMembers(({ request }) => {
      const q = new URL(request.url).searchParams
      const r = fx.kvMembers(q.get('name') ?? '', Number(q.get('page') ?? 1), Number(q.get('limit') ?? 50))
      if (r === null) return problem(404, 'Not Found')
      if (r === 'wrong_type') return problem(409, 'Conflict', 'kv_wrong_type')
      return HttpResponse.json(r)
    }),
    pick.editGroupKv(async ({ params, request }) => {
      const body = (await request.json())
      const status = fx.kvStatus(id(params, 'group_id'))
      const exists = fx.kvEntry(body.name) !== null
      if (body.op === 'set_string' && body.if_absent && exists) return problem(409, 'Conflict', 'group_kv_exists')
      if (status.full && !exists && ['set_string', 'add_member', 'set_field'].includes(body.op)) return problem(409, 'Conflict', 'group_kv_full')
      const result = body.op === 'set_string' ? { ok: true, full: false } : { value: body.op === 'delete' && !exists ? 0 : 1, full: false }
      return HttpResponse.json({ result, status })
    }),
    pick.clearGroupKv(({ params }) => {
      const status = fx.kvStatus(id(params, 'group_id'))
      return HttpResponse.json({ deleted_items: status.used, status: { ...status, used: 0, full: false } })
    }),
    pick.listGroupKvBusyFailures(({ params }) => HttpResponse.json({ items: fx.kvBusyFailures(id(params, 'group_id')) })),
    pick.getGroupKvSettings({ body: fx.KV_SETTINGS }),
    pick.setGroupKvSettings(async ({ request }) => HttpResponse.json((await request.json()))),
    pick.getGroupKvLimits(({ params }) => HttpResponse.json(fx.kvLimits(id(params, 'group_id')))),
    pick.setGroupKvLimits(async ({ params, request }) =>
      HttpResponse.json(fx.kvLimits(id(params, 'group_id'), (await request.json()))),
    ),
  ]

  const fallbacks = (Object.keys(pick) as (keyof MswHandlerFactories)[]).map((key) => ({ key, handler: fakeHandler(key, pick[key]) }))
  return { overrides, fallbacks }
}

export function buildHandlers(): HttpHandler[] {
  const { overrides, fallbacks } = handlerParts()
  return [...overrides, ...fallbacks.map((f) => f.handler)]
}

const route = (h: HttpHandler) => `${String(h.info.method)} ${String(h.info.path)}`

// 没有手写演示数据、只能返回生成假数据的接口
export function fakedOperations(): string[] {
  const { overrides, fallbacks } = handlerParts()
  const covered = new Set(overrides.map(route))
  return fallbacks.filter((f) => !covered.has(route(f.handler))).map((f) => f.key).sort()
}
