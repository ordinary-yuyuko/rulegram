export default {
  app: {
    title: 'rulegram',
  },
  topbar: {
    logout: '登出',
    root: 'Root',
    localeSlot: '语言',
    themeSlot: '主题',
  },
  nav: {
    home: '首页',
    devices: '设备管理',
  },
  login: {
    title: '登录 rulegram',
    start: '用 Telegram 登录',
    openTelegram: '打开 Telegram',
    hint: '在 Telegram 中选择这个数字',
    expiresIn: '剩余时间 {time}',
    cancelled: '登录已取消',
    expired: '已过期',
    retry: '重新发起',
    tooManyRequests: '请求过于频繁，{seconds} 秒后可重试',
    unavailable: '服务暂不可用，请稍后再试',
  },
  home: {
    welcome: '欢迎，{name}',
    isRoot: '你是本实例的 Root',
  },
  error: {
    unauthorized: '请先登录',
    forbidden: '没有权限',
    notFound: '找不到请求的内容',
    tooManyRequests: '操作太频繁，请稍后再试',
    unavailable: '服务暂时不可用，请稍后再试',
  },
} as const
