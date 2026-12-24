import { createRouter, createWebHistory } from 'vue-router'
import { useAuthStore } from './stores/auth'
import { BOTS_SCOPE_HOME, allowedInScope } from './nav'

export const router = createRouter({
  history: createWebHistory(),
  routes: [
    { path: '/login', name: 'login', component: () => import('./pages/LoginPage.vue') },
    {
      path: '/',
      component: () => import('./layouts/AdminLayout.vue'),
      meta: { requiresAuth: true },
      children: [
        { path: '', name: 'home', component: () => import('./pages/HomePage.vue') },
        { path: 'devices', name: 'devices', component: () => import('./pages/DevicesPage.vue') },
        { path: 'groups', name: 'groups', component: () => import('./pages/MyGroupsPage.vue') },
        { path: 'my/bots', name: 'myBots', component: () => import('./pages/MyBotsPage.vue') },
        { path: 'my/bots/:botId', name: 'myBotDetail', meta: { nav: 'myBots' }, component: () => import('./pages/MyBotDetailPage.vue') },
        {
          path: 'groups/:groupId',
          component: () => import('./layouts/GroupLayout.vue'),
          meta: { nav: 'groups' },
          children: [
            { path: '', name: 'groupHome', component: () => import('./pages/GroupHomePage.vue') },
            { path: 'llm-upstreams', name: 'groupLLMUpstreams', component: () => import('./pages/GroupLLMUpstreamsPage.vue') },
            { path: 'usage', name: 'groupUsage', component: () => import('./pages/GroupUsagePage.vue') },
            { path: 'blueprints', name: 'groupBlueprints', component: () => import('./pages/GroupBlueprintsPage.vue') },
            {
              path: 'blueprints/import',
              name: 'blueprintImport',
              component: () => import('./pages/BlueprintEditorPage.vue'),
              meta: { wide: true },
            },
            {
              path: 'blueprints/:blueprintId',
              name: 'blueprintEditor',
              component: () => import('./pages/BlueprintEditorPage.vue'),
              meta: { wide: true },
            },
            { path: 'records', name: 'groupRecords', component: () => import('./pages/GroupRecordsPage.vue'), meta: { roomy: true, fill: true } },
            {
              path: 'record-exports',
              name: 'groupRecordExports',
              component: () => import('./pages/GroupRecordExportsPage.vue'),
              meta: { roomy: true },
            },
            { path: 'records/by-trace/:traceId', name: 'recordByTrace', component: () => import('./pages/RecordByTracePage.vue') },
            { path: 'records/:recordId', name: 'executionRecord', component: () => import('./pages/ExecutionRecordPage.vue'), meta: { wide: true } },
            { path: 'action-logs', name: 'groupActionLogs', component: () => import('./pages/GroupActionLogsPage.vue'), meta: { roomy: true, fill: true } },
            { path: 'kv', name: 'groupKV', component: () => import('./pages/GroupKVPage.vue'), meta: { roomy: true, fill: true } },
          ],
        },
        { path: 'root/groups', name: 'rootGroups', component: () => import('./pages/RootGroupsPage.vue') },
        { path: 'root/access', name: 'rootAccess', component: () => import('./pages/RootAccessPage.vue') },
        { path: 'root/bots', name: 'rootBots', component: () => import('./pages/RootBotsPage.vue') },
        { path: 'root/llm-upstreams', name: 'rootLLMUpstreams', component: () => import('./pages/RootLLMUpstreamsPage.vue') },
        { path: 'root/usage', name: 'rootUsage', component: () => import('./pages/RootUsagePage.vue') },
        { path: 'root/settings', name: 'rootSettings', component: () => import('./pages/RootSettingsPage.vue') },
      ],
    },
  ],
})

// next 来自地址栏，只接受站内路径，防止被构造成开放跳转
export function safeNext(next: unknown): string {
  return typeof next === 'string' && next.startsWith('/') && !next.startsWith('//') ? next : '/'
}

router.beforeEach(async (to) => {
  const auth = useAuthStore()
  const status = await auth.fetchMe()
  if (to.matched.some((r) => r.meta.requiresAuth) && status === 'anonymous') {
    return { path: '/login', query: { next: to.fullPath } }
  }
  if (to.name === 'login' && status === 'authenticated') {
    return safeNext(to.query.next)
  }
  if (to.matched.some((r) => r.meta.requiresAuth) && !allowedInScope(to.meta.nav ?? to.name, auth.scope)) {
    return BOTS_SCOPE_HOME
  }
})

let botsOnlyCheck: Promise<unknown> | null = null

export function handleBotsOnly() {
  botsOnlyCheck ??= router.replace({ path: router.currentRoute.value.fullPath, force: true }).finally(() => (botsOnlyCheck = null))
  return botsOnlyCheck
}

export function handleUnauthorized() {
  useAuthStore().clear()
  const current = router.currentRoute.value
  if (current.name === 'login') return
  return router.replace({ path: '/login', query: { next: current.fullPath } })
}
