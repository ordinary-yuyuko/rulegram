<script setup lang="ts">
import { computed, nextTick, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { NButton, NModal, useMessage } from 'naive-ui'
import { editGroupKv } from '../../api/gen/sdk.gen'
import type { GroupKvEditBody, GroupKvStatus } from '../../api/gen/types.gen'
import { unwrap } from '../../api/result'
import AppIcon from '../AppIcon.vue'
import { kvEditError, secondsOf, type KVEditError } from './kvErrors'

type KVType = 'string' | 'set' | 'hash'
const TYPES: KVType[] = ['string', 'set', 'hash']

const props = defineProps<{ open: boolean; groupId: number }>()
const emit = defineEmits<{ close: []; created: [status: GroupKvStatus] }>()
const { t } = useI18n()
const message = useMessage()

const show = computed({
  get: () => props.open,
  set: (v) => {
    if (!v) emit('close')
  },
})

const type = ref<KVType>('string')
const name = ref('')
const value = ref('')
const member = ref('')
const field = ref('')
const expires = ref('')
const sending = ref(false)
const failure = ref<KVEditError | null>(null)
const nameInput = ref<HTMLInputElement | null>(null)

const errors = computed(() => failure.value?.fields ?? {})
const canSubmit = computed(() => name.value !== '' && !sending.value)

watch(
  () => props.open,
  (on) => {
    if (!on) return
    type.value = 'string'
    name.value = ''
    value.value = ''
    member.value = ''
    field.value = ''
    expires.value = ''
    failure.value = null
    void nextTick(() => nameInput.value?.focus())
  },
  { immediate: true },
)

function body(): GroupKvEditBody | null {
  switch (type.value) {
    case 'string': {
      const b: GroupKvEditBody = { op: 'set_string', name: name.value, value: value.value, if_absent: true }
      if (expires.value.trim() !== '') {
        const n = secondsOf(expires.value)
        if (n === null) {
          failure.value = { summary: null, fields: { expires_in: t('groupKV.form.fieldError.seconds') } }
          return null
        }
        b.expires_in = n
      }
      return b
    }
    case 'set':
      return { op: 'add_member', name: name.value, member: member.value }
    case 'hash':
      return { op: 'set_field', name: name.value, field: field.value, value: value.value }
  }
}

async function submit() {
  if (!canSubmit.value) return
  failure.value = null
  const b = body()
  if (!b) return
  sending.value = true
  try {
    const r = unwrap(await editGroupKv({ path: { group_id: props.groupId }, body: b }))
    message.success(t('groupKV.created'))
    emit('created', r.status)
    emit('close')
  } catch (err) {
    failure.value = kvEditError(t, err)
  } finally {
    sending.value = false
  }
}

function pick(next: KVType) {
  type.value = next
  failure.value = null
}
</script>

<template>
  <NModal v-model:show="show" :auto-focus="false">
    <div class="kvn" role="dialog" aria-modal="true" aria-labelledby="kvn-title" data-testid="kv-new">
      <header class="kvn-head">
        <div class="kvn-head-text">
          <h2 id="kvn-title">{{ t('groupKV.form.title') }}</h2>
          <p class="kvn-desc">{{ t('groupKV.form.desc') }}</p>
        </div>
        <button type="button" class="kvn-close" :aria-label="t('common.cancel')" @click="show = false">
          <AppIcon name="cross" :size="14" />
        </button>
      </header>

      <div class="kvn-body">
        <div class="rg-field">
          <span id="kvn-type" class="label">{{ t('groupKV.form.type') }}</span>
          <div class="rg-seg" role="group" aria-labelledby="kvn-type">
            <button
              v-for="k in TYPES"
              :key="k"
              type="button"
              :aria-pressed="type === k"
              :data-testid="`kv-new-type-${k}`"
              @click="pick(k)"
            >
              {{ t(`groupKV.types.${k}`) }}
            </button>
          </div>
        </div>

        <label class="rg-field">
          <span class="label">{{ t('groupKV.form.name') }}</span>
          <input
            ref="nameInput"
            v-model="name"
            class="rg-input mono"
            autocomplete="off"
            spellcheck="false"
            :placeholder="t('groupKV.form.namePlaceholder')"
            :aria-invalid="errors.name ? 'true' : undefined"
            data-testid="kv-new-name"
            @keydown.enter.prevent="submit"
          />
          <span v-if="errors.name" class="error" data-testid="kv-new-name-error">{{ errors.name }}</span>
        </label>

        <label v-if="type === 'set'" class="rg-field">
          <span class="label">{{ t('groupKV.form.member') }}</span>
          <input
            v-model="member"
            class="rg-input mono"
            autocomplete="off"
            spellcheck="false"
            :aria-invalid="errors.member ? 'true' : undefined"
            data-testid="kv-new-member"
            @keydown.enter.prevent="submit"
          />
          <span v-if="errors.member" class="error" data-testid="kv-new-member-error">{{ errors.member }}</span>
        </label>

        <label v-if="type === 'hash'" class="rg-field">
          <span class="label">{{ t('groupKV.form.field') }}</span>
          <input
            v-model="field"
            class="rg-input mono"
            autocomplete="off"
            spellcheck="false"
            :aria-invalid="errors.field ? 'true' : undefined"
            data-testid="kv-new-field"
            @keydown.enter.prevent="submit"
          />
          <span v-if="errors.field" class="error" data-testid="kv-new-field-error">{{ errors.field }}</span>
        </label>

        <label v-if="type !== 'set'" class="rg-field">
          <span class="label">{{ type === 'hash' ? t('groupKV.form.fieldValue') : t('groupKV.form.value') }}</span>
          <textarea
            v-model="value"
            class="rg-input"
            rows="3"
            spellcheck="false"
            :aria-invalid="errors.value ? 'true' : undefined"
            data-testid="kv-new-value"
          />
          <span v-if="errors.value" class="error" data-testid="kv-new-value-error">{{ errors.value }}</span>
        </label>

        <label v-if="type === 'string'" class="rg-field">
          <span class="label">{{ t('groupKV.form.expires') }}</span>
          <span class="kvn-seconds">
            <input
              v-model="expires"
              class="rg-input mono"
              inputmode="numeric"
              autocomplete="off"
              :aria-invalid="errors.expires_in ? 'true' : undefined"
              data-testid="kv-new-expires"
              @keydown.enter.prevent="submit"
            />
            <span class="muted">{{ t('groupKV.form.seconds') }}</span>
          </span>
          <span v-if="errors.expires_in" class="error" data-testid="kv-new-expires-error">{{ errors.expires_in }}</span>
          <span v-else class="hint">{{ t('groupKV.form.expiresHint') }}</span>
        </label>

        <div v-if="failure?.summary" class="rg-notice tone-red" role="alert" data-testid="kv-new-error">
          <AppIcon name="warn" :size="16" /><span>{{ failure.summary }}</span>
        </div>
      </div>

      <footer class="kvn-foot">
        <NButton size="small" class="rg-subtle" @click="show = false">{{ t('common.cancel') }}</NButton>
        <NButton size="small" type="primary" :loading="sending" :disabled="!canSubmit" data-testid="kv-new-submit" @click="submit">
          {{ t('groupKV.form.submit') }}
        </NButton>
      </footer>
    </div>
  </NModal>
</template>

<style scoped>
.kvn {
  display: grid;
  grid-template-rows: auto minmax(0, 1fr) auto;
  width: min(480px, calc(100vw - 30px));
  max-height: min(820px, calc(100svh - 40px));
  border: 1px solid var(--edge-strong);
  border-radius: 11px;
  background: var(--surface);
  box-shadow: var(--shadow);
  overflow: hidden;
}
.kvn-head {
  display: flex;
  align-items: flex-start;
  gap: 12px;
  padding: 17px 19px 0;
}
.kvn-head-text {
  flex: 1;
  min-width: 0;
}
.kvn-head h2 {
  margin: 0;
  font-size: 18px;
}
.kvn-desc {
  margin: 3px 0 0;
  color: var(--soft);
  font-size: 12px;
}
.kvn-close {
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
.kvn-close:hover {
  background: var(--hover);
  color: var(--ink);
}
.kvn-close:focus-visible {
  outline: 2px solid var(--accent);
  outline-offset: 2px;
}
.kvn-body {
  display: grid;
  align-content: start;
  gap: 12px;
  min-height: 0;
  padding: 14px 19px;
  overflow-y: auto;
  overscroll-behavior: contain;
}
.kvn-body > .rg-notice {
  margin: 0;
}
.kvn-seconds {
  display: flex;
  align-items: center;
  gap: 8px;
  font-size: 12px;
}
.kvn-seconds .rg-input {
  width: 120px;
  text-align: right;
}
.kvn-foot {
  display: flex;
  justify-content: flex-end;
  gap: 6px;
  padding: 12px 19px 15px;
  border-top: 1px solid var(--edge);
}
</style>
