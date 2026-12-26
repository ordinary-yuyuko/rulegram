<script setup lang="ts">
import { useIssueText, type IssueLike } from '../text'

const props = defineProps<{ codes: IssueLike[]; id?: string; source?: string }>()
const text = useIssueText()

const MAX_SLICE = 40

function slice(item: IssueLike): string | null {
  if (typeof item === 'string' || props.source === undefined) return null
  const { from, to } = item as { from?: number; to?: number }
  if (from === undefined || to === undefined || to <= from) return null
  const s = props.source.slice(from, to)
  return s.length > MAX_SLICE ? `${s.slice(0, MAX_SLICE)}…` : s || null
}
</script>

<template>
  <p
    v-if="codes.length"
    :id="id"
    class="error"
    role="alert"
    :data-issue-path="typeof codes[0] === 'object' && 'path' in codes[0] ? (codes[0].path as string) : undefined"
  >
    <template
      v-for="(c, i) in codes"
      :key="i"
    >
      <template v-if="i">
        ·
      </template>{{ text.error(c) }}<code
        v-if="slice(c)"
        class="bp-issue-slice mono"
        data-testid="issue-slice"
      >{{ slice(c) }}</code>
    </template>
  </p>
</template>

<style scoped>
.bp-issue-slice {
  margin-left: 6px;
  padding: 0 4px;
  border-radius: 3px;
  background: color-mix(in srgb, var(--red) 12%, transparent);
  color: var(--red);
  text-decoration: underline wavy var(--red);
  text-decoration-skip-ink: none;
  text-underline-offset: 3px;
  white-space: pre-wrap;
  overflow-wrap: anywhere;
}
</style>
