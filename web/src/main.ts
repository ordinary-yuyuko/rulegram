import { createApp, watch } from 'vue'
import { createPinia } from 'pinia'
import App from './App.vue'
import './styles/base.css'
import './styles/data.css'
import { router, handleBotsOnly, handleUnauthorized, pageTitle } from './router'
import { setupApiClient } from './api/client'
import { i18n } from './i18n'
import { shellGroup } from './composables/crumb'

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
watch([i18n.global.locale, () => shellGroup.value?.title], () => (document.title = pageTitle(router.currentRoute.value)))
