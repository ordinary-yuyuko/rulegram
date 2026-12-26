import type { BlueprintOptions, Shape } from '../api/gen/types.gen'
import raw from './static.gen.json'

type Filled<T, K extends keyof T> = T & { [P in K]-?: NonNullable<T[P]> }

// static.gen.json 由 make gen（madoumaki static）从 Go 代码生成，形状和接口返回的一样。
// mock 和测试里的节点种类、端口、事件、限额、群权限动作都从这里取，不另抄一份。
// JSON 推出来的类型把可选字段写成 undefined，和生成的 Shape 对不上，所以经 unknown 转
export const STATIC = raw as unknown as {
  blueprint_options: Filled<BlueprintOptions, 'node_kinds' | 'events' | 'type_groups'>
  group_actions: string[]
  shapes: {
    types: { type: string; fields: { name: string; shape: Shape }[] }[]
    decision: { decision_protocol: boolean; question_type: string; shape: Shape }[]
    kv_ops: { op: string; write?: boolean; result: Shape }[]
    run: { root: string; shape: Shape }
  }
}
