<script setup lang="ts">
import { data, term, termOr } from './terms'

const portKind: Record<string, string> = {
  exec_in: '执行输入',
  exec_out: '执行输出',
  data_in: '数据输入',
  var: '输出变量',
}

const kinds = data.node_kinds.map((k) => ({
  kind: k.kind,
  name: term(`blueprintTerms.kind.${k.kind}`),
  desc: term(`blueprintTerms.kindDesc.${k.kind}`),
  prefix: k.ref_prefix,
  ports: k.ports.map((p) => ({
    name: termOr(`blueprintTerms.port.${p.name}`, p.name),
    raw: p.name,
    kind: portKind[p.kind] ?? p.kind,
    type: p.type ? termOr(`blueprintTerms.type.${p.type}`, p.type) : '',
    required: p.required ? '是' : '',
  })),
}))
</script>

<template>
  <div v-for="k in kinds" :key="k.kind">
    <h3 :id="k.kind" tabindex="-1">
      {{ k.name }} <a class="header-anchor" :href="`#${k.kind}`" :aria-label="`${k.name}的永久链接`">&ZeroWidthSpace;</a>
    </h3>
    <p>{{ k.desc }}</p>
    <p>
      代码名 <code>{{ k.kind }}</code>，蓝图引用名默认以 <code>{{ k.prefix }}</code> 开头。
    </p>
    <table>
      <thead>
        <tr><th>端口</th><th>类别</th><th>类型</th><th>必须接</th></tr>
      </thead>
      <tbody>
        <tr v-for="p in k.ports" :key="p.raw">
          <td>{{ p.name }} <code>{{ p.raw }}</code></td>
          <td>{{ p.kind }}</td>
          <td>{{ p.type }}</td>
          <td>{{ p.required }}</td>
        </tr>
      </tbody>
    </table>
  </div>
</template>
