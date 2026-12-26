<script setup lang="ts">
import { computed } from 'vue'
import { useData, withBase } from 'vitepress'

const { page } = useData()
const href = computed(() => withBase('/' + page.value.relativePath.replace(/\.md$/, '') + '.md'))
</script>

<template>
  <p class="markdown-link">
    <a :href="href" target="_blank">以 Markdown 查看此页</a> · <a :href="withBase('/llms.txt')" target="_blank">llms.txt</a>
  </p>
</template>

<style scoped>
.markdown-link {
  margin: 32px 0 0;
  font-size: 13px;
  color: var(--vp-c-text-3);
}
.markdown-link a {
  color: var(--vp-c-text-2);
}
.markdown-link a:hover {
  color: var(--vp-c-brand-1);
}
</style>
