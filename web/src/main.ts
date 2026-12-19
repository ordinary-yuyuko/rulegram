import { createApp } from 'vue'
import { createPinia } from 'pinia'
import App from './App.vue'
import './styles/base.css'
import './styles/data.css'
import { router, handleUnauthorized } from './router'
import { setupApiClient } from './api/client'
import { i18n } from './i18n'

const app = createApp(App).use(createPinia())
setupApiClient(() => void handleUnauthorized())
app.use(router).use(i18n).mount('#app')
