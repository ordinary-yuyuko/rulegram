import type { IconName } from './components/icons'

export interface NavItem {
  name: string
  path: string
  icon: IconName
}

export interface NavGroup {
  label: string
  items: NavItem[]
}

export const navGroups: NavGroup[] = [
  { label: 'nav.workspace', items: [{ name: 'home', path: '/', icon: 'home' }] },
  { label: 'nav.access', items: [{ name: 'devices', path: '/devices', icon: 'devices' }] },
]

export const navItems: NavItem[] = navGroups.flatMap((g) => g.items)
