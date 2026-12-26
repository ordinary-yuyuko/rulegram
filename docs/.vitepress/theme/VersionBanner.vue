<script setup lang="ts">
import { computed, watchEffect } from 'vue'
import { useData, useRoute } from 'vitepress'
import { useVersions } from './versions'

const { theme, site } = useData()
const route = useRoute()
const versions = useVersions()

const latestHref = computed(() => {
  const base = site.value.base
  return '/' + (route.path.startsWith(base) ? route.path.slice(base.length) : '')
})

const message = computed(() => {
  if (site.value.base === '/') return ''
  if (theme.value.docsVersion === 'dev') return '这是开发版文档，跟随 master 分支更新，可能写着还没发布的功能。'
  const latest = versions.value?.latest
  return latest && latest !== theme.value.docsVersion ? `这是 ${theme.value.docsVersion} 版的文档，最新正式版是 ${latest}。` : ''
})

// 默认主题的导航栏是 fixed 的，layout-top 里的内容要把高度告诉它，否则会被导航栏盖住。
watchEffect(() => {
  if (typeof document === 'undefined') return
  document.documentElement.style.setProperty('--vp-layout-top-height', message.value ? '36px' : '0px')
})
</script>

<template>
  <div v-if="message" class="version-banner">
    {{ message }}<a v-if="versions?.latest" :href="latestHref">看最新正式版的这一页</a>
  </div>
</template>

<style scoped>
.version-banner {
  position: fixed;
  top: 0;
  left: 0;
  right: 0;
  z-index: var(--vp-z-index-layout-top);
  height: 36px;
  line-height: 36px;
  overflow: hidden;
  white-space: nowrap;
  text-overflow: ellipsis;
  padding: 0 24px;
  text-align: center;
  font-size: 14px;
  color: var(--vp-c-warning-1);
  background: var(--vp-c-warning-soft);
}
.version-banner a {
  margin-left: 8px;
  text-decoration: underline;
}
</style>
