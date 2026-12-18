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
  error: {
    unauthorized: 'Please log in first',
    forbidden: 'Permission denied',
    notFound: 'Not found',
    tooManyRequests: 'Too many requests, please try again later',
    unavailable: 'Service unavailable, please try again later',
  },
}

export default en
