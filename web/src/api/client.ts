import { client } from './gen/client.gen'

export function setupApiClient(onUnauthorized: () => void) {
  client.setConfig({ baseUrl: '', credentials: 'same-origin' })
  client.interceptors.response.use((response, request) => {
    // getMe 的 401 由 auth store 自己处理；这里也跳转的话，守卫会在 /login 上反复触发
    if (response.status === 401 && new URL(request.url, location.origin).pathname !== '/api/me') {
      onUnauthorized()
    }
    return response
  })
}
