import { inject, onBeforeUnmount, ref, watchEffect, type InjectionKey, type Ref } from 'vue'

export const crumbTailKey: InjectionKey<Ref<string | null>> = Symbol('crumbTail')

export function useCrumbTail(text: () => string | null) {
  const tail = inject(crumbTailKey, null)
  if (!tail) return
  let mine: string | null = null
  watchEffect(() => (tail.value = mine = text()))
  // 换页时新页面可能先于旧页面卸载就写入了自己的名字，不能被旧页面清掉
  onBeforeUnmount(() => {
    if (tail.value === mine) tail.value = null
  })
}

export interface ShellGroup {
  id: number
  title: string
  actions: string[]
}

export const shellGroup = ref<ShellGroup | null>(null)
