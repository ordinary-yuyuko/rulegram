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
