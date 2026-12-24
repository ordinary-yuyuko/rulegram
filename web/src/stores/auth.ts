import { defineStore } from 'pinia'
import { getMe } from '../api/gen/sdk.gen'
import type { MeBody } from '../api/gen/types.gen'

export type AuthStatus = 'unknown' | 'authenticated' | 'anonymous' | 'unavailable'

export const useAuthStore = defineStore('auth', {
  state: () => ({
    me: null as MeBody | null,
    status: 'unknown' as AuthStatus,
    loaded: false,
    logoutReason: null as string | null,
  }),
  getters: {
    scope: (s): MeBody['scope'] => s.me?.scope ?? 'full',
  },
  actions: {
    // 只有 401 才算未登录。503 是服务端暂时无法判断登录权限、会话还在；这时清掉 me 并跳去登录页会让用户以为被登出
    async fetchMe(): Promise<AuthStatus> {
      let status: AuthStatus
      try {
        const { data, response } = await getMe()
        if (response?.status === 401) status = 'anonymous'
        else status = data ? 'authenticated' : 'unavailable'
        if (status === 'authenticated') this.me = data ?? null
        else if (status === 'anonymous') this.me = null
      } catch {
        status = 'unavailable'
      }
      this.status = status
      this.loaded = true
      return status
    },
    clear() {
      this.me = null
      this.status = 'unknown'
      this.loaded = false
    },
    setLogoutReason(reason: string) {
      this.logoutReason = reason
    },
    takeLogoutReason(): string | null {
      const reason = this.logoutReason
      this.logoutReason = null
      return reason
    },
  },
})
