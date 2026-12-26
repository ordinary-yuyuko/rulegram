import { h } from 'vue'
import DefaultTheme from 'vitepress/theme'
import type { Theme } from 'vitepress'
import VersionSwitch from './VersionSwitch.vue'
import VersionBanner from './VersionBanner.vue'
import MarkdownLink from './MarkdownLink.vue'

export default {
  extends: DefaultTheme,
  Layout: () =>
    h(DefaultTheme.Layout, null, {
      'layout-top': () => h(VersionBanner),
      'nav-bar-content-after': () => h(VersionSwitch),
      'doc-footer-before': () => h(MarkdownLink),
    }),
} satisfies Theme
