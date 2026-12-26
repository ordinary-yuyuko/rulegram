<script setup>
import { data, term } from '../.vitepress/theme/terms'
import { kvFieldDesc } from './fields'

const ops = data.kv_ops.map((o) => ({
  op: o.op,
  write: !!o.write,
  name: term(`blueprintEditor.kv.ops.${o.op}`),
  desc: term(`blueprintEditor.kv.opDesc.${o.op}`),
  fields: Object.keys(kvFieldDesc).filter((n) => n in o.result.fields).map((name) => ({ name, shape: o.result.fields[name] })),
  extra: Object.keys(o.result.fields).filter((n) => !(n in kvFieldDesc)),
}))
for (const o of ops) {
  if (o.extra.length) throw new Error(`docs: docs/reference/fields.ts 里没有 KV 结果字段 ${o.extra.join(', ')} 的说明`)
}
const reads = ops.filter((o) => !o.write)
const writes = ops.filter((o) => o.write)
</script>

# 群KV库命令

每个群有一个自己的键值库，群里的蓝图共用，别的群看不到。读 KV 节点只能用读的命令，写 KV 节点只能用写的命令。命令的结果是节点的输出变量，在表达式里用蓝图引用名读，如 `kvdb1.value`。

键里不能有空白，可以用 <code v-pre>{{ 表达式 }}</code> 插入蓝图变量，如 <code v-pre>warn:{{ src.sender.id }}</code>。

## 读的命令

<template v-for="o in reads" :key="o.op">
<h3 :id="o.op">{{ o.name }} <code>{{ o.op }}</code></h3>
<p>{{ o.desc }}</p>
<FieldTable :fields="o.fields" :desc="kvFieldDesc" />
</template>

## 写的命令

<template v-for="o in writes" :key="o.op">
<h3 :id="o.op">{{ o.name }} <code>{{ o.op }}</code></h3>
<p>{{ o.desc }}</p>
<FieldTable :fields="o.fields" :desc="kvFieldDesc" />
</template>
