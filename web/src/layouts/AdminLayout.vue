<script setup lang="ts">
import { computed, nextTick, onBeforeUnmount, onMounted, provide, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { RouterLink, RouterView, useRoute, useRouter } from 'vue-router'
import { logout as logoutApi } from '../api/gen/sdk.gen'
import { NButton } from 'naive-ui'
import { crumbTailKey, shellGroup } from '../composables/crumb'
import { staleBundle } from '../router'
import { useAuthStore } from '../stores/auth'
import { navItems, visibleNavGroups } from '../nav'
import { frontendOutdated } from '../buildinfo'
import AppIcon from '../components/AppIcon.vue'
import BrandMark from '../components/BrandMark.vue'
import BuildStamp from '../components/BuildStamp.vue'
import CommandPalette from '../components/CommandPalette.vue'
import LocaleSwitch from '../components/LocaleSwitch.vue'
import ThemeSwitch from '../components/ThemeSwitch.vue'
import UnavailableState from '../components/UnavailableState.vue'

type Health = { ok: true } | { ok: false; failed: string[]; unreachable?: boolean }

const HEALTH_MS = 60_000

const { t } = useI18n()
const auth = useAuthStore()
const route = useRoute()
const router = useRouter()

const instance = location.host
const timeZone = Intl.DateTimeFormat().resolvedOptions().timeZone
const keyHint = /Mac|iPhone|iPad/.test(navigator.platform) ? '⌘ K' : 'Ctrl K'
const paletteOpen = ref(false)
const health = ref<Health | null>(null)
const outdated = ref(false)

const groups = computed(() => visibleNavGroups(auth.me?.is_root ?? false, auth.scope))
const groupSource = ref<'groups' | 'rootGroups'>('groups')
const currentName = computed(() => (route.params.groupId ? groupSource.value : ((route.meta.nav as string | undefined) ?? route.name)))
const current = computed(() => navItems.find((i) => i.name === currentName.value))
const crumbTail = ref<string | null>(null)
provide(crumbTailKey, crumbTail)
const crumbGroup = computed(() => {
  const g = shellGroup.value
  return g && route.params.groupId === String(g.id) ? g : null
})
const groupPageTitle = computed(() => {
  const key = route.meta.title
  return route.name !== 'groupHome' && typeof key === 'string' ? t(key) : null
})
const healthSeen = ref(false)
const loggingOut = ref(false)
const logoutFailed = ref(false)
const mainEl = ref<HTMLElement | null>(null)
const fadeStart = ref(false)
const fadeEnd = ref(false)
const initial = computed(() => Array.from(auth.me?.display_name ?? '?')[0]?.toUpperCase() ?? '?')

let healthTimer: ReturnType<typeof setInterval> | undefined

const sideNav = ref<HTMLElement | null>(null)

// 窄屏下侧栏变成一行可横向滚动的导航，当前页可能在可视区外，需要把它滚进来
function revealCurrentNav() {
  const nav = sideNav.value
  const link = nav?.querySelector<HTMLElement>('[aria-current="page"]')
  if (!nav || !link || nav.scrollWidth <= nav.clientWidth) return
  const box = nav.getBoundingClientRect()
  const at = link.getBoundingClientRect()
  if (at.left < box.left || at.right > box.right) {
    nav.scrollLeft += at.left - box.left - (box.width - at.width) / 2
  }
}

function updateNavFade() {
  const nav = sideNav.value
  if (!nav) return
  fadeStart.value = nav.scrollLeft > 1
  fadeEnd.value = nav.scrollLeft + nav.clientWidth < nav.scrollWidth - 1
}

watch(currentName, () => {
  revealCurrentNav()
  updateNavFade()
}, { flush: 'post' })

function focusMain() {
  mainEl.value?.focus({ preventScroll: true })
}

const removeAfterEach = router.afterEach((to, from, failure) => {
  if (failure) return
  if (to.params.groupId && !from.params.groupId) groupSource.value = from.name === 'rootGroups' ? 'rootGroups' : 'groups'
  if (!from.matched.length || to.path === from.path) return
  void nextTick(() => {
    const h1 = mainEl.value?.querySelector<HTMLElement>('h1')
    if (h1) h1.focus({ preventScroll: true })
    else focusMain()
  })
})

async function checkHealth() {
  try {
    const res = await fetch(`${import.meta.env.BASE_URL}healthz`, { cache: 'no-store' })
    const body = (await res.json()) as { status?: string; failed?: string[] }
    health.value = res.ok && body.status === 'ok' ? { ok: true } : { ok: false, failed: body.failed ?? [] }
    healthSeen.value = true
  } catch {
    health.value = healthSeen.value ? { ok: false, failed: [], unreachable: true } : null
  }
  if (!outdated.value) outdated.value = await frontendOutdated().catch(() => false)
}

function reload() {
  location.reload()
}

function onKeydown(e: KeyboardEvent) {
  if ((e.metaKey || e.ctrlKey) && e.key.toLowerCase() === 'k') {
    e.preventDefault()
    paletteOpen.value = !paletteOpen.value
  }
}

const retrying = ref(false)

async function retryAuth() {
  retrying.value = true
  try {
    if ((await auth.fetchMe()) === 'anonymous') await router.replace({ path: '/login', query: { next: route.fullPath } })
  } finally {
    retrying.value = false
  }
}

async function logout() {
  if (loggingOut.value) return
  loggingOut.value = true
  logoutFailed.value = false
  try {
    const res = await logoutApi()
    if (!res.response?.ok && res.response?.status !== 401) {
      logoutFailed.value = true
      return
    }
  } catch {
    logoutFailed.value = true
    return
  } finally {
    loggingOut.value = false
  }
  auth.clear()
  await router.replace('/login')
}

onMounted(() => {
  document.addEventListener('keydown', onKeydown)
  void checkHealth()
  healthTimer = setInterval(() => void checkHealth(), HEALTH_MS)
  revealCurrentNav()
  updateNavFade()
  window.addEventListener('resize', updateNavFade)
})
onBeforeUnmount(() => {
  document.removeEventListener('keydown', onKeydown)
  window.removeEventListener('resize', updateNavFade)
  clearInterval(healthTimer)
  removeAfterEach()
})
</script>

<template>
  <div
    class="shell"
    :class="{ fill: route.meta.fill }"
  >
    <a
      href="#main"
      class="skip-link"
      data-testid="skip-link"
      @click.prevent="focusMain"
    >{{ t('shell.skipToMain') }}</a>
    <aside class="sidebar">
      <div class="side-brand">
        <BrandMark />
      </div>
      <nav
        ref="sideNav"
        :class="{ 'fade-start': fadeStart, 'fade-end': fadeEnd }"
        :aria-label="t('nav.label')"
        @scroll.passive="updateNavFade"
      >
        <div
          v-for="g in groups"
          :key="g.label"
          class="nav-group"
        >
          <p>{{ t(g.label) }}</p>
          <template
            v-for="item in g.items"
            :key="item.path"
          >
            <a
              v-if="item.external"
              :href="item.path"
              target="_blank"
              rel="noopener noreferrer"
              class="nav-link"
              :data-testid="`nav-${item.name}`"
            >
              <AppIcon
                :name="item.icon"
                :size="17"
              />
              <span>{{ t(`nav.${item.name}`) }}</span>
              <AppIcon
                name="external"
                :size="12"
                class="nav-external"
              />
            </a>
            <RouterLink
              v-else
              :to="item.path"
              class="nav-link"
              :aria-current="currentName === item.name ? 'page' : undefined"
            >
              <AppIcon
                :name="item.icon"
                :size="17"
              />
              <span>{{ t(`nav.${item.name}`) }}</span>
              <i
                v-if="currentName === item.name"
                class="indicator"
              />
            </RouterLink>
          </template>
        </div>
      </nav>
      <div class="profile">
        <span
          class="avatar"
          aria-hidden="true"
        >{{ initial }}</span>
        <span
          class="person"
          :title="auth.me?.display_name"
        >
          <strong data-testid="display-name">{{ auth.me?.display_name }}</strong>
          <span
            v-if="auth.me?.is_root"
            class="badge compact tone-warning"
            data-testid="root-tag"
          >{{ t('topbar.root') }}</span>
        </span>
        <button
          type="button"
          class="icon-button"
          :title="t('topbar.logout')"
          :aria-label="t('topbar.logout')"
          :disabled="loggingOut"
          data-testid="logout"
          @click="logout"
        >
          <AppIcon name="logout" />
        </button>
      </div>
    </aside>

    <header class="topbar">
      <nav
        class="crumb"
        :aria-label="t('topbar.breadcrumb')"
      >
        <span class="mono crumb-instance">{{ instance }}</span>
        <AppIcon
          class="crumb-sep"
          name="chevron"
          :size="12"
        />
        <template v-if="crumbGroup && current">
          <RouterLink
            :to="current.path"
            class="crumb-link"
          >{{ t(`nav.${current.name}`) }}</RouterLink>
          <AppIcon
            class="crumb-sep-tail"
            name="chevron"
            :size="12"
          />
          <template v-if="groupPageTitle">
            <RouterLink
              :to="`/groups/${crumbGroup.id}`"
              class="crumb-link crumb-group"
              :title="crumbGroup.title"
            >{{ crumbGroup.title }}</RouterLink>
            <AppIcon
              class="crumb-sep-tail"
              name="chevron"
              :size="12"
            />
            <b
              class="crumb-tail"
              :title="crumbTail ?? groupPageTitle"
              data-testid="crumb-tail"
            >{{ crumbTail ?? groupPageTitle }}</b>
          </template>
          <b
            v-else
            class="crumb-tail"
            :title="crumbGroup.title"
            data-testid="crumb-tail"
          >{{ crumbGroup.title }}</b>
        </template>
        <template v-else-if="crumbTail && current">
          <RouterLink
            :to="current.path"
            class="crumb-link"
          >{{ t(`nav.${current.name}`) }}</RouterLink>
          <AppIcon
            class="crumb-sep-tail"
            name="chevron"
            :size="12"
          />
          <b
            class="crumb-tail"
            :title="crumbTail"
            data-testid="crumb-tail"
          >{{ crumbTail }}</b>
        </template>
        <b v-else>{{ current ? t(`nav.${current.name}`) : '' }}</b>
      </nav>
      <div class="top-actions">
        <button
          type="button"
          class="command-button"
          :aria-label="t('command.open')"
          :aria-keyshortcuts="keyHint === '⌘ K' ? 'Meta+K' : 'Control+K'"
          @click="paletteOpen = true"
        >
          <AppIcon
            name="search"
            :size="15"
          />
          <span>{{ t('command.open') }}</span>
          <kbd>{{ keyHint }}</kbd>
        </button>
        <div class="prefs">
          <LocaleSwitch />
          <ThemeSwitch />
        </div>
        <div class="mobile-identity">
          <span
            class="avatar"
            :title="auth.me?.display_name"
            :aria-label="auth.me?.display_name"
          >{{ initial }}</span>
          <span
            v-if="auth.me?.is_root"
            class="badge compact tone-warning"
          >{{ t('topbar.root') }}</span>
          <button
            type="button"
            class="icon-button"
            :title="t('topbar.logout')"
            :aria-label="t('topbar.logout')"
            :disabled="loggingOut"
            @click="logout"
          >
            <AppIcon
              name="logout"
              :size="15"
            />
          </button>
        </div>
      </div>
    </header>

    <main
      id="main"
      ref="mainEl"
      tabindex="-1"
      class="main"
      :class="{ wide: route.meta.wide, roomy: route.meta.roomy, fill: route.meta.fill }"
    >
      <div
        v-if="staleBundle || outdated"
        class="rg-notice tone-warning"
        role="status"
        data-testid="stale-bundle"
      >
        <AppIcon
          name="refresh"
          :size="16"
        />
        <span>{{ t('shell.staleBundle') }}</span>
        <NButton
          size="small"
          @click="reload"
        >
          {{ t('shell.reload') }}
        </NButton>
      </div>
      <div
        v-if="logoutFailed"
        class="rg-notice tone-red"
        role="alert"
        data-testid="logout-error"
      >
        <AppIcon
          name="warn"
          :size="16"
        />
        <span>{{ t('shell.logoutFailed') }}</span>
      </div>
      <UnavailableState
        v-if="auth.status === 'unavailable'"
        :desc="t('shell.authUnavailable')"
        :loading="retrying"
        @retry="retryAuth"
      />
      <RouterView v-else />
    </main>

    <footer class="statusbar">
      <span class="status-left">
        <span
          v-if="health"
          class="health"
          :class="health.ok ? 'tone-good' : 'tone-red'"
          role="status"
          data-testid="health"
        >
          <i class="dot" />
          <template v-if="health.ok">{{ t('shell.statusOk') }}</template>
          <template v-else-if="health.unreachable">{{ t('shell.unreachable') }}</template>
          <template v-else-if="health.failed.length">{{ t('shell.statusFailed', { list: health.failed.join(', ') }) }}</template>
          <template v-else>{{ t('shell.statusUnavailable') }}</template>
        </span>
        <span class="mono">{{ instance }}</span>
      </span>
      <span class="status-right">
        <button
          v-if="outdated"
          type="button"
          class="outdated tone-warning"
          data-testid="outdated"
          @click="reload"
        >
          <AppIcon
            name="refresh"
            :size="11"
          />{{ t('build.outdated') }}
        </button>
        <BuildStamp />
        <span
          class="mono"
          :title="t('shell.timeZone')"
        >{{ timeZone }}</span>
      </span>
    </footer>

    <CommandPalette v-model:show="paletteOpen" />
  </div>
</template>

<style scoped>
.shell {
  display: grid;
  grid-template-columns: 216px minmax(0, 1fr);
  grid-template-rows: 55px minmax(0, 1fr) 31px;
  min-height: 100svh;
}
.sidebar {
  grid-row: 1 / -1;
  position: sticky;
  top: 0;
  align-self: start;
  height: 100svh;
  display: flex;
  flex-direction: column;
  min-width: 0;
  background-color: var(--side);
  background-image: var(--stars), var(--paper-grain);
  background-size: var(--stars-size);
  border-right: 1px solid var(--edge);
}
.sidebar::after {
  content: '';
  position: absolute;
  top: 0;
  right: -1px;
  width: 1px;
  height: 46%;
  background: linear-gradient(180deg, color-mix(in srgb, var(--accent) 60%, transparent), transparent);
  pointer-events: none;
}
.side-brand {
  min-height: 55px;
  padding: 0 16px;
  display: flex;
  align-items: center;
  border-bottom: 1px solid var(--edge);
}
.avatar {
  display: grid;
  place-items: center;
  width: 30px;
  height: 30px;
  border-radius: 50%;
  background: var(--accent-soft);
  color: var(--accent);
  flex: none;
}
.sidebar nav {
  flex: 1;
  min-height: 0;
  overflow-y: auto;
}
.nav-group {
  padding: 14px 9px 0;
}
.nav-group p {
  display: flex;
  align-items: center;
  gap: 8px;
  color: var(--muted);
  font-size: 10px;
  letter-spacing: 0.16em;
  padding: 0 9px;
  margin: 0 0 6px;
}
.nav-group p::before {
  content: '';
  flex: none;
  width: 4px;
  height: 4px;
  background: color-mix(in srgb, var(--accent) 70%, transparent);
  transform: rotate(45deg);
}
.nav-group p::after {
  content: '';
  flex: 1;
  height: 1px;
  background: linear-gradient(90deg, var(--edge), transparent);
}
.nav-link {
  position: relative;
  display: flex;
  align-items: center;
  gap: 9px;
  min-height: 36px;
  padding: 6px 9px;
  color: var(--soft);
  font-size: 13px;
  border: 1px solid transparent;
  border-radius: 4px;
  transition: background-color 0.16s;
}
.nav-link + .nav-link {
  margin-top: 3px;
}
.nav-external {
  margin-left: auto;
  color: var(--muted);
}
.nav-link:hover {
  background: var(--hover);
  color: var(--ink);
}
.nav-link[aria-current='page'] {
  color: var(--accent);
  background: linear-gradient(90deg, var(--accent-soft), color-mix(in srgb, var(--accent-soft) 35%, transparent));
  border-color: color-mix(in srgb, var(--accent) 22%, transparent);
  font-weight: 650;
}
.nav-link[aria-current='page']::before {
  content: '';
  position: absolute;
  left: -1px;
  top: 7px;
  bottom: 7px;
  width: 2px;
  border-radius: 2px;
  background: var(--accent);
  box-shadow: 0 0 8px color-mix(in srgb, var(--accent) 60%, transparent);
  pointer-events: none;
}
.indicator {
  flex: none;
  width: 6px;
  height: 6px;
  margin-left: auto;
  margin-right: 2px;
  border: 1px solid var(--accent);
  transform: rotate(45deg);
}
.profile {
  display: flex;
  align-items: center;
  gap: 8px;
  margin-top: auto;
  padding: 11px 12px;
  border-top: 1px solid var(--edge);
  min-height: 58px;
}
.avatar {
  font: 650 12px var(--display);
  background: color-mix(in srgb, var(--violet) 15%, var(--side));
  color: var(--violet);
  border: 1px solid color-mix(in srgb, var(--violet) 25%, var(--edge));
}
.person {
  display: flex;
  align-items: center;
  gap: 5px;
  min-width: 0;
  white-space: nowrap;
}
.person strong {
  font-size: 11px;
  overflow: hidden;
  text-overflow: ellipsis;
}
.icon-button {
  display: grid;
  place-items: center;
  width: 30px;
  height: 30px;
  padding: 0;
  border: 1px solid transparent;
  border-radius: 5px;
  background: none;
  color: var(--soft);
  flex: none;
  cursor: pointer;
  transition: background-color 0.16s;
}
.icon-button:hover {
  background: var(--hover);
  border-color: var(--edge-strong);
}
.profile .icon-button {
  margin-left: auto;
}
.icon-button:disabled {
  opacity: 0.48;
  cursor: default;
}
.skip-link {
  position: absolute;
  top: 8px;
  left: 8px;
  z-index: 10;
  padding: 6px 11px;
  border: 1px solid var(--edge-strong);
  border-radius: 5px;
  background: var(--surface);
  color: var(--accent);
  font-size: 12px;
  font-weight: 600;
  transform: translateY(-200%);
}
.skip-link:focus {
  transform: none;
}
.main:focus {
  outline: none;
}
.topbar {
  display: flex;
  align-items: center;
  justify-content: space-between;
  min-width: 0;
  position: relative;
  padding: 0 24px;
  gap: 10px;
  border-bottom: 1px solid var(--edge);
  background: var(--side);
}
.topbar::after {
  content: '';
  position: absolute;
  left: 0;
  right: 0;
  bottom: -1px;
  height: 1px;
  background: var(--gilt);
  opacity: 0.45;
  pointer-events: none;
}
.crumb,
.top-actions,
.prefs {
  display: flex;
  align-items: center;
  gap: 10px;
}
.prefs {
  gap: 8px;
}
.crumb {
  font-size: 12px;
  white-space: nowrap;
  color: var(--muted);
  min-width: 0;
}
.crumb b {
  color: var(--ink);
  font-size: 13px;
}
.crumb-instance {
  overflow: hidden;
  text-overflow: ellipsis;
}
.crumb-link {
  color: var(--soft);
  font-size: 13px;
  text-decoration: none;
}
.crumb-link:hover {
  color: var(--accent);
}
.crumb-sep,
.crumb-sep-tail {
  color: color-mix(in srgb, var(--accent) 60%, var(--muted));
}
.crumb-tail {
  overflow: hidden;
  text-overflow: ellipsis;
  min-width: 0;
}
.crumb-sep-tail {
  flex: none;
}
.crumb-group {
  overflow: hidden;
  text-overflow: ellipsis;
  min-width: 0;
}
.command-button {
  height: 29px;
  min-width: 207px;
  display: flex;
  align-items: center;
  gap: 9px;
  padding: 0 7px 0 9px;
  color: var(--muted);
  background: var(--surface);
  border: 1px solid var(--edge);
  border-radius: 4px;
  font-size: 11px;
  cursor: pointer;
  transition: border-color 0.16s;
}
.command-button:hover {
  border-color: var(--edge-strong);
  color: var(--ink);
}
.command-button kbd {
  margin-left: auto;
}
.mobile-identity {
  display: none;
}
.main {
  min-width: 0;
  width: 100%;
  max-width: 1500px;
  justify-self: center;
  padding: 25px 28px 21px;
}
.main.roomy {
  max-width: 1680px;
}
.main.wide {
  max-width: none;
}
/* 列表页把表格限制在一屏内、只在表格里滚动；屏幕太矮时设下限，退回整页滚动，免得表格被压到只剩几行 */
@media (min-width: 651px) {
  .shell.fill {
    height: max(100svh, 800px);
  }
  .main.fill {
    display: flex;
    flex-direction: column;
    min-height: 0;
  }
}
.statusbar {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 10px;
  background: var(--side);
  border-top: 1px solid var(--edge);
  padding: 0 15px;
  color: var(--muted);
  font-size: 10px;
  min-width: 0;
}
.status-left {
  display: flex;
  align-items: center;
  gap: 12px;
  min-width: 0;
}
.status-right {
  display: flex;
  align-items: center;
  gap: 12px;
  min-width: 0;
}
.outdated {
  display: inline-flex;
  align-items: center;
  gap: 4px;
  font: inherit;
  font-weight: 550;
  color: var(--tone);
  background: none;
  border: 0;
  padding: 0;
  cursor: pointer;
}
.health {
  display: inline-flex;
  align-items: center;
  gap: 5px;
  color: var(--tone);
  font-weight: 550;
}
.health .dot {
  width: 5px;
  height: 5px;
  border-radius: 1px;
  transform: rotate(45deg);
}

@media (max-width: 1150px) {
  .shell {
    grid-template-columns: 188px minmax(0, 1fr);
  }
  .main {
    padding-inline: 19px;
  }
}
@media (max-width: 900px) {
  .shell {
    grid-template-columns: minmax(0, 1fr);
    grid-template-rows: auto auto minmax(0, 1fr) 31px;
  }
  .sidebar {
    grid-row: 1;
    position: static;
    height: auto;
    display: grid;
    grid-template-columns: auto 1fr;
    gap: 11px;
    padding: 0 13px;
    border-right: 0;
    border-bottom: 1px solid var(--edge);
  }
  .sidebar::after {
    display: none;
  }
  .nav-link[aria-current='page']::before {
    left: 8px;
    right: 8px;
    top: auto;
    bottom: -1px;
    width: auto;
    height: 2px;
  }
  .side-brand {
    min-height: 53px;
    padding: 0;
    border: 0;
  }
  .sidebar nav {
    display: flex;
    justify-content: safe flex-end;
    align-items: center;
    gap: 2px;
    min-width: 0;
    overflow-x: auto;
    overflow-y: hidden;
    scrollbar-width: none;
    --fade-start: 0px;
    --fade-end: 0px;
    mask-image: linear-gradient(to right, transparent, var(--ink) var(--fade-start), var(--ink) calc(100% - var(--fade-end)), transparent);
  }
  .sidebar nav.fade-start {
    --fade-start: 24px;
  }
  .sidebar nav.fade-end {
    --fade-end: 24px;
  }
  .nav-group {
    display: flex;
    padding: 0;
    gap: 2px;
  }
  .nav-group p,
  .profile,
  .indicator {
    display: none;
  }
  .nav-link {
    padding: 5px 7px;
    font-size: 12px;
    gap: 5px;
    white-space: nowrap;
  }
  .nav-link + .nav-link {
    margin: 0;
  }
  .topbar {
    min-height: 48px;
    padding: 0 13px;
  }
  .mobile-identity {
    display: flex;
    align-items: center;
    gap: 4px;
  }
  .mobile-identity .avatar {
    width: 22px;
    height: 22px;
    font-size: 11px;
  }

  .command-button {
    min-width: 0;
  }
}
@media (max-width: 650px) {
  .sidebar {
    gap: 5px;
  }
  .nav-link {
    padding-inline: 5px;
    font-size: 11px;
  }
  .nav-link > .icon {
    display: none;
  }
  .top-actions {
    gap: 6px;
  }
  .prefs {
    gap: 4px;
  }
  .crumb-instance,
  .crumb-sep {
    display: none;
  }
  .command-button {
    width: 29px;
    justify-content: center;
    padding: 0;
  }
  .command-button span,
  .command-button kbd {
    display: none;
  }
  .main {
    padding: 19px 13px 24px;
  }
}
@media (max-width: 350px) {
  .crumb {
    display: none;
  }
  .top-actions {
    margin-left: auto;
  }
  .nav-link {
    padding-inline: 4px;
  }
}
</style>
