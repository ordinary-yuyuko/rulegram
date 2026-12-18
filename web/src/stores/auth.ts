import { defineStore } from 'pinia'

export interface Me {
  telegram_id: number
  username?: string
  display_name: string
  is_root: boolean
}

export const useAuthStore = defineStore('auth', {
  state: () => ({
    me: null as Me | null,
    loaded: false,
  }),
  actions: {
    async fetchMe() {
      try {
        const res = await fetch('/api/me', { credentials: 'same-origin' })
        this.me = res.ok ? ((await res.json()) as Me) : null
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
  },
})
