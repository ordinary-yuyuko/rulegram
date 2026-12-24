import { createApp } from 'vue'
import { createPinia } from 'pinia'
import App from './App.vue'
import './styles/base.css'
import './styles/data.css'
import { router, handleBotsOnly, handleUnauthorized } from './router'
import { setupApiClient } from './api/client'
import { i18n } from './i18n'

if (import.meta.env.VITE_MOCK === '1') {
  const { startMock } = await import('./mock/browser')
  await startMock()
}

const app = createApp(App).use(createPinia())
setupApiClient(
  () => void handleUnauthorized(),
  () => void handleBotsOnly(),
)
app.use(router).use(i18n).mount('#app')
