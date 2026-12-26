import { setupWorker } from 'msw/browser'
import { buildHandlers } from './handlers'

export async function startMock() {
  await setupWorker(...buildHandlers()).start({
    onUnhandledFrame: 'bypass',
    quiet: true,
    serviceWorker: { url: `${import.meta.env.BASE_URL}mockServiceWorker.js`, options: { scope: import.meta.env.BASE_URL } },
  })
}
