import { computed, onScopeDispose, ref, shallowRef, watch } from 'vue'
import { checkBlueprintGraph } from '../api/gen/sdk.gen'
import type { BlueprintCheck, BlueprintProblem, Condition, Graph, Shape } from '../api/gen/types.gen'
import { unwrap } from '../api/result'

export const CHECK_DELAY = 300

export interface CheckResult {
  errors: BlueprintProblem[]
  warnings: BlueprintProblem[]
  refInputs: Record<string, Condition>
  scope: Record<string, Shape>
}

export interface GraphCheckOptions {
  groupId: () => number
  graph: () => Graph | null
  readonly: () => boolean
}

export function checkKey(graph: Graph): string {
  return JSON.stringify({ ...graph, nodes: (graph.nodes ?? []).map((n) => ({ ...n, position: undefined })) })
}

function normalize(r: BlueprintCheck): CheckResult {
  return { errors: r.errors ?? [], warnings: r.warnings ?? [], refInputs: r.ref_inputs ?? {}, scope: r.scope ?? {} }
}

export function useGraphCheck(opts: GraphCheckOptions) {
  const result = shallowRef<CheckResult | null>(null)
  const failed = ref(false)
  const key = computed(() => {
    const g = opts.graph()
    return g ? checkKey(g) : null
  })
  let seq = 0
  let timer: ReturnType<typeof setTimeout> | undefined

  function cancel() {
    clearTimeout(timer)
    timer = undefined
  }

  async function run() {
    const graph = opts.graph()
    if (!graph || opts.readonly()) return
    const n = ++seq
    try {
      const r = normalize(unwrap(await checkBlueprintGraph({ path: { group_id: opts.groupId() }, body: { graph } })))
      if (n !== seq) return
      result.value = r
      failed.value = false
    } catch {
      if (n === seq) failed.value = true
    }
  }

  function schedule() {
    cancel()
    if (key.value === null || opts.readonly()) return
    timer = setTimeout(() => {
      timer = undefined
      void run()
    }, CHECK_DELAY)
  }

  watch([key, () => opts.readonly()], schedule, { immediate: true })

  onScopeDispose(cancel)

  function reset() {
    seq++
    result.value = null
    failed.value = false
    schedule()
  }

  function retry() {
    cancel()
    void run()
  }

  return {
    result,
    errors: computed(() => result.value?.errors ?? []),
    warnings: computed(() => result.value?.warnings ?? []),
    refInputs: computed(() => result.value?.refInputs ?? {}),
    scope: computed(() => result.value?.scope ?? {}),
    failed,
    reset,
    retry,
  }
}
