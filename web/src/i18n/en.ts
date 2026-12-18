import type zhCN from './zh-CN'

type Widen<T> = { -readonly [K in keyof T]: T[K] extends string ? string : Widen<T[K]> }

const en: Widen<typeof zhCN> = {
  app: {
    title: 'rulegram',
  },
  topbar: {
    logout: 'Log out',
    root: 'Root',
    localeSlot: 'Language',
    themeSlot: 'Theme',
  },
  theme: {
    light: 'Light',
    dark: 'Dark',
    system: 'System',
  },
  nav: {
    home: 'Home',
    devices: 'Devices',
  },
  login: {
    title: 'Log in to rulegram',
    start: 'Log in with Telegram',
    openTelegram: 'Open Telegram',
    hint: 'Choose this number in Telegram',
    expiresIn: 'Time left {time}',
    cancelled: 'Login cancelled',
    expired: 'Expired',
    retry: 'Start again',
    tooManyRequests: 'Too many requests, retry in {seconds}s',
    unavailable: 'Service unavailable, please try again later',
  },
  home: {
    welcome: 'Welcome, {name}',
    isRoot: 'You are the Root of this instance',
    empty: 'Nothing here yet',
  },
  devices: {
    title: 'Devices',
    current: 'This device',
    ip: 'IP',
    lastUsed: 'Last used',
    logout: 'Log out',
    logoutAll: 'Log out all',
    confirmLogout: 'Log this device out?',
    confirmLogoutCurrent: 'This is the current device; you will need to log in again. Continue?',
    confirmLogoutAll: 'All devices will be logged out, including this one. Continue?',
    confirm: 'Confirm',
    cancel: 'Cancel',
    empty: 'No devices',
  },
  error: {
    unauthorized: 'Please log in first',
    forbidden: 'Permission denied',
    notFound: 'Not found',
    tooManyRequests: 'Too many requests, please try again later',
    unavailable: 'Service unavailable, please try again later',
  },
}

export default en
