import type { IconName } from './components/icons'
import type { MeBody } from './api/gen/types.gen'
import { PROJECT_URL } from './buildinfo'

export interface NavItem {
  name: string
  path: string
  icon: IconName
  external?: boolean
}

export interface NavGroup {
  label: string
  rootOnly?: boolean
  items: NavItem[]
}

export const navGroups: NavGroup[] = [
  {
    label: 'nav.workspace',
    items: [
      { name: 'home', path: '/', icon: 'home' },
      { name: 'groups', path: '/groups', icon: 'groups' },
      { name: 'myBots', path: '/my/bots', icon: 'telegram' },
    ],
  },
  { label: 'nav.access', items: [{ name: 'devices', path: '/devices', icon: 'devices' }] },
  {
    label: 'nav.root',
    rootOnly: true,
    items: [
      { name: 'rootGroups', path: '/root/groups', icon: 'globe' },
      { name: 'rootAccess', path: '/root/access', icon: 'gate' },
      { name: 'rootBots', path: '/root/bots', icon: 'stack' },
      { name: 'rootLLMUpstreams', path: '/root/llm-upstreams', icon: 'plug' },
      { name: 'rootUsage', path: '/root/usage', icon: 'usage' },
      { name: 'rootSettings', path: '/root/settings', icon: 'settings' },
    ],
  },
  { label: 'nav.docs', items: [{ name: 'github', path: PROJECT_URL, icon: 'book', external: true }] },
]

export const navItems: NavItem[] = navGroups.flatMap((g) => g.items)

export type Scope = MeBody['scope']

const BOTS_SCOPE_NAV: ReadonlySet<string> = new Set(['myBots', 'devices'])

export const BOTS_SCOPE_HOME = '/my/bots'

export function allowedInScope(navName: unknown, scope: Scope): boolean {
  return scope !== 'bots' || (typeof navName === 'string' && BOTS_SCOPE_NAV.has(navName))
}

export function visibleNavGroups(isRoot: boolean, scope: Scope): NavGroup[] {
  return navGroups
    .filter((g) => isRoot || !g.rootOnly)
     
    .map((g) => ({ ...g, items: g.items.filter((i) => i.external || allowedInScope(i.name, scope)) }))
    .filter((g) => g.items.length > 0)
}
