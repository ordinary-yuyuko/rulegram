<script setup lang="ts">
import { computed, ref, shallowRef, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { NButton, NModal, NSpin, useMessage } from 'naive-ui'
import { editGroupKv, getGroupKvEntry, listGroupKvMembers } from '../../api/gen/sdk.gen'
import type { GroupKvEditBody, GroupKvEntryDetail, GroupKvMember, GroupKvStatus } from '../../api/gen/types.gen'
import { statusOf, unwrap } from '../../api/result'
import { dateTime, relativeTime } from '../../format'
import AppIcon from '../AppIcon.vue'
import ListPager from '../ListPager.vue'
import { kvEditError, kvFailure, secondsOf, type KVEditError } from './kvErrors'

const MEMBERS_PAGE = 20

type Scope = 'value' | 'member' | 'field' | 'expiry'
type ExpiryMode = 'keep' | 'none' | 'in'
const EXPIRY_MODES: ExpiryMode[] = ['keep', 'none', 'in']

const props = defineProps<{ groupId: number; name: string | null; canManage: boolean }>()
const emit = defineEmits<{ close: []; delete: [name: string]; changed: [status: GroupKvStatus] }>()
const { t, locale } = useI18n()
const message = useMessage()

const show = computed({
  get: () => props.name !== null,
  set: (v) => {
    if (!v) emit('close')
  },
})

const entry = shallowRef<GroupKvEntryDetail | null>(null)
const loading = ref(false)
const error = ref<string | null>(null)
const members = shallowRef<GroupKvMember[]>([])
const membersTotal = ref(0)
const membersPage = ref(1)
const membersLoading = ref(false)
const membersError = ref<string | null>(null)

const valueDraft = ref('')
const expiryMode = ref<ExpiryMode>('keep')
const valueSeconds = ref('')
const memberDraft = ref('')
const fieldDraft = ref('')
const fieldValueDraft = ref('')
const expirySeconds = ref('')
const sending = ref<Scope | null>(null)
const failures = ref<Partial<Record<Scope, KVEditError>>>({})

const isHash = computed(() => entry.value?.type === 'hash')
const hasMembers = computed(() => entry.value?.type === 'set' || entry.value?.type === 'hash')
const manage = computed(() => props.canManage && entry.value !== null)

let generation = 0

function resetDrafts(e: GroupKvEntryDetail | null) {
  valueDraft.value = e?.value ?? ''
  expiryMode.value = 'keep'
  valueSeconds.value = ''
  expirySeconds.value = ''
}

async function load(soft = false) {
  const name = props.name
  const gen = ++generation
  if (!soft) {
    entry.value = null
    members.value = []
    membersTotal.value = 0
    membersPage.value = 1
    memberDraft.value = ''
    fieldDraft.value = ''
    fieldValueDraft.value = ''
    failures.value = {}
  }
  error.value = null
  if (name === null) return
  loading.value = !soft
  try {
    const e = unwrap(await getGroupKvEntry({ path: { group_id: props.groupId }, query: { name } }))
    if (gen !== generation) return
    entry.value = e
    resetDrafts(e)
    if (e.type !== 'string') await loadMembers()
  } catch (err) {
    if (gen !== generation) return
    entry.value = null
    error.value = statusOf(err) === 404 ? t('groupKV.entry.gone') : kvFailure(t, err, t('groupKV.entry.loadFailed'))
  } finally {
    if (gen === generation) loading.value = false
  }
}

async function loadMembers() {
  const name = props.name
  if (name === null) return
  const gen = generation
  membersLoading.value = true
  try {
    const r = unwrap(
      await listGroupKvMembers({ path: { group_id: props.groupId }, query: { name, page: membersPage.value, limit: MEMBERS_PAGE } }),
    )
    if (gen !== generation) return
    const last = Math.max(1, Math.ceil(r.total / MEMBERS_PAGE))
    if (!r.items?.length && membersPage.value > last) {
      membersPage.value = last
      await loadMembers()
      return
    }
    members.value = r.items ?? []
    membersTotal.value = r.total
    membersError.value = null
  } catch (err) {
    if (gen === generation) membersError.value = kvFailure(t, err, t('groupKV.entry.loadFailed'))
  } finally {
    if (gen === generation) membersLoading.value = false
  }
}

async function turnMembers(n: number) {
  membersPage.value = n
  await loadMembers()
}

function expiryText(iso: string | null): string {
  return iso === null ? t('groupKV.never') : t('groupKV.entry.expiresAt', { time: relativeTime(iso, locale.value) })
}

function fail(scope: Scope, f: KVEditError) {
  failures.value = { ...failures.value, [scope]: f }
}

function badSeconds(scope: Scope) {
  fail(scope, { summary: null, fields: { expires_in: t('groupKV.form.fieldError.seconds') } })
}

async function send(scope: Scope, body: Omit<GroupKvEditBody, 'name'>): Promise<boolean> {
  const name = entry.value?.name
  if (name === undefined || sending.value !== null) return false
  failures.value = { ...failures.value, [scope]: undefined }
  sending.value = scope
  try {
    const r = unwrap(await editGroupKv({ path: { group_id: props.groupId }, body: { ...body, name } as GroupKvEditBody }))
    message.success(t('groupKV.saved'))
    emit('changed', r.status)
    await load(true)
    return true
  } catch (err) {
    fail(scope, kvEditError(t, err))
    return false
  } finally {
    sending.value = null
  }
}

function saveValue() {
  const body: Omit<GroupKvEditBody, 'name'> = { op: 'set_string', value: valueDraft.value }
  if (expiryMode.value === 'keep') body.keep_expiry = true
  if (expiryMode.value === 'in') {
    const n = secondsOf(valueSeconds.value)
    if (n === null) return badSeconds('value')
    body.expires_in = n
  }
  void send('value', body)
}

async function addMember() {
  if (await send('member', { op: 'add_member', member: memberDraft.value })) memberDraft.value = ''
}

function removeMember(m: GroupKvMember) {
  void send('member', { op: 'remove_member', member: m.member })
}

async function saveField() {
  if (await send('field', { op: 'set_field', field: fieldDraft.value, value: fieldValueDraft.value })) {
    fieldDraft.value = ''
    fieldValueDraft.value = ''
  }
}

function editField(m: GroupKvMember) {
  fieldDraft.value = m.member
  fieldValueDraft.value = m.value ?? ''
}

function removeField(m: GroupKvMember) {
  void send('field', { op: 'remove_field', field: m.member })
}

function setExpiry() {
  const n = secondsOf(expirySeconds.value)
  if (n === null) return badSeconds('expiry')
  void send('expiry', { op: 'set_expiry', expires_in: n })
}

function clearExpiry() {
  void send('expiry', { op: 'clear_expiry' })
}

function errorOf(scope: Scope): string | null {
  const f = failures.value[scope]
  if (!f) return null
  return f.summary ?? f.fields.name ?? null
}

function fieldError(scope: Scope, key: keyof KVEditError['fields']): string | undefined {
  return failures.value[scope]?.fields[key]
}

watch(
  () => props.name,
  () => void load(),
  { immediate: true },
)
</script>

<template>
  <NModal v-model:show="show" :auto-focus="false">
    <div class="kvd" role="dialog" aria-modal="true" aria-labelledby="kvd-title" data-testid="kv-entry">
      <header class="kvd-head">
        <div class="kvd-head-text">
          <p class="kvd-eyebrow">{{ t('groupKV.name') }}</p>
          <h2 id="kvd-title" class="mono" data-testid="kv-entry-name">{{ name }}</h2>
          <p v-if="entry" class="kvd-meta">
            <span class="badge compact">{{ t(`groupKV.types.${entry.type}`) }}</span>
            <span class="mono">{{ t('groupKV.items') }} {{ entry.items }}</span>
            <span class="kvd-sep" aria-hidden="true">·</span>
            <span :title="entry.expires_at ? dateTime(entry.expires_at) : undefined" data-testid="kv-entry-expiry">
              <AppIcon name="clock" :size="12" />{{ expiryText(entry.expires_at) }}
            </span>
          </p>
        </div>
        <button type="button" class="kvd-close" :aria-label="t('groupKV.entry.close')" data-testid="kv-entry-close" @click="show = false">
          <AppIcon name="cross" :size="14" />
        </button>
      </header>

      <div class="kvd-body">
        <div v-if="loading" class="rg-more"><NSpin size="small" />{{ t('common.loading') }}</div>
        <div v-else-if="error" class="rg-notice tone-red" role="alert" data-testid="kv-entry-error">
          <AppIcon name="warn" :size="16" /><span>{{ error }}</span>
          <NButton size="small" @click="load()">{{ t('common.retry') }}</NButton>
        </div>
        <template v-else-if="entry">
          <section v-if="entry.type === 'string'" class="kvd-section">
            <h3 class="kvd-label">{{ t('groupKV.entry.value') }}</h3>
            <template v-if="!manage">
              <pre v-if="entry.value" class="kvd-value mono" data-testid="kv-value">{{ entry.value }}</pre>
              <p v-else class="kvd-value kvd-blank muted" data-testid="kv-value">{{ t('groupKV.entry.emptyValue') }}</p>
            </template>
            <template v-else>
              <div class="rg-field">
                <textarea
                  v-model="valueDraft"
                  class="rg-input"
                  rows="4"
                  spellcheck="false"
                  :aria-label="t('groupKV.entry.value')"
                  :aria-invalid="fieldError('value', 'value') ? 'true' : undefined"
                  data-testid="kv-edit-value"
                />
                <span v-if="fieldError('value', 'value')" class="error" data-testid="kv-edit-value-error">{{ fieldError('value', 'value') }}</span>
              </div>
              <div class="kvd-row">
                <div class="rg-seg" role="group" :aria-label="t('groupKV.form.expiry')">
                  <span>{{ t('groupKV.form.expiry') }}</span>
                  <button
                    v-for="m in EXPIRY_MODES"
                    :key="m"
                    type="button"
                    :aria-pressed="expiryMode === m"
                    :data-testid="`kv-edit-expiry-${m}`"
                    @click="expiryMode = m"
                  >
                    {{ t(`groupKV.form.expiry${m === 'keep' ? 'Keep' : m === 'none' ? 'None' : 'In'}`) }}
                  </button>
                </div>
                <span v-if="expiryMode === 'in'" class="kvd-seconds">
                  <input
                    v-model="valueSeconds"
                    class="rg-input mono"
                    inputmode="numeric"
                    autocomplete="off"
                    :aria-label="t('groupKV.form.seconds')"
                    :aria-invalid="fieldError('value', 'expires_in') ? 'true' : undefined"
                    data-testid="kv-edit-expires"
                    @keydown.enter.prevent="saveValue"
                  />
                  <span class="muted">{{ t('groupKV.form.seconds') }}</span>
                </span>
                <NButton size="small" type="primary" class="kvd-push" :loading="sending === 'value'" :disabled="sending !== null" data-testid="kv-edit-save" @click="saveValue">
                  {{ t('groupKV.form.save') }}
                </NButton>
              </div>
              <span v-if="fieldError('value', 'expires_in')" class="kvd-error" data-testid="kv-edit-expires-error">{{ fieldError('value', 'expires_in') }}</span>
              <div v-if="errorOf('value')" class="rg-notice tone-red" role="alert" data-testid="kv-edit-error">
                <AppIcon name="warn" :size="16" /><span>{{ errorOf('value') }}</span>
              </div>
            </template>
          </section>

          <section v-if="hasMembers" class="kvd-section" data-testid="kv-members">
            <h3 class="kvd-label">{{ t('groupKV.entry.members') }}</h3>
            <div v-if="membersError" class="rg-notice tone-red" role="alert">
              <AppIcon name="warn" :size="16" /><span>{{ membersError }}</span>
              <NButton size="small" @click="loadMembers">{{ t('common.retry') }}</NButton>
            </div>
            <div class="kvd-table">
              <table class="rg-table" :aria-busy="membersLoading">
                <thead>
                  <tr>
                    <th scope="col">{{ isHash ? t('groupKV.entry.field') : t('groupKV.entry.member') }}</th>
                    <th v-if="isHash" scope="col" data-testid="kv-member-value-head">{{ t('groupKV.entry.fieldValue') }}</th>
                    <th v-if="manage" scope="col" class="end"><span class="sr-only">{{ t('groupKV.actions') }}</span></th>
                  </tr>
                </thead>
                <tbody>
                  <tr v-for="(m, i) in members" :key="`${membersPage}-${i}`" data-testid="kv-member">
                    <td class="mono kvd-cell">{{ m.member }}</td>
                    <td v-if="isHash" class="mono kvd-cell" :data-label="t('groupKV.entry.fieldValue')">{{ m.value }}</td>
                    <td v-if="manage" class="end">
                      <span class="rg-actions">
                        <NButton
                          v-if="isHash"
                          size="tiny"
                          class="rg-subtle"
                          :disabled="sending !== null"
                          :aria-label="t('groupKV.form.editField', { field: m.member })"
                          :data-testid="`kv-field-edit-${i}`"
                          @click="editField(m)"
                        >
                          {{ t('groupKV.form.edit') }}
                        </NButton>
                        <NButton
                          size="tiny"
                          class="rg-danger"
                          :disabled="sending !== null"
                          :aria-label="isHash ? t('groupKV.form.removeField', { field: m.member }) : t('groupKV.form.removeMember', { member: m.member })"
                          :data-testid="isHash ? `kv-field-remove-${i}` : `kv-member-remove-${i}`"
                          @click="isHash ? removeField(m) : removeMember(m)"
                        >
                          {{ t('groupKV.form.remove') }}
                        </NButton>
                      </span>
                    </td>
                  </tr>
                  <tr v-if="!membersLoading && members.length === 0" class="placeholder">
                    <td :colspan="1 + (isHash ? 1 : 0) + (manage ? 1 : 0)">{{ t('groupKV.entry.noMembers') }}</td>
                  </tr>
                </tbody>
              </table>
            </div>
            <ListPager :page="membersPage" :total="membersTotal" :page-size="MEMBERS_PAGE" :disabled="membersLoading" @update:page="turnMembers" />

            <template v-if="manage && !isHash">
              <div class="kvd-row">
                <input
                  v-model="memberDraft"
                  class="rg-input mono kvd-grow"
                  autocomplete="off"
                  spellcheck="false"
                  :aria-label="t('groupKV.form.memberPlaceholder')"
                  :placeholder="t('groupKV.form.memberPlaceholder')"
                  :aria-invalid="fieldError('member', 'member') ? 'true' : undefined"
                  data-testid="kv-member-input"
                  @keydown.enter.prevent="addMember"
                />
                <NButton size="small" :loading="sending === 'member'" :disabled="sending !== null" data-testid="kv-member-add" @click="addMember">
                  <AppIcon name="plus" :size="13" />{{ t('groupKV.form.addMember') }}
                </NButton>
              </div>
              <span v-if="fieldError('member', 'member') || errorOf('member')" class="kvd-error" role="alert" data-testid="kv-member-error">
                {{ fieldError('member', 'member') ?? errorOf('member') }}
              </span>
            </template>

            <template v-if="manage && isHash">
              <div class="kvd-row">
                <input
                  v-model="fieldDraft"
                  class="rg-input mono kvd-field-name"
                  autocomplete="off"
                  spellcheck="false"
                  :aria-label="t('groupKV.form.field')"
                  :placeholder="t('groupKV.form.fieldPlaceholder')"
                  :aria-invalid="fieldError('field', 'field') ? 'true' : undefined"
                  data-testid="kv-field-input"
                />
                <input
                  v-model="fieldValueDraft"
                  class="rg-input mono kvd-grow"
                  autocomplete="off"
                  spellcheck="false"
                  :aria-label="t('groupKV.form.fieldValue')"
                  :placeholder="t('groupKV.form.fieldValue')"
                  :aria-invalid="fieldError('field', 'value') ? 'true' : undefined"
                  data-testid="kv-field-value"
                  @keydown.enter.prevent="saveField"
                />
                <NButton size="small" :loading="sending === 'field'" :disabled="sending !== null" data-testid="kv-field-save" @click="saveField">
                  {{ t('groupKV.form.setField') }}
                </NButton>
              </div>
              <span v-if="fieldError('field', 'field')" class="kvd-error" data-testid="kv-field-input-error">{{ fieldError('field', 'field') }}</span>
              <span v-if="fieldError('field', 'value')" class="kvd-error" data-testid="kv-field-value-error">{{ fieldError('field', 'value') }}</span>
              <span v-if="errorOf('field')" class="kvd-error" role="alert" data-testid="kv-field-error">{{ errorOf('field') }}</span>
            </template>
          </section>

          <section v-if="manage" class="kvd-section kvd-expiry">
            <h3 class="kvd-label">{{ t('groupKV.form.expiry') }}</h3>
            <div class="kvd-row">
              <span class="kvd-seconds">
                <input
                  v-model="expirySeconds"
                  class="rg-input mono"
                  inputmode="numeric"
                  autocomplete="off"
                  :aria-label="t('groupKV.form.seconds')"
                  :aria-invalid="fieldError('expiry', 'expires_in') ? 'true' : undefined"
                  data-testid="kv-expiry-input"
                  @keydown.enter.prevent="setExpiry"
                />
                <span class="muted">{{ t('groupKV.form.seconds') }}</span>
              </span>
              <NButton size="small" :loading="sending === 'expiry'" :disabled="sending !== null" data-testid="kv-expiry-set" @click="setExpiry">
                <AppIcon name="clock" :size="13" />{{ t('groupKV.form.setExpiry') }}
              </NButton>
              <NButton
                v-if="entry.expires_at"
                size="small"
                class="rg-subtle"
                :disabled="sending !== null"
                data-testid="kv-expiry-clear"
                @click="clearExpiry"
              >
                {{ t('groupKV.form.clearExpiry') }}
              </NButton>
            </div>
            <span v-if="fieldError('expiry', 'expires_in') || errorOf('expiry')" class="kvd-error" role="alert" data-testid="kv-expiry-error">
              {{ fieldError('expiry', 'expires_in') ?? errorOf('expiry') }}
            </span>
          </section>
        </template>
      </div>

      <footer v-if="manage && entry" class="kvd-foot">
        <NButton size="small" class="rg-danger" data-testid="kv-entry-delete" @click="emit('delete', entry.name)">
          <AppIcon name="trash" :size="13" />{{ t('groupKV.delete') }}
        </NButton>
      </footer>
    </div>
  </NModal>
</template>

<style scoped>
.kvd {
  display: grid;
  grid-template-rows: auto minmax(0, 1fr) auto;
  width: min(640px, calc(100vw - 30px));
  max-height: min(820px, calc(100svh - 40px));
  border: 1px solid var(--edge-strong);
  border-radius: 11px;
  background: var(--surface);
  box-shadow: var(--shadow);
  overflow: hidden;
}
.kvd-head {
  display: flex;
  align-items: flex-start;
  gap: 12px;
  padding: 17px 19px 12px;
  border-bottom: 1px solid var(--edge);
}
.kvd-head-text {
  flex: 1;
  min-width: 0;
}
.kvd-eyebrow {
  margin: 0 0 3px;
  color: var(--muted);
  font-size: 10px;
  font-weight: 600;
  letter-spacing: 0.04em;
}
.kvd-head h2 {
  margin: 0;
  font-size: 16px;
  font-weight: 650;
  overflow-wrap: anywhere;
}
.kvd-meta {
  display: flex;
  flex-wrap: wrap;
  align-items: center;
  gap: 4px 8px;
  margin: 7px 0 0;
  color: var(--soft);
  font-size: 11.5px;
}
.kvd-meta [data-testid='kv-entry-expiry'] {
  display: inline-flex;
  align-items: center;
  gap: 4px;
  color: var(--muted);
}
.kvd-sep {
  color: var(--edge-strong);
}
.kvd-close {
  display: grid;
  flex: none;
  place-items: center;
  width: 30px;
  height: 30px;
  padding: 0;
  border: 0;
  border-radius: 5px;
  background: none;
  color: var(--muted);
  cursor: pointer;
  transition: background-color 0.16s;
}
.kvd-close:hover {
  background: var(--hover);
  color: var(--ink);
}
.kvd-close:focus-visible {
  outline: 2px solid var(--accent);
  outline-offset: 2px;
}
.kvd-body {
  display: grid;
  align-content: start;
  gap: 14px;
  min-height: 0;
  padding: 14px 19px;
  overflow-y: auto;
  overscroll-behavior: contain;
}
.kvd-body > .rg-notice {
  margin: 0;
}
.kvd-section {
  display: grid;
  gap: 7px;
  min-width: 0;
}
.kvd-label {
  margin: 0;
  color: var(--muted);
  font-size: 10px;
  font-weight: 600;
  letter-spacing: 0.04em;
}
.kvd-value {
  margin: 0;
  max-height: 260px;
  padding: 8px 10px;
  overflow: auto;
  border: 1px solid var(--edge);
  border-radius: 5px;
  background: var(--bg);
  color: var(--ink);
  font-size: 12px;
  white-space: pre-wrap;
  overflow-wrap: anywhere;
}
.kvd-blank {
  font-family: inherit;
}
.kvd-table {
  overflow-x: auto;
  border: 1px solid var(--edge);
  border-radius: 6px;
}
.kvd-table .rg-table th,
.kvd-table .rg-table td {
  padding: 6px 12px;
}
.kvd-cell {
  font-size: 12px;
  color: var(--ink);
  overflow-wrap: anywhere;
}
.kvd-section :deep(.rg-pager) {
  border-top: 0;
  padding-inline: 0;
}
.kvd-row {
  display: flex;
  flex-wrap: wrap;
  align-items: center;
  gap: 8px;
}
.kvd-push {
  margin-left: auto;
}
.kvd-grow {
  flex: 1 1 180px;
  min-width: 0;
  width: auto;
}
.kvd-field-name {
  flex: 0 1 160px;
  width: auto;
}
.kvd-seconds {
  display: inline-flex;
  align-items: center;
  gap: 8px;
  font-size: 12px;
}
.kvd-seconds .rg-input {
  width: 110px;
  text-align: right;
}
.kvd-error {
  color: var(--red);
  font-size: 11px;
}
.kvd-expiry {
  padding-top: 12px;
  border-top: 1px solid var(--edge);
}
.kvd-foot {
  display: flex;
  flex-wrap: wrap;
  justify-content: flex-end;
  gap: 6px;
  padding: 12px 19px 15px;
  border-top: 1px solid var(--edge);
}
</style>
