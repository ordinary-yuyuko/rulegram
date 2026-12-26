import type { BlueprintOptions } from '../api/gen/types.gen'
import raw from './static.gen.json'

type Filled<T, K extends keyof T> = T & { [P in K]-?: NonNullable<T[P]> }

// static.gen.json 由 make gen（madoumaki static）从 Go 代码生成，形状和接口返回的一样。
// mock 和测试里的节点种类、端口、事件、限额、群权限动作都从这里取，不另抄一份。
export const STATIC = raw as {
  blueprint_options: Filled<BlueprintOptions, 'node_kinds' | 'events' | 'type_groups'>
  group_actions: string[]
}
