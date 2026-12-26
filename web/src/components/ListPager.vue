<script setup lang="ts">
import { computed } from 'vue'
import { useI18n } from 'vue-i18n'
import AppIcon from './AppIcon.vue'

const props = defineProps<{ page: number; total: number; pageSize: number; disabled?: boolean }>()
const emit = defineEmits<{ 'update:page': [page: number] }>()
const { t } = useI18n()

const pages = computed(() => Math.max(1, Math.ceil(props.total / props.pageSize)))

const slots = computed<(number | 'gap')[]>(() => {
  const last = pages.value
  const cur = Math.min(Math.max(props.page, 1), last)
  if (last <= 7) return Array.from({ length: last }, (_, i) => i + 1)
  const from = Math.max(2, Math.min(cur - 1, last - 4))
  const to = Math.min(last - 1, Math.max(cur + 1, 5))
  const out: (number | 'gap')[] = [1]
  if (from > 2) out.push('gap')
  for (let n = from; n <= to; n++) out.push(n)
  if (to < last - 1) out.push('gap')
  out.push(last)
  return out
})

function go(n: number) {
  if (props.disabled || n < 1 || n > pages.value || n === props.page) return
  emit('update:page', n)
}
</script>

<template>
  <div
    class="rg-pager"
    data-testid="pager"
  >
    <span
      class="rg-pager-total"
      data-testid="pager-total"
    >{{ t('common.pager.total', { n: total }) }}</span>
    <nav
      v-if="pages > 1"
      class="rg-pager-pages"
      :aria-label="t('common.pager.label')"
    >
      <button
        type="button"
        class="rg-pager-step"
        :disabled="disabled || page <= 1"
        :aria-label="t('common.pager.prev')"
        :title="t('common.pager.prev')"
        data-testid="pager-prev"
        @click="go(page - 1)"
      >
        <AppIcon
          name="chevron"
          :size="13"
          class="rg-pager-flip"
        />
      </button>
      <template
        v-for="(s, i) in slots"
        :key="`${s}-${i}`"
      >
        <span
          v-if="s === 'gap'"
          class="rg-pager-gap"
          aria-hidden="true"
        >…</span>
        <button
          v-else
          type="button"
          class="rg-pager-num mono"
          :aria-current="s === page ? 'page' : undefined"
          :aria-label="t('common.pager.page', { n: s })"
          :disabled="disabled && s !== page"
          :data-testid="`pager-page-${s}`"
          @click="go(s)"
        >
          {{ s }}
        </button>
      </template>
      <button
        type="button"
        class="rg-pager-step"
        :disabled="disabled || page >= pages"
        :aria-label="t('common.pager.next')"
        :title="t('common.pager.next')"
        data-testid="pager-next"
        @click="go(page + 1)"
      >
        <AppIcon
          name="chevron"
          :size="13"
        />
      </button>
    </nav>
  </div>
</template>

<style scoped>
.rg-pager {
  display: flex;
  flex-wrap: wrap;
  align-items: center;
  justify-content: space-between;
  gap: 8px 14px;
  min-height: 43px;
  padding: 6px 15px;
  border-top: 1px solid var(--edge);
  color: var(--muted);
  font-size: 11px;
}
.rg-pager-total {
  font-variant-numeric: tabular-nums;
}
.rg-pager-pages {
  display: flex;
  flex-wrap: wrap;
  align-items: center;
  gap: 3px;
}
.rg-pager-step,
.rg-pager-num {
  display: inline-grid;
  place-items: center;
  min-width: 28px;
  height: 28px;
  padding: 0 7px;
  border: 1px solid transparent;
  border-radius: 5px;
  background: transparent;
  color: var(--soft);
  font: 600 11px / 1 var(--mono);
  font-variant-numeric: tabular-nums;
  cursor: pointer;
  transition:
    background-color 0.16s,
    border-color 0.16s,
    color 0.16s;
}
.rg-pager-step {
  border-color: var(--edge);
}
.rg-pager-step:hover:not(:disabled),
.rg-pager-num:hover:not(:disabled):not([aria-current='page']) {
  background: var(--hover);
  color: var(--ink);
}
.rg-pager-num[aria-current='page'] {
  border-color: color-mix(in srgb, var(--accent) 40%, var(--edge));
  background: var(--accent-soft);
  color: var(--accent);
  cursor: default;
}
.rg-pager-step:disabled,
.rg-pager-num:disabled {
  opacity: 0.48;
  cursor: default;
}
.rg-pager-gap {
  min-width: 18px;
  color: var(--muted);
  text-align: center;
}
.rg-pager-flip {
  transform: rotate(180deg);
}
@media (prefers-reduced-motion: reduce) {
  .rg-pager-step,
  .rg-pager-num {
    transition: none;
  }
}
@media (max-width: 650px) {
  .rg-pager {
    padding: 6px 9px;
  }
}
</style>
