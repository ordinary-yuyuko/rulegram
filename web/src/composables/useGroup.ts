import { inject, type InjectionKey, type Ref } from 'vue'
import type { GroupBody } from '../api/gen/types.gen'

export interface GroupContext {
  group: Ref<GroupBody>
  setGroup: (g: GroupBody) => void
  reload: () => Promise<void>
}

export const groupKey: InjectionKey<GroupContext> = Symbol('group')

export function useGroup(): GroupContext {
  const ctx = inject(groupKey)
  if (!ctx) throw new Error('useGroup must be used inside GroupLayout')
  return ctx
}
