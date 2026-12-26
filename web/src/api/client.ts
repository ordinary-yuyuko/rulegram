import { client } from './gen/client.gen'
import { useAuthStore } from '../stores/auth'
import { REASON_HEADER } from './result'

export { REASON_HEADER }

// getMe 的 401 由守卫自己处理，登录页请求的 401 本就发生在 /login 上；这两类再跳转会循环
function skipsUnauthorizedRedirect(path: string): boolean {
  return path === '/api/me' || path.startsWith('/api/auth/login-requests')
}

export function setupApiClient(onUnauthorized: () => void, onBotsOnly: () => void = () => undefined) {
  client.setConfig({ baseUrl: '', credentials: 'same-origin' })
  client.interceptors.response.use((response, request) => {
    if (response.status === 403) {
      if (response.headers.get(REASON_HEADER) === 'bots_only') onBotsOnly()
      return response
    }
    if (response.status !== 401) return response
    // 服务端只在删会话的那一次 401 带原因，之后的 401 不再带；所以 /api/me 的 401 也要在这里记下
    const reason = response.headers.get(REASON_HEADER)
    if (reason) useAuthStore().setLogoutReason(reason)
    if (!skipsUnauthorizedRedirect(new URL(request.url, location.origin).pathname)) onUnauthorized()
    return response
  })
}
