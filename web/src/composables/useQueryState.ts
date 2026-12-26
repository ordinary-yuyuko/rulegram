import { reactive, watch } from 'vue'
import { useRoute, useRouter, type LocationQuery, type LocationQueryRaw, type LocationQueryValue } from 'vue-router'

export type RawQueryValue = LocationQueryValue | LocationQueryValue[] | undefined
export type FormattedQueryValue = string | string[] | undefined

export interface QueryField<T> {
  default: T
  parse: (raw: RawQueryValue) => T
  format: (value: T) => FormattedQueryValue
}

type Values<D> = { [K in keyof D]: D[K] extends QueryField<infer T> ? T : never }

function first(raw: RawQueryValue): string | undefined {
  const v = Array.isArray(raw) ? raw[0] : raw
  return typeof v === 'string' ? v : undefined
}

export function queryString(def = ''): QueryField<string> {
  return { default: def, parse: (raw) => first(raw) ?? def, format: (v) => v }
}

export function queryInt(def = 1, min = 1): QueryField<number> {
  return {
    default: def,
    parse: (raw) => {
      const s = first(raw)
      const n = s !== undefined && /^\d+$/.test(s) ? Number(s) : NaN
      return Number.isSafeInteger(n) && n >= min ? n : def
    },
    format: (v) => String(v),
  }
}

export function queryList(): QueryField<string[]> {
  return {
    default: [],
    parse: (raw) => (Array.isArray(raw) ? raw : [raw]).filter((v): v is string => typeof v === 'string' && v !== ''),
    format: (v) => [...v],
  }
}

function same(a: FormattedQueryValue, b: FormattedQueryValue): boolean {
  return JSON.stringify(a ?? null) === JSON.stringify(b ?? null)
}

function empty(v: FormattedQueryValue): boolean {
  return v === undefined || v === '' || (Array.isArray(v) && v.length === 0)
}

// eslint-disable-next-line @typescript-eslint/no-explicit-any -- QueryField<T> is invariant in T, so no narrower constraint accepts every field type
export function useQueryState<D extends Record<string, QueryField<any>>>(defs: D) {
  const route = useRoute()
  const router = useRouter()
  const keys = Object.keys(defs) as (keyof D & string)[]
  const ownName = route.name

  const parseAll = (query: LocationQuery) => Object.fromEntries(keys.map((k) => [k, defs[k].parse(query[k])])) as Values<D>
  const values = reactive(parseAll(route.query)) as Values<D>

  function assign(next: Partial<Values<D>>) {
    const target = values as Record<string, unknown>
    for (const k of keys) {
      if (!(k in next)) continue
      if (!same(defs[k].format(target[k]), defs[k].format(next[k]))) target[k] = next[k]
    }
  }

  function set(patch: Partial<Values<D>>) {
    assign(patch)
    const query: LocationQueryRaw = { ...route.query }
    const drop = new Set<string>()
    for (const k of keys) {
      const f = defs[k]
      const out = f.format((values as Record<string, unknown>)[k])
      if (empty(out) || same(out, f.format(f.default))) drop.add(k)
      else query[k] = out
    }
    void router.replace({ query: Object.fromEntries(Object.entries(query).filter(([k]) => !drop.has(k))) })
  }

  watch(
    () => route.query,
    (query) => {
      if (route.name !== ownName) return
      assign(parseAll(query))
    },
  )

  return { values, set }
}
