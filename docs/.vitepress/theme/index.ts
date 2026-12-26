import { h } from 'vue'
import DefaultTheme from 'vitepress/theme-without-fonts'
import type { Theme } from 'vitepress'
import VersionSwitch from './VersionSwitch.vue'
import VersionBanner from './VersionBanner.vue'
import MarkdownLink from './MarkdownLink.vue'
import AskAI from './AskAI.vue'
import './style.css'

export default {
  extends: DefaultTheme,
  Layout: () =>
    h(DefaultTheme.Layout, null, {
      'layout-top': () => h(VersionBanner),
      'nav-bar-content-after': () => h(VersionSwitch),
      'home-hero-after': () => h(AskAI),
      'doc-footer-before': () => h(MarkdownLink),
    }),
} satisfies Theme
