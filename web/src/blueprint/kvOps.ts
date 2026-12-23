import type { KVConfig, KVExpiry, KVIf, KVOp } from './config'

export type KVGroup = 'value' | 'set' | 'hash'
export type KVTextField = 'key' | 'member' | 'field' | 'value' | 'amount' | 'seconds' | 'expires_in'

export interface KVOpSpec {
  write: boolean
  group: KVGroup
  fields: KVTextField[]
  command: string
  result: string[]
}

const READ_RESULT = ['exists', 'value', 'number', 'bool']

export const KV_OPS: Record<KVOp, KVOpSpec> = {
  get: { write: false, group: 'value', fields: ['key'], command: 'GET', result: READ_RESULT },
  exists: { write: false, group: 'value', fields: ['key'], command: 'EXISTS', result: ['value'] },
  ttl: { write: false, group: 'value', fields: ['key'], command: 'TTL', result: ['value'] },
  set_has: { write: false, group: 'set', fields: ['key', 'member'], command: 'SISMEMBER', result: ['value'] },
  set_size: { write: false, group: 'set', fields: ['key'], command: 'SCARD', result: ['value'] },
  hash_get: { write: false, group: 'hash', fields: ['key', 'field'], command: 'HGET', result: READ_RESULT },
  hash_has: { write: false, group: 'hash', fields: ['key', 'field'], command: 'HEXISTS', result: ['value'] },
  hash_size: { write: false, group: 'hash', fields: ['key'], command: 'HLEN', result: ['value'] },
  set: { write: true, group: 'value', fields: ['key', 'value'], command: 'SET', result: ['ok', 'full'] },
  delete: { write: true, group: 'value', fields: ['key'], command: 'DEL', result: ['value', 'full'] },
  incr: { write: true, group: 'value', fields: ['key', 'amount'], command: 'INCRBY', result: ['value', 'full'] },
  expire: { write: true, group: 'value', fields: ['key', 'seconds'], command: 'EXPIRE', result: ['value', 'full'] },
  persist: { write: true, group: 'value', fields: ['key'], command: 'PERSIST', result: ['value', 'full'] },
  set_add: { write: true, group: 'set', fields: ['key', 'member'], command: 'SADD', result: ['value', 'full'] },
  set_remove: { write: true, group: 'set', fields: ['key', 'member'], command: 'SREM', result: ['value', 'full'] },
  hash_set: { write: true, group: 'hash', fields: ['key', 'field', 'value'], command: 'HSET', result: ['value', 'full'] },
  hash_delete: { write: true, group: 'hash', fields: ['key', 'field'], command: 'HDEL', result: ['value', 'full'] },
  hash_incr: { write: true, group: 'hash', fields: ['key', 'field', 'amount'], command: 'HINCRBY', result: ['value', 'full'] },
}

export const KV_GROUPS: KVGroup[] = ['value', 'set', 'hash']

export const KV_TEXT_FIELDS: KVTextField[] = ['key', 'member', 'field', 'value', 'amount', 'seconds', 'expires_in']

export function isKVOp(v: unknown): v is KVOp {
  return typeof v === 'string' && v in KV_OPS
}

export function opsFor(write: boolean, group: KVGroup): KVOp[] {
  return (Object.keys(KV_OPS) as KVOp[]).filter((op) => KV_OPS[op].write === write && KV_OPS[op].group === group)
}

export function defaultOp(write: boolean): KVOp {
  return write ? 'set' : 'get'
}

export function opOf(config: Partial<KVConfig> | undefined, write: boolean): KVOp {
  const op = config?.op
  return isKVOp(op) && KV_OPS[op].write === write ? op : defaultOp(write)
}

const DEFAULTS: Partial<Record<KVTextField, string>> = { amount: '1', seconds: '3600' }

export function changeOp(config: Partial<KVConfig>, op: KVOp): KVConfig {
  const out: KVConfig = { op, key: typeof config.key === 'string' ? config.key : '', max_wait: config.max_wait ?? 10 }
  for (const f of KV_OPS[op].fields) {
    if (f === 'key') continue
    const v = config[f]
    out[f] = typeof v === 'string' ? v : (DEFAULTS[f] ?? '')
  }
  if (op === 'set') {
    out.if = config.if ?? 'always'
    out.expiry = config.expiry ?? 'clear'
    if (out.expiry === 'seconds') out.expires_in = config.expires_in ?? '3600'
  }
  return out
}

export function setExpiry(config: KVConfig, expiry: KVExpiry): KVConfig {
  const out: KVConfig = { ...config, expiry }
  if (expiry === 'seconds') out.expires_in = config.expires_in ?? '3600'
  else delete out.expires_in
  return out
}

export function setIf(config: KVConfig, cond: KVIf): KVConfig {
  return { ...config, if: cond }
}

export interface Amount {
  dec: boolean
  n: string
}

export function splitAmount(amount: string | undefined): Amount {
  const a = amount ?? '1'
  return a.startsWith('-') ? { dec: true, n: a.slice(1) } : { dec: false, n: a }
}

export function joinAmount(a: Amount): string {
  return a.dec ? `-${a.n}` : a.n
}
