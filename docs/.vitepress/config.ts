import { defineConfig } from 'vitepress'

const repo = 'https://github.com/madousho-ai/madoumaki'

export default defineConfig({
  lang: 'zh-CN',
  title: 'Madoumaki',
  description: '面向 Telegram 群的低代码 bot 框架',
  cleanUrls: true,
  lastUpdated: true,
  // docs/ 同时放着开发用的词汇表和草稿，不进站点。
  srcExclude: ['glossary.md', 'scratch/**'],
  sitemap: { hostname: 'https://madoumaki-docs.madousho.ai' },
  vite: {
    // 参考页直接读管理面板的中文文案（web/src/i18n），dev 服务器要能访问 docs/ 之外的文件。
    server: { fs: { allow: ['..'] } },
  },
  themeConfig: {
    nav: [
      { text: '指南', link: '/guide/getting-started' },
      { text: '部署', link: '/deploy/' },
      { text: '参考', link: '/reference/nodes' },
    ],
    sidebar: [
      {
        text: '开始',
        items: [{ text: '快速上手', link: '/guide/getting-started' }],
      },
      {
        text: '部署与运维',
        items: [
          { text: '用 Docker Compose 部署', link: '/deploy/' },
          { text: '配置项', link: '/deploy/config' },
        ],
      },
      {
        text: '参考',
        items: [
          { text: '节点', link: '/reference/nodes' },
          { text: '条件表达式', link: '/reference/expressions' },
          { text: '群KV库命令', link: '/reference/kv' },
          { text: '限额', link: '/reference/limits' },
        ],
      },
    ],
    socialLinks: [{ icon: 'github', link: repo }],
    editLink: { pattern: `${repo}/edit/master/docs/:path`, text: '在 GitHub 上编辑此页' },
    search: {
      provider: 'local',
      options: {
        translations: {
          button: { buttonText: '搜索', buttonAriaLabel: '搜索' },
          modal: {
            noResultsText: '没有找到',
            resetButtonTitle: '清空',
            footer: { selectText: '选择', navigateText: '切换', closeText: '关闭' },
          },
        },
      },
    },
    outline: { level: [2, 3], label: '本页内容' },
    docFooter: { prev: '上一页', next: '下一页' },
    lastUpdated: { text: '最后更新' },
    returnToTopLabel: '回到顶部',
    sidebarMenuLabel: '目录',
    darkModeSwitchLabel: '深色模式',
    lightModeSwitchTitle: '切换到浅色模式',
    darkModeSwitchTitle: '切换到深色模式',
    notFound: { title: '页面不存在', quote: '这个地址没有对应的文档。', linkText: '回到首页' },
    footer: { message: '以 MIT 许可证发布' },
  },
})
