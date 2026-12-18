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
  error: {
    unauthorized: '请先登录',
    forbidden: '没有权限',
    notFound: '找不到请求的内容',
    tooManyRequests: '操作太频繁，请稍后再试',
    unavailable: '服务暂时不可用，请稍后再试',
  },
} as const
