<script setup lang="ts">
import { computed, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import { NPopover } from 'naive-ui'
import { build, buildLabel, PROJECT_URL } from '../buildinfo'
import { dateTimeSeconds } from '../format'
import AppIcon from './AppIcon.vue'

const { t } = useI18n()

const label = buildLabel(build)
const copied = ref(false)

const rows = computed(() => [
  { key: 'version', label: t('build.version'), value: label },
  { key: 'commit', label: t('build.commit'), value: build.commit || '—' },
  { key: 'commitTime', label: t('build.commitTime'), value: build.commitTime ? dateTimeSeconds(build.commitTime) : '—' },
  { key: 'dirty', label: t('build.dirty'), value: build.dirty ? t('build.dirtyYes') : t('build.dirtyNo') },
])

async function copy() {
  const text = [
    `rulegram ${label}${build.dirty ? ' (dirty)' : ''}`,
    `commit: ${build.commit || '-'}`,
    `commit time: ${build.commitTime || '-'}`,
    `dirty: ${build.dirty}`,
  ].join('\n')
  await navigator.clipboard.writeText(text)
  copied.value = true
  setTimeout(() => (copied.value = false), 1500)
}
</script>

<template>
  <span class="build-stamp">
    <NPopover trigger="click" placement="top-end" :show-arrow="false">
      <template #trigger>
        <button type="button" class="stamp mono" :title="t('build.details')" data-testid="build-label">
          {{ label }}<span v-if="build.dirty" class="dirty" data-testid="build-dirty">dirty</span>
        </button>
      </template>
      <div class="build-pop">
        <p class="build-head">{{ t('build.details') }}</p>
        <dl>
          <template v-for="r in rows" :key="r.key">
            <dt>{{ r.label }}</dt>
            <dd class="mono" :data-testid="`build-${r.key}`">{{ r.value }}</dd>
          </template>
        </dl>
        <button type="button" class="copy" data-testid="build-copy" @click="copy">
          <AppIcon :name="copied ? 'check' : 'copy'" :size="13" />{{ copied ? t('build.copied') : t('build.copy') }}
        </button>
      </div>
    </NPopover>
    <a class="project" :href="PROJECT_URL" target="_blank" rel="noopener noreferrer" :title="t('build.project')" data-testid="project-link">GitHub</a>
  </span>
</template>

<style scoped>
.build-stamp {
  display: inline-flex;
  align-items: center;
  gap: 10px;
  min-width: 0;
}
.stamp,
.copy {
  font: inherit;
  color: inherit;
  background: none;
  border: 0;
  padding: 0;
  cursor: pointer;
  display: inline-flex;
  align-items: center;
  gap: 5px;
}
.stamp:hover,
.project:hover {
  color: var(--ink);
}
.dirty {
  color: var(--warning);
  font-weight: 600;
}
.project {
  color: inherit;
  text-decoration: none;
}
.build-pop {
  min-width: 260px;
  font-size: 12px;
}
.build-head {
  margin: 0 0 8px;
  font-weight: 600;
}
dl {
  display: grid;
  grid-template-columns: auto minmax(0, 1fr);
  gap: 4px 12px;
  margin: 0 0 10px;
}
dt {
  color: var(--muted);
}
dd {
  margin: 0;
  overflow-wrap: anywhere;
}
.copy {
  color: var(--muted);
}
.copy:hover {
  color: var(--ink);
}
</style>
