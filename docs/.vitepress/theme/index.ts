import DefaultTheme from 'vitepress/theme'
import type { Theme } from 'vitepress'
import NodeList from './NodeList.vue'
import FieldTable from './FieldTable.vue'

export default {
  extends: DefaultTheme,
  enhanceApp({ app }) {
    app.component('NodeList', NodeList)
    app.component('FieldTable', FieldTable)
  },
} satisfies Theme
