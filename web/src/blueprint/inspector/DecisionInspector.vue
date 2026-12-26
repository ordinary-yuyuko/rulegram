<script setup lang="ts">
import { computed, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { NButton } from 'naive-ui'
import type { BlueprintOptions } from '../../api/gen/types.gen'
import AppIcon from '../../components/AppIcon.vue'
import { PROTOCOLS, protocolKey, type Protocol } from '../../llmUpstreams'
import { newQuestion, type DecisionConfig, type EventKind, type Question, type QuestionOption } from '../config'
import { fieldIssues, issuesUnder, type Issue } from '../issues'
import { useIssueText } from '../text'
import FieldIssues from './FieldIssues.vue'
import { useReveal } from '../context'

const props = defineProps<{
  config: DecisionConfig
  options: BlueprintOptions
  event: EventKind
  issues?: Issue[]
  warnings?: Issue[]
  readonly?: boolean
  importing?: boolean
}>()
const emit = defineEmits<{ update: [config: DecisionConfig] }>()
const i18n = useI18n()
const { t } = i18n
const te = (key: string) => i18n.te(key)
const text = useIssueText()

const platform = computed(() => props.options.llm_upstreams.platform ?? [])
const own = computed(() => props.options.llm_upstreams.group ?? [])
const limits = computed(() => props.options.limits)
const lockedProtocol = computed(() => {
  const p = props.importing ? props.config.protocol : undefined
  return typeof p === 'string' && p !== '' ? p : null
})
const platformChoices = computed(() => (lockedProtocol.value ? platform.value.filter((p) => p.protocol === lockedProtocol.value) : platform.value))
const ownChoices = computed(() => (lockedProtocol.value ? own.value.filter((g) => g.protocol === lockedProtocol.value) : own.value))
const lockedName = computed(() => {
  const p = lockedProtocol.value
  if (!p) return ''
  return (PROTOCOLS as string[]).includes(p) ? t(`protocols.${protocolKey(p as Protocol)}`) : p
})
const upstreamValue = computed(() => {
  const u = props.config.llm_upstream
  return u?.kind && u.id !== undefined ? `${u.kind}:${u.id}` : ''
})
const selectedPlatform = computed(() =>
  props.config.llm_upstream?.kind === 'platform' ? platform.value.find((p) => p.id === props.config.llm_upstream?.id) : undefined,
)
const selectedUpstream = computed(() =>
  props.config.llm_upstream?.kind === 'group' ? own.value.find((g) => g.id === props.config.llm_upstream?.id) : selectedPlatform.value,
)
const available = computed(() => props.options.events?.find((e) => e.event === props.event)?.blocks ?? [])
const blocks = computed(() => props.config.blocks ?? [])
const stray = computed(() => blocks.value.filter((b) => !available.value.includes(b)))
const questions = computed(() => props.config.questions ?? [])
const imagesNotAllowed = computed(() => fieldIssues(props.warnings, 'config/llm_upstream').some((w) => w.code === 'images_not_allowed'))
const blockIssues = computed(() => issuesUnder(props.issues, 'config/blocks').map((i) => i.code))

const at = (path: string) => fieldIssues(props.issues, `config/${path}`)
const invalid = (path: string) => at(path).length > 0
const optionIssues = (i: number) => at(`questions/${i}/options`).map((c) => (c.code === 'out_of_range' || c.code === 'required' ? 'options_range' : c.code))
const optionsRangeText = computed(() => t('blueprintEditor.decision.optionsRange', { max: limits.value.options }))
const MIN_OPTIONS = 2

// 切换题型时另一种题型填过的内容先留在这里，切回来还能找回；保存的图里只带当前题型用得上的字段
const stash = ref<{ yes?: string; no?: string; options?: QuestionOption[] }[]>([])

function edit(fn: (c: DecisionConfig) => void) {
  const c = JSON.parse(JSON.stringify(props.config)) as DecisionConfig
  fn(c)
  emit('update', c)
}

function setUpstream(value: string) {
  edit((c) => {
    if (!value) {
      delete c.llm_upstream
      delete c.model
      return
    }
    const [kind, id] = value.split(':')
    c.llm_upstream = { kind: kind as 'platform' | 'group', id: Number(id) }
    if (kind === 'platform') {
      const presets = platform.value.find((p) => p.id === Number(id))?.presets ?? []
      c.model = presets.length === 1 ? { preset_id: presets[0].id } : {}
    } else {
      c.model = { model_id: c.model?.model_id ?? '', extra_params: c.model?.extra_params ?? '' }
    }
  })
}

function setPreset(value: string) {
  edit((c) => (c.model = value ? { preset_id: Number(value) } : {}))
}

function setModelField(key: 'model_id' | 'extra_params', value: string) {
  edit((c) => (c.model = { model_id: c.model?.model_id ?? '', extra_params: c.model?.extra_params ?? '', [key]: value }))
}

function toggleBlock(block: string, on: boolean) {
  edit((c) => {
    const set = new Set(c.blocks ?? [])
    if (on) set.add(block)
    else set.delete(block)
    const known = available.value.filter((b) => set.has(b))
    c.blocks = [...known, ...[...set].filter((b) => !available.value.includes(b))]
  })
}

function editQuestion(i: number, fn: (q: Question) => void) {
  edit((c) => {
    const q = c.questions?.[i]
    if (q) fn(q)
  })
}

function freshOptions(): QuestionOption[] {
  return [
    { name: 'o1', description: '' },
    { name: 'o2', description: '' },
  ]
}

function setType(i: number, type: 'yes_no' | 'choice') {
  const kept = { ...(stash.value[i] ?? {}) }
  editQuestion(i, (q) => {
    if (q.type === type) return
    q.type = type
    if (type === 'choice') {
      kept.yes = q.yes
      kept.no = q.no
      delete q.yes
      delete q.no
      q.options = kept.options?.length ? kept.options : freshOptions()
    } else {
      kept.options = q.options?.length ? q.options : undefined
      q.options = []
      if (kept.yes) q.yes = kept.yes
      if (kept.no) q.no = kept.no
    }
  })
  stash.value[i] = kept
}

function setCriterion(i: number, key: 'yes' | 'no', value: string) {
  editQuestion(i, (q) => {
    if (value) q[key] = value
    else if (key === 'yes') delete q.yes
    else delete q.no
  })
}

function clearCriteria(i: number) {
  editQuestion(i, (q) => {
    delete q.yes
    delete q.no
  })
}

function addQuestion() {
  edit((c) => (c.questions = [...(c.questions ?? []), newQuestion((c.questions ?? []).map((q) => q.name ?? ''))]))
}

const collapsed = ref<boolean[]>([])
const reveal = useReveal()
watch(
  () => reveal?.value,
  (r) => {
    const m = r?.path.match(/^config\/questions\/(\d+)(\/|$)/)
    if (m) collapsed.value[Number(m[1])] = false
  },
  { immediate: true },
)

function toggleQuestion(i: number) {
  collapsed.value[i] = !collapsed.value[i]
}

 
const questionTitle = (q: Question, i: number) => q.instructions?.trim() || t('blueprintEditor.decision.question', { n: i + 1 })
const questionHasIssues = (i: number) => issuesUnder(props.issues, `config/questions/${i}`).length > 0

function removeQuestion(i: number) {
  stash.value.splice(i, 1)
  collapsed.value.splice(i, 1)
  edit((c) => c.questions?.splice(i, 1))
}

function addOption(i: number) {
  editQuestion(i, (q) => {
    const names = (q.options ?? []).map((o) => o.name)
    let n = names.length + 1
    while (names.includes(`o${n}`)) n++
    q.options = [...(q.options ?? []), { name: `o${n}`, description: '' }]
  })
}

function removeOption(i: number, j: number) {
  editQuestion(i, (q) => q.options?.splice(j, 1))
}

const reasonText = (reason: string | null) => (reason ? text.warning(reason) : '')
</script>

<template>
  <div class="bp-fields">
    <label class="rg-field">
      <span class="label">{{ t('blueprintEditor.decision.llmUpstream') }}</span>
      <select
        class="rg-input"
        :value="upstreamValue"
        :disabled="readonly"
        :aria-invalid="invalid('llm_upstream') || invalid('llm_upstream/id') || invalid('llm_upstream/kind')"
        data-testid="decision-upstream"
        @change="setUpstream(($event.target as HTMLSelectElement).value)"
      >
        <option value="">{{ t('blueprintEditor.decision.choose') }}</option>
        <optgroup
          v-if="platformChoices.length"
          :label="t('blueprintEditor.decision.platform')"
        >
          <option
            v-for="p in platformChoices"
            :key="`p${p.id}`"
            :value="`platform:${p.id}`"
          >
            {{ p.name }}{{ p.usable ? '' : ` (${t('blueprintEditor.decision.unusable')})` }}
          </option>
        </optgroup>
        <optgroup
          v-if="ownChoices.length"
          :label="t('blueprintEditor.decision.group')"
        >
          <option
            v-for="g in ownChoices"
            :key="`g${g.id}`"
            :value="`group:${g.id}`"
          >
            BYOK · {{ g.name }}{{ g.usable ? '' : ` (${t('blueprintEditor.decision.unusable')})` }}
          </option>
        </optgroup>
      </select>
      <span
        v-if="imagesNotAllowed"
        class="rg-fieldset-warn"
        role="status"
        data-testid="decision-images-not-allowed"
      >
        <AppIcon
          name="warn"
          :size="12"
        />{{ t('blueprintEditor.decision.imagesNotAllowed') }}
      </span>
      <span
        v-if="lockedProtocol"
        class="bp-protocol-lock"
        :class="{ none: !platformChoices.length && !ownChoices.length }"
        role="note"
        data-testid="decision-protocol-lock"
      >
        <AppIcon
          name="lock"
          :size="12"
        />{{
          platformChoices.length || ownChoices.length ? t('blueprintImport.protocolLock', { protocol: lockedName }) : t('blueprintImport.protocolNone', { protocol: lockedName })
        }}
      </span>
      <span
        v-else-if="!platform.length && !own.length"
        class="hint"
      >{{ t('blueprintEditor.decision.noUpstreams') }}</span>
      <span
        v-else-if="selectedUpstream && !selectedUpstream.usable"
        class="hint warn"
        data-testid="decision-upstream-reason"
      >
        {{ reasonText(selectedUpstream.reason) }}
      </span>
      <FieldIssues :codes="[...at('llm_upstream'), ...at('llm_upstream/id'), ...at('llm_upstream/kind')]" />
    </label>

    <label
      v-if="config.llm_upstream?.kind === 'platform'"
      class="rg-field"
    >
      <span class="label">{{ t('blueprintEditor.decision.preset') }}</span>
      <select
        class="rg-input"
        :value="config.model?.preset_id ?? ''"
        :disabled="readonly"
        :aria-invalid="invalid('model') || invalid('model/preset_id')"
        data-testid="decision-preset"
        @change="setPreset(($event.target as HTMLSelectElement).value)"
      >
        <option value="">{{ t('blueprintEditor.decision.choosePreset') }}</option>
        <option
          v-for="m in selectedPlatform?.presets ?? []"
          :key="m.id"
          :value="m.id"
        >{{ m.display_name }}</option>
      </select>
      <FieldIssues :codes="[...at('model'), ...at('model/preset_id')]" />
    </label>

    <template v-else-if="config.llm_upstream?.kind === 'group'">
      <label class="rg-field">
        <span class="label">{{ t('blueprintEditor.decision.modelId') }}</span>
        <input
          class="rg-input mono"
          :value="config.model?.model_id ?? ''"
          :disabled="readonly"
          :aria-invalid="invalid('model') || invalid('model/model_id')"
          data-testid="decision-model-id"
          @input="setModelField('model_id', ($event.target as HTMLInputElement).value)"
        >
        <FieldIssues :codes="[...at('model'), ...at('model/model_id')]" />
      </label>
      <label class="rg-field">
        <span class="label">{{ t('blueprintEditor.decision.extraParams') }}</span>
        <textarea
          class="rg-input bp-short"
          :value="config.model?.extra_params ?? ''"
          :disabled="readonly"
          spellcheck="false"
          :aria-invalid="invalid('model/extra_params')"
          @input="setModelField('extra_params', ($event.target as HTMLTextAreaElement).value)"
        />
        <span class="hint">{{ t('blueprintEditor.decision.extraParamsHint') }}</span>
        <FieldIssues :codes="at('model/extra_params')" />
      </label>
    </template>

    <fieldset class="bp-group">
      <legend class="label">
        {{ t('blueprintEditor.decision.blocks') }}
      </legend>
      <label
        v-for="b in available"
        :key="b"
        class="bp-check"
      >
        <input
          type="checkbox"
          class="rg-check"
          :checked="blocks.includes(b)"
          :disabled="readonly"
          :data-testid="`decision-block-${b}`"
          @change="toggleBlock(b, ($event.target as HTMLInputElement).checked)"
        >
        <span>{{ t(`blueprintTerms.block.${b}`) }}</span>
        <code class="bp-code">{{ b }}</code>
      </label>
      <label
        v-for="b in stray"
        :key="b"
        class="bp-check stray"
        :data-testid="`decision-stray-${b}`"
      >
        <input
          type="checkbox"
          class="rg-check"
          checked
          :disabled="readonly"
          :data-testid="`decision-block-${b}`"
          @change="toggleBlock(b, ($event.target as HTMLInputElement).checked)"
        >
        <span>{{ te(`blueprintTerms.block.${b}`) ? t(`blueprintTerms.block.${b}`) : b }}</span>
        <code class="bp-code">{{ b }}</code>
        <span class="hint tone-warning">{{ t('blueprintEditor.decision.strayBlock', { event: t(`blueprintTerms.event.${event}`) }) }}</span>
      </label>
      <FieldIssues :codes="blockIssues" />
    </fieldset>

    <div class="bp-group">
      <div class="bp-group-head">
        <span class="label">{{ t('blueprintEditor.decision.questions') }}</span>
        <span
          class="muted mono bp-count"
          :class="{ full: questions.length >= limits.questions }"
        >{{ questions.length }} / {{ limits.questions }}</span>
      </div>
      <FieldIssues :codes="at('questions')" />
      <fieldset
        v-for="(q, i) in questions"
        :key="i"
        class="bp-question"
        :data-testid="`question-${i}`"
      >
        <legend class="bp-question-head">
          <button
            type="button"
            class="bp-question-toggle"
            :class="{ open: !collapsed[i] }"
            :aria-expanded="!collapsed[i]"
            :title="questionTitle(q, i)"
            :data-testid="`question-${i}-toggle`"
            @click="toggleQuestion(i)"
          >
            <AppIcon
              name="chevron"
              :size="12"
              class="bp-question-chevron"
            />
            <span
              class="bp-question-title"
              :data-testid="`question-${i}-title`"
            >{{ questionTitle(q, i) }}</span>
            <AppIcon
              v-if="collapsed[i] && questionHasIssues(i)"
              name="warn"
              :size="12"
              class="bp-question-flag"
              :data-testid="`question-${i}-flag`"
            />
          </button>
          <button
            v-if="!readonly"
            type="button"
            class="bp-icon-button"
            :aria-label="t('blueprintEditor.decision.removeQuestion', { n: i + 1 })"
            :title="t('blueprintEditor.decision.removeQuestion', { n: i + 1 })"
            @click="removeQuestion(i)"
          >
            <AppIcon
              name="trash"
              :size="13"
            />
          </button>
        </legend>
        <template v-if="!collapsed[i]">
          <label class="rg-field">
            <span class="label">{{ t('blueprintEditor.decision.questionId') }}</span>
            <input
              class="rg-input mono"
              :value="q.name ?? ''"
              :maxlength="limits.name"
              :disabled="readonly"
              placeholder="money"
              spellcheck="false"
              autocomplete="off"
              :aria-invalid="invalid(`questions/${i}/name`)"
              :data-testid="`question-${i}-name`"
              @input="editQuestion(i, (x) => (x.name = ($event.target as HTMLInputElement).value))"
            >
            <span class="hint">{{ t('blueprintEditor.decision.questionIdHint') }}</span>
            <FieldIssues :codes="at(`questions/${i}/name`)" />
          </label>
          <label class="rg-field">
            <span class="label">{{ t('blueprintEditor.decision.content') }}</span>
            <textarea
              class="rg-input bp-prose bp-ask"
              :value="q.instructions ?? ''"
              :maxlength="limits.instructions"
              :disabled="readonly"
              :placeholder="t('blueprintEditor.decision.contentPlaceholder')"
              :aria-invalid="invalid(`questions/${i}/instructions`)"
              :data-testid="`question-${i}-instructions`"
              @input="editQuestion(i, (x) => (x.instructions = ($event.target as HTMLTextAreaElement).value))"
            />
            <span class="hint">{{ t('blueprintEditor.decision.contentHint') }}</span>
            <FieldIssues :codes="at(`questions/${i}/instructions`)" />
          </label>
          <label class="rg-field">
            <span class="label">{{ t('blueprintEditor.decision.type') }}</span>
            <select
              class="rg-input"
              :value="q.type ?? 'yes_no'"
              :disabled="readonly"
              :data-testid="`question-${i}-type`"
              @change="setType(i, ($event.target as HTMLSelectElement).value as 'yes_no' | 'choice')"
            >
              <option value="yes_no">{{ t('blueprintEditor.questionType.yes_no') }}</option>
              <option value="choice">{{ t('blueprintEditor.questionType.choice') }}</option>
            </select>
            <FieldIssues :codes="at(`questions/${i}/type`)" />
          </label>
  
          <div
            v-if="q.type === 'choice'"
            class="bp-options"
            :data-testid="`question-${i}-options`"
          >
            <div class="bp-group-head">
              <span class="label">{{ t('blueprintEditor.decision.options') }}</span>
              <span
                class="muted mono bp-count"
                :class="{ full: (q.options?.length ?? 0) >= limits.options }"
              >{{ q.options?.length ?? 0 }} / {{ limits.options }}</span>
            </div>
            <span class="hint">{{ t('blueprintEditor.decision.optionsHint') }}</span>
            <p
              v-if="optionIssues(i).length"
              class="error"
              role="alert"
              :data-testid="`question-${i}-options-error`"
            >
              {{ optionIssues(i).map((c) => (c === 'options_range' ? optionsRangeText : text.error(c))).join(' · ') }}
            </p>
            <div
              v-if="q.yes || q.no"
              class="rg-fieldset-warn bp-stray-criteria"
              role="alert"
              :data-testid="`question-${i}-stray-criteria`"
            >
              <span>{{ t('blueprintEditor.decision.criteriaOnChoice') }}</span>
              <NButton
                v-if="!readonly"
                size="tiny"
                class="rg-subtle"
                @click="clearCriteria(i)"
              >
                {{ t('blueprintEditor.decision.clearCriteria') }}
              </NButton>
            </div>
            <div
              v-for="(o, j) in q.options ?? []"
              :key="j"
              class="bp-option"
              :data-testid="`question-${i}-option-${j}`"
            >
              <span class="bp-option-n">{{ t('blueprintEditor.decision.option', { n: j + 1 }) }}</span>
              <button
                v-if="!readonly"
                type="button"
                class="bp-icon-button"
                :disabled="(q.options?.length ?? 0) <= MIN_OPTIONS"
                :aria-label="t('blueprintEditor.decision.removeOption', { n: j + 1 })"
                :title="(q.options?.length ?? 0) <= MIN_OPTIONS ? t('blueprintEditor.decision.keepTwo') : t('blueprintEditor.decision.removeOption', { n: j + 1 })"
                :data-testid="`question-${i}-option-${j}-remove`"
                @click="removeOption(i, j)"
              >
                <AppIcon
                  name="cross"
                  :size="12"
                />
              </button>
              <label class="rg-field">
                <span class="label">{{ t('blueprintEditor.decision.optionName') }}</span>
                <input
                  class="rg-input mono"
                  :value="o.name ?? ''"
                  :maxlength="limits.name"
                  :disabled="readonly"
                  spellcheck="false"
                  autocomplete="off"
                  :aria-invalid="invalid(`questions/${i}/options/${j}/name`)"
                  :data-testid="`question-${i}-option-${j}-name`"
                  @input="editQuestion(i, (x) => (x.options![j].name = ($event.target as HTMLInputElement).value))"
                >
                <FieldIssues :codes="at(`questions/${i}/options/${j}/name`)" />
              </label>
              <label class="rg-field">
                <span class="label">{{ t('blueprintEditor.decision.optionDescription') }}</span>
                <textarea
                  class="rg-input bp-short"
                  :value="o.description ?? ''"
                  :maxlength="limits.instructions"
                  :disabled="readonly"
                  :aria-invalid="invalid(`questions/${i}/options/${j}/description`)"
                  :data-testid="`question-${i}-option-${j}-description`"
                  @input="editQuestion(i, (x) => (x.options![j].description = ($event.target as HTMLTextAreaElement).value))"
                />
                <FieldIssues :codes="at(`questions/${i}/options/${j}/description`)" />
              </label>
            </div>
            <NButton
              v-if="!readonly && (q.options?.length ?? 0) < limits.options"
              size="tiny"
              class="rg-subtle"
              :data-testid="`question-${i}-add-option`"
              @click="addOption(i)"
            >
              <AppIcon
                name="plus"
                :size="12"
              />{{ t('blueprintEditor.decision.addOption') }}
            </NButton>
          </div>
  
          <div
            v-else
            class="bp-criteria"
            :data-testid="`question-${i}-criteria`"
          >
            <label
              v-for="k in (['yes', 'no'] as const)"
              :key="k"
              class="rg-field"
            >
              <span class="label">{{ t(`blueprintEditor.decision.${k}`) }}</span>
              <textarea
                class="rg-input bp-short"
                :value="q[k] ?? ''"
                :maxlength="limits.instructions"
                :disabled="readonly"
                :placeholder="t(`blueprintEditor.decision.${k}Placeholder`)"
                :aria-invalid="invalid(`questions/${i}/${k}`)"
                :data-testid="`question-${i}-${k}`"
                @input="setCriterion(i, k, ($event.target as HTMLTextAreaElement).value)"
              />
              <FieldIssues :codes="at(`questions/${i}/${k}`)" />
            </label>
            <span class="hint">{{ t('blueprintEditor.decision.criteriaHint') }}</span>
          </div>
        </template>
      </fieldset>
      <NButton
        v-if="!readonly && questions.length < limits.questions"
        size="small"
        class="rg-subtle bp-add"
        data-testid="add-question"
        @click="addQuestion"
      >
        <AppIcon
          name="plus"
          :size="13"
        />{{ t('blueprintEditor.decision.addQuestion') }}
      </NButton>
    </div>
  </div>
</template>

<style scoped>
.bp-protocol-lock {
  display: flex;
  align-items: flex-start;
  gap: 6px;
  margin: 0;
  padding: 5px 8px;
  border: 1px solid color-mix(in srgb, var(--accent) 28%, var(--edge));
  border-left-width: 3px;
  border-radius: 5px;
  background: color-mix(in srgb, var(--accent) 8%, var(--surface));
  color: var(--soft);
  font-size: 11.5px;
  line-height: 1.4;
}
.bp-protocol-lock .icon {
  flex: none;
  margin-top: 2px;
  color: var(--accent);
}
.bp-protocol-lock.none {
  border-color: color-mix(in srgb, var(--warning) 30%, var(--edge));
  background: color-mix(in srgb, var(--warning) 10%, var(--surface));
  color: var(--warning);
}
.bp-protocol-lock.none .icon {
  color: var(--warning);
}
</style>
