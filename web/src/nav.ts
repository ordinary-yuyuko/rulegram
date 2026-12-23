import type { IconName } from './components/icons'

export interface NavItem {
  name: string
  path: string
  icon: IconName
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
]

export const navItems: NavItem[] = navGroups.flatMap((g) => g.items)

export function visibleNavGroups(isRoot: boolean): NavGroup[] {
  return navGroups.filter((g) => isRoot || !g.rootOnly)
}
