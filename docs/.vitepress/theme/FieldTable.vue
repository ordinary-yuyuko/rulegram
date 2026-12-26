<script setup lang="ts">
import { computed } from 'vue'
import { shapeLabel, type Shape } from './terms'

const props = defineProps<{
  fields: { name: string; shape: Shape }[]
  desc: Record<string, string>
  sub?: Record<string, Record<string, string>>
  prefix?: string
}>()

type Row = { path: string; type: string; values: string[]; desc: string }

function describe(path: string, name: string, table: Record<string, string>): string {
  const d = table[name]
  if (d === undefined) throw new Error(`docs: docs/reference/fields.ts 里没有 ${path} 的说明`)
  return d
}

const rows = computed(() => {
  const out: Row[] = []
  const add = (prefix: string, fields: { name: string; shape: Shape }[], table: Record<string, string>) => {
    for (const f of fields) {
      const path = prefix ? `${prefix}.${f.name}` : f.name
      out.push({ path, type: shapeLabel(f.shape), values: f.shape.values ?? [], desc: describe(path, f.name, table) })
      if (props.sub && f.shape.kind === 'struct' && f.shape.fields) {
        const sub = props.sub[f.name]
        if (typeof sub !== 'object') throw new Error(`docs: docs/reference/fields.ts 里没有 ${path} 下各字段的说明`)
        add(path, Object.entries(f.shape.fields).map(([name, shape]) => ({ name, shape })), sub)
      }
    }
  }
  add(props.prefix ?? '', props.fields, props.desc)
  return out
})
</script>

<template>
  <table>
    <thead>
      <tr><th>字段</th><th>类型</th><th>说明</th></tr>
    </thead>
    <tbody>
      <tr v-for="r in rows" :key="r.path">
        <td><code>{{ r.path }}</code></td>
        <td>{{ r.type }}</td>
        <td>
          {{ r.desc }}
          <template v-if="r.values.length">
            取值：<template v-for="(v, i) in r.values" :key="v"><template v-if="i">、</template><code>"{{ v }}"</code></template>
          </template>
        </td>
      </tr>
    </tbody>
  </table>
</template>
