import { ref } from 'vue'
import { createRouter, createWebHashHistory, createWebHistory, type RouteLocationNormalizedLoaded } from 'vue-router'
import { useAuthStore } from './stores/auth'
import { BOTS_SCOPE_HOME, allowedInScope } from './nav'
import { i18n } from './i18n'
import { shellGroup } from './composables/crumb'

export const staleBundle = ref(false)
export const navProgress = ref(false)

const PROGRESS_DELAY_MS = 150
let progressTimer: ReturnType<typeof setTimeout> | undefined

function endProgress() {
  clearTimeout(progressTimer)
  progressTimer = undefined
  navProgress.value = false
}

export const router = createRouter({
  // 在线演示放在文档站的静态托管上，没有回退到 index.html 的路由，深链接只能放进 hash
  history: import.meta.env.VITE_DEMO === '1' ? createWebHashHistory(import.meta.env.BASE_URL) : createWebHistory(import.meta.env.BASE_URL),
  // eslint-disable-next-line @typescript-eslint/no-deprecated -- the replacement only exists in vue-router/experimental
  scrollBehavior: (_to, _from, saved) => saved ?? { top: 0 },
  routes: [
    { path: '/login', name: 'login', meta: { title: 'login.tabTitle' }, component: () => import('./pages/LoginPage.vue') },
    {
      path: '/',
      component: () => import('./layouts/AdminLayout.vue'),
      meta: { requiresAuth: true },
      children: [
        { path: '', name: 'home', meta: { title: 'nav.home' }, component: () => import('./pages/HomePage.vue') },
        { path: 'devices', name: 'devices', meta: { title: 'nav.devices' }, component: () => import('./pages/DevicesPage.vue') },
        { path: 'groups', name: 'groups', meta: { title: 'nav.groups' }, component: () => import('./pages/MyGroupsPage.vue') },
        { path: 'my/bots', name: 'myBots', meta: { title: 'nav.myBots' }, component: () => import('./pages/MyBotsPage.vue') },
        { path: 'my/bots/:botId', name: 'myBotDetail', meta: { title: 'nav.myBots', nav: 'myBots' }, component: () => import('./pages/MyBotDetailPage.vue') },
        {
          path: 'groups/:groupId',
          component: () => import('./layouts/GroupLayout.vue'),
          meta: { nav: 'groups' },
          children: [
            { path: '', name: 'groupHome', meta: { title: 'groupNav.home' }, component: () => import('./pages/GroupHomePage.vue') },
            { path: 'llm-upstreams', name: 'groupLLMUpstreams', meta: { title: 'groupNav.llmUpstreams' }, component: () => import('./pages/GroupLLMUpstreamsPage.vue') },
            { path: 'usage', name: 'groupUsage', meta: { title: 'groupNav.usage' }, component: () => import('./pages/GroupUsagePage.vue') },
            { path: 'blueprints', name: 'groupBlueprints', meta: { title: 'groupNav.blueprints' }, component: () => import('./pages/GroupBlueprintsPage.vue') },
            {
              path: 'blueprints/import',
              name: 'blueprintImport',
              component: () => import('./pages/BlueprintEditorPage.vue'),
              meta: { title: 'groupNav.blueprints', wide: true },
            },
            {
              path: 'blueprints/:blueprintId',
              name: 'blueprintEditor',
              component: () => import('./pages/BlueprintEditorPage.vue'),
              meta: { title: 'groupNav.blueprints', wide: true },
            },
            { path: 'records', name: 'groupRecords', component: () => import('./pages/GroupRecordsPage.vue'), meta: { title: 'groupNav.records', roomy: true, fill: true } },
            {
              path: 'record-exports',
              name: 'groupRecordExports',
              component: () => import('./pages/GroupRecordExportsPage.vue'),
              meta: { title: 'recordExportList.title', roomy: true },
            },
            { path: 'records/by-trace/:traceId', name: 'recordByTrace', meta: { title: 'groupNav.records' }, component: () => import('./pages/RecordByTracePage.vue') },
            { path: 'records/:recordId', name: 'executionRecord', component: () => import('./pages/ExecutionRecordPage.vue'), meta: { title: 'groupNav.records', wide: true } },
            { path: 'action-logs', name: 'groupActionLogs', component: () => import('./pages/GroupActionLogsPage.vue'), meta: { title: 'groupNav.actionLogs', roomy: true, fill: true } },
            { path: 'kv', name: 'groupKV', component: () => import('./pages/GroupKVPage.vue'), meta: { title: 'groupNav.kv', roomy: true, fill: true } },
            { path: ':pathMatch(.*)*', name: 'groupNotFound', meta: { title: 'common.pageNotFound' }, component: () => import('./pages/NotFoundPage.vue') },
          ],
        },
        { path: 'root/groups', name: 'rootGroups', meta: { title: 'nav.rootGroups' }, component: () => import('./pages/RootGroupsPage.vue') },
        { path: 'root/access', name: 'rootAccess', meta: { title: 'nav.rootAccess' }, component: () => import('./pages/RootAccessPage.vue') },
        { path: 'root/bots', name: 'rootBots', meta: { title: 'nav.rootBots' }, component: () => import('./pages/RootBotsPage.vue') },
        { path: 'root/llm-upstreams', name: 'rootLLMUpstreams', meta: { title: 'nav.rootLLMUpstreams' }, component: () => import('./pages/RootLLMUpstreamsPage.vue') },
        { path: 'root/usage', name: 'rootUsage', meta: { title: 'nav.rootUsage' }, component: () => import('./pages/RootUsagePage.vue') },
        { path: 'root/settings', name: 'rootSettings', meta: { title: 'nav.rootSettings' }, component: () => import('./pages/RootSettingsPage.vue') },
        { path: ':pathMatch(.*)*', name: 'notFound', meta: { title: 'common.pageNotFound' }, component: () => import('./pages/NotFoundPage.vue') },
      ],
    },
  ],
})

// next 来自地址栏，只接受站内路径，防止被构造成开放跳转
export function safeNext(next: unknown): string {
  return typeof next === 'string' && next.startsWith('/') && !next.startsWith('//') ? next : '/'
}

router.beforeEach(() => {
  clearTimeout(progressTimer)
  progressTimer = setTimeout(() => (navProgress.value = true), PROGRESS_DELAY_MS)
})

router.beforeEach(async (to) => {
  const auth = useAuthStore()
  const wasSignedIn = auth.status === 'authenticated'
  const status = await auth.fetchMe()
  if (to.matched.some((r) => r.meta.requiresAuth) && status === 'anonymous') {
    if (wasSignedIn) markExpired()
    return { path: '/login', query: { next: to.fullPath } }
  }
  if (to.name === 'login' && status === 'authenticated') {
    return safeNext(to.query.next)
  }
  if (to.name !== 'notFound' && to.matched.some((r) => r.meta.requiresAuth) && !allowedInScope(to.meta.nav ?? to.name, auth.scope)) {
    return BOTS_SCOPE_HOME
  }
})

export function pageTitle(route: RouteLocationNormalizedLoaded): string {
  const key = route.meta.title
  if (typeof key !== 'string') return 'Madoumaki'
  const group = shellGroup.value
  const inGroup = group && route.params.groupId === String(group.id)
  return inGroup ? `${i18n.global.t(key)} · ${group.title} · Madoumaki` : `${i18n.global.t(key)} · Madoumaki`
}

router.afterEach((to, _from, failure) => {
  endProgress()
  if (!failure) document.title = pageTitle(to)
})

const CHUNK_ERROR = /dynamically imported module|Importing a module script failed|error loading dynamically imported module|Unable to preload CSS/i

router.onError((err: unknown) => {
  endProgress()
  if (err instanceof Error && CHUNK_ERROR.test(err.message)) staleBundle.value = true
})

let botsOnlyCheck: Promise<unknown> | null = null

export function handleBotsOnly() {
  botsOnlyCheck ??= router.replace({ path: router.currentRoute.value.fullPath, force: true }).finally(() => (botsOnlyCheck = null))
  return botsOnlyCheck
}

function markExpired() {
  const auth = useAuthStore()
  if (!auth.logoutReason) auth.setLogoutReason('expired')
}

export function handleUnauthorized() {
  const auth = useAuthStore()
  if (auth.status === 'authenticated') markExpired()
  auth.clear()
  const current = router.currentRoute.value
  if (current.name === 'login') return
  return router.replace({ path: '/login', query: { next: current.fullPath } })
}
