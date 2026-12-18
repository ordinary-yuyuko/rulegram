import { client } from './gen/client.gen'

// getMe 的 401 由守卫自己处理，登录页请求的 401 本就发生在 /login 上；这两类再跳转会循环
function skipsUnauthorizedRedirect(path: string): boolean {
  return path === '/api/me' || path.startsWith('/api/auth/login-requests')
}

export function setupApiClient(onUnauthorized: () => void) {
  client.setConfig({ baseUrl: '', credentials: 'same-origin' })
  client.interceptors.response.use((response, request) => {
    if (response.status === 401 && !skipsUnauthorizedRedirect(new URL(request.url, location.origin).pathname)) {
      onUnauthorized()
    }
    return response
  })
}
