<script setup lang="ts">
import { computed } from 'vue'
import { useData, withBase } from 'vitepress'

const { page } = useData()
const href = computed(() => withBase('/' + page.value.relativePath.replace(/\.md$/, '') + '.md'))
</script>

<template>
  <p class="markdown-link">
    <a :href="href" target="_blank">以 Markdown 查看此页</a><span class="sep" aria-hidden="true">◆</span><a :href="withBase('/llms.txt')" target="_blank">llms.txt</a>
  </p>
</template>

<style scoped>
.markdown-link {
  display: flex;
  flex-wrap: wrap;
  align-items: center;
  gap: 6px 10px;
  margin: 32px 0 0;
  padding-top: 12px;
  border-top: 1px solid var(--mm-edge);
  font-size: 12px;
  color: var(--mm-muted);
}
.markdown-link a {
  color: var(--mm-soft);
  text-decoration: underline;
  text-decoration-color: color-mix(in srgb, var(--mm-soft) 35%, transparent);
  text-underline-offset: 3px;
  transition: color 0.16s, text-decoration-color 0.16s;
}
.markdown-link a:hover {
  color: var(--mm-accent);
  text-decoration-color: var(--mm-accent);
}
.sep + a {
  font-family: var(--mm-mono);
}
.sep {
  font-size: 7px;
  color: color-mix(in srgb, var(--mm-accent) 65%, var(--mm-muted));
}
</style>
