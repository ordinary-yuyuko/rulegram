import { defineStore } from 'pinia'
import { getMe } from '../api/gen/sdk.gen'
import type { MeBody } from '../api/gen/types.gen'

export const useAuthStore = defineStore('auth', {
  state: () => ({
    me: null as MeBody | null,
    loaded: false,
    logoutReason: null as string | null,
  }),
  actions: {
    async fetchMe() {
      try {
        const { data } = await getMe()
        this.me = data ?? null
      } catch {
        this.me = null
      } finally {
        this.loaded = true
      }
    },
    clear() {
      this.me = null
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
