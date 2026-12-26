<script setup>
import { data } from '../.vitepress/theme/terms'

const labels = {
  nodes: ['一张蓝图最多几个节点', '个'],
  name: ['节点名称、问题 ID、选项名最长', '个字符'],
  description: ['蓝图简介最长', '个字符'],
  node_description: ['节点简介最长', '个字符'],
  ref: ['蓝图引用名最长', '个字符'],
  questions: ['一个决策节点最多几个问题', '个'],
  options: ['一道选择题最多几个选项', '个'],
  instructions: ['问题说明最长', '个字符'],
  label: ['标签最长', '个字符'],
  labels_per_node: ['一个添加标签节点最多几个标签', '个'],
  labels_per_record: ['一条执行记录最多几个标签', '个'],
  expr: ['条件表达式最长', '个字符'],
  template: ['文案模板最长', '个字符'],
  mentions: ['发送消息时最多 @ 几个指定的人', '个'],
  dm_recipients: ['私聊管理员最多发给几个人', '个'],
  delete_after: ['发出的消息最多多久后自动删除', '秒'],
  mute_seconds: ['禁言最长（0 是永久）', '秒'],
  kv_max_wait_min: ['读 KV、写 KV 的「最长等待」最少设', '秒'],
  kv_max_wait_max: ['读 KV、写 KV 的「最长等待」最多设', '秒'],
}

for (const k of Object.keys(data.limits)) {
  if (!labels[k]) throw new Error(`docs: docs/reference/limits.md 里没有限额 ${k} 的说明`)
}

function human(sec) {
  const d = Math.floor(sec / 86400), h = Math.floor((sec % 86400) / 3600)
  if (sec % 3600 !== 0 || sec < 3600) return ''
  return `（${[d && d + ' 天', h && h + ' 小时'].filter(Boolean).join(' ')}）`
}

const rows = Object.entries(labels).map(([k, [label, unit]]) => {
  const v = data.limits[k]
  return { key: k, label, value: `${v} ${unit}${unit === '秒' ? human(v) : ''}` }
})
</script>

# 限额

这些上限写在代码里，所有实例都一样，管理面板的输入框也按它们校验。

<table>
  <thead><tr><th>项目</th><th>上限</th></tr></thead>
  <tbody>
    <tr v-for="r in rows" :key="r.key"><td>{{ r.label }}</td><td>{{ r.value }}</td></tr>
  </tbody>
</table>
