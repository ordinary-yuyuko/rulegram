<script setup lang="ts">
import { computed, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { NButton, useMessage } from 'naive-ui'
import { editGroupKv } from '../../api/gen/sdk.gen'
import type { GroupKvEditBody, GroupKvStatus } from '../../api/gen/types.gen'
import { unwrap } from '../../api/result'
import AppIcon from '../AppIcon.vue'
import DialogShell from '../DialogShell.vue'
import { kvEditError, secondsOf, type KVEditError } from './kvErrors'

type KVType = 'string' | 'set' | 'hash'
const props = defineProps<{ open: boolean; groupId: number }>()

const emit = defineEmits<{ close: []; created: [status: GroupKvStatus] }>()

const TYPES: KVType[] = ['string', 'set', 'hash']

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

const errors = computed(() => failure.value?.fields ?? {})
const canSubmit = computed(() => name.value !== '' && !sending.value)
const dirty = computed(() => [name.value, value.value, member.value, field.value, expires.value].some((v) => v !== ''))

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
    message.success(type.value === 'string' ? t('groupKV.created') : t('groupKV.createdMaybeExisting'))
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
  <DialogShell
    v-model:show="show"
    :title="t('groupKV.form.title')"
    :busy="sending"
    :dirty="dirty"
    testid="kv-new"
  >
    <template #desc>
      {{ t('groupKV.form.desc') }}
    </template>

    <div class="rg-field">
      <span
        id="kvn-type"
        class="label"
      >{{ t('groupKV.form.type') }}</span>
      <div
        class="rg-seg"
        role="group"
        aria-labelledby="kvn-type"
      >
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
        v-model="name"
        data-autofocus
        class="rg-input mono"
        autocomplete="off"
        spellcheck="false"
        :placeholder="t('groupKV.form.namePlaceholder')"
        :aria-invalid="errors.name ? 'true' : undefined"
        data-testid="kv-new-name"
        @keydown.enter.prevent="submit"
      >
      <span
        v-if="errors.name"
        class="error"
        data-testid="kv-new-name-error"
      >{{ errors.name }}</span>
    </label>

    <label
      v-if="type === 'set'"
      class="rg-field"
    >
      <span class="label">{{ t('groupKV.form.member') }}</span>
      <input
        v-model="member"
        class="rg-input mono"
        autocomplete="off"
        spellcheck="false"
        :aria-invalid="errors.member ? 'true' : undefined"
        data-testid="kv-new-member"
        @keydown.enter.prevent="submit"
      >
      <span
        v-if="errors.member"
        class="error"
        data-testid="kv-new-member-error"
      >{{ errors.member }}</span>
    </label>

    <label
      v-if="type === 'hash'"
      class="rg-field"
    >
      <span class="label">{{ t('groupKV.form.field') }}</span>
      <input
        v-model="field"
        class="rg-input mono"
        autocomplete="off"
        spellcheck="false"
        :aria-invalid="errors.field ? 'true' : undefined"
        data-testid="kv-new-field"
        @keydown.enter.prevent="submit"
      >
      <span
        v-if="errors.field"
        class="error"
        data-testid="kv-new-field-error"
      >{{ errors.field }}</span>
    </label>

    <label
      v-if="type !== 'set'"
      class="rg-field"
    >
      <span class="label">{{ type === 'hash' ? t('groupKV.form.fieldValue') : t('groupKV.form.value') }}</span>
      <textarea
        v-model="value"
        class="rg-input"
        rows="3"
        spellcheck="false"
        :aria-invalid="errors.value ? 'true' : undefined"
        data-testid="kv-new-value"
      />
      <span
        v-if="errors.value"
        class="error"
        data-testid="kv-new-value-error"
      >{{ errors.value }}</span>
    </label>

    <label
      v-if="type === 'string'"
      class="rg-field"
    >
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
        >
        <span class="muted">{{ t('groupKV.form.seconds') }}</span>
      </span>
      <span
        v-if="errors.expires_in"
        class="error"
        data-testid="kv-new-expires-error"
      >{{ errors.expires_in }}</span>
      <span
        v-else
        class="hint"
      >{{ t('groupKV.form.expiresHint') }}</span>
    </label>

    <div
      v-if="failure?.summary"
      class="rg-notice tone-red"
      role="alert"
      data-testid="kv-new-error"
    >
      <AppIcon
        name="warn"
        :size="16"
      /><span>{{ failure.summary }}</span>
    </div>

    <template #footer>
      <NButton
        size="small"
        class="rg-subtle"
        :disabled="sending"
        @click="show = false"
      >
        {{ t('common.cancel') }}
      </NButton>
      <NButton
        size="small"
        type="primary"
        :loading="sending"
        :disabled="!canSubmit"
        data-testid="kv-new-submit"
        @click="submit"
      >
        {{ t('groupKV.form.submit') }}
      </NButton>
    </template>
  </DialogShell>
</template>

<style scoped>
.rg-notice {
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
</style>
