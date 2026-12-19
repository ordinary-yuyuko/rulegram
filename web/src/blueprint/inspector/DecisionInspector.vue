<script setup lang="ts">
import { computed } from 'vue'
import { useI18n } from 'vue-i18n'
import { NButton } from 'naive-ui'
import type { BlueprintOptions } from '../../api/gen/types.gen'
import AppIcon from '../../components/AppIcon.vue'
import { newQuestion, type DecisionConfig, type EventKind, type Question } from '../config'
import { fieldIssues, issuesUnder, type Issue } from '../issues'
import { useIssueText } from '../text'
import FieldIssues from './FieldIssues.vue'

const props = defineProps<{
  config: DecisionConfig
  options: BlueprintOptions
  event: EventKind
  issues?: Issue[]
  readonly?: boolean
}>()
const emit = defineEmits<{ update: [config: DecisionConfig] }>()
const { t, te } = useI18n()
const text = useIssueText()

const platform = computed(() => props.options.llm_upstreams.platform ?? [])
const own = computed(() => props.options.llm_upstreams.group ?? [])
const limits = computed(() => props.options.limits)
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
const blockIssues = computed(() => issuesUnder(props.issues, 'config/blocks').map((i) => i.code))

const at = (path: string) => fieldIssues(props.issues, `config/${path}`)
const invalid = (path: string) => at(path).length > 0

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

function setType(i: number, type: 'yes_no' | 'choice') {
  editQuestion(i, (q) => {
    q.type = type
    q.options = type === 'choice' ? (q.options?.length ? q.options : [{ name: 'o1', description: '' }]) : []
  })
}

function addQuestion() {
  edit((c) => (c.questions = [...(c.questions ?? []), newQuestion((c.questions ?? []).map((q) => q.name ?? ''))]))
}

function removeQuestion(i: number) {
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
        <optgroup v-if="platform.length" :label="t('blueprintEditor.decision.platform')">
          <option v-for="p in platform" :key="`p${p.id}`" :value="`platform:${p.id}`">
            {{ p.name }}{{ p.usable ? '' : ` (${t('blueprintEditor.decision.unusable')})` }}
          </option>
        </optgroup>
        <optgroup v-if="own.length" :label="t('blueprintEditor.decision.group')">
          <option v-for="g in own" :key="`g${g.id}`" :value="`group:${g.id}`">
            BYOK · {{ g.name }}{{ g.usable ? '' : ` (${t('blueprintEditor.decision.unusable')})` }}
          </option>
        </optgroup>
      </select>
      <span v-if="!platform.length && !own.length" class="hint">{{ t('blueprintEditor.decision.noUpstreams') }}</span>
      <span v-else-if="selectedUpstream && !selectedUpstream.usable" class="hint warn" data-testid="decision-upstream-reason">
        {{ reasonText(selectedUpstream.reason) }}
      </span>
      <FieldIssues :codes="[...at('llm_upstream'), ...at('llm_upstream/id'), ...at('llm_upstream/kind')]" />
    </label>

    <label v-if="config.llm_upstream?.kind === 'platform'" class="rg-field">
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
        <option v-for="m in selectedPlatform?.presets ?? []" :key="m.id" :value="m.id">{{ m.display_name }}</option>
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
        />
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
      <legend class="label">{{ t('blueprintEditor.decision.blocks') }}</legend>
      <label v-for="b in available" :key="b" class="bp-check">
        <input
          type="checkbox"
          :checked="blocks.includes(b)"
          :disabled="readonly"
          :data-testid="`decision-block-${b}`"
          @change="toggleBlock(b, ($event.target as HTMLInputElement).checked)"
        />
        <span>{{ t(`blueprintTerms.block.${b}`) }}</span>
        <code class="bp-code">{{ b }}</code>
      </label>
      <label v-for="b in stray" :key="b" class="bp-check stray" :data-testid="`decision-stray-${b}`">
        <input
          type="checkbox"
          checked
          :disabled="readonly"
          :data-testid="`decision-block-${b}`"
          @change="toggleBlock(b, ($event.target as HTMLInputElement).checked)"
        />
        <span>{{ te(`blueprintTerms.block.${b}`) ? t(`blueprintTerms.block.${b}`) : b }}</span>
        <code class="bp-code">{{ b }}</code>
        <span class="hint tone-warning">{{ t('blueprintEditor.decision.strayBlock', { event: t(`blueprintTerms.event.${event}`) }) }}</span>
      </label>
      <FieldIssues :codes="blockIssues" />
    </fieldset>

    <div class="bp-group">
      <div class="bp-group-head">
        <span class="label">{{ t('blueprintEditor.decision.questions') }}</span>
        <span class="muted mono bp-count">{{ questions.length }} / {{ limits.questions }}</span>
      </div>
      <FieldIssues :codes="at('questions')" />
      <fieldset v-for="(q, i) in questions" :key="i" class="bp-question" :data-testid="`question-${i}`">
        <legend class="bp-question-head">
          <span>{{ t('blueprintEditor.decision.question', { n: i + 1 }) }}</span>
          <button
            v-if="!readonly"
            type="button"
            class="bp-icon-button"
            :aria-label="t('blueprintEditor.decision.removeQuestion', { n: i + 1 })"
            :title="t('blueprintEditor.decision.removeQuestion', { n: i + 1 })"
            @click="removeQuestion(i)"
          >
            <AppIcon name="trash" :size="13" />
          </button>
        </legend>
        <label class="rg-field">
          <span class="label">{{ t('blueprintEditor.decision.questionName') }}</span>
          <input
            class="rg-input mono"
            :value="q.name ?? ''"
            :maxlength="limits.name"
            :disabled="readonly"
            :aria-invalid="invalid(`questions/${i}/name`)"
            @input="editQuestion(i, (x) => (x.name = ($event.target as HTMLInputElement).value))"
          />
          <FieldIssues :codes="at(`questions/${i}/name`)" />
        </label>
        <label class="rg-field">
          <span class="label">{{ t('blueprintEditor.decision.type') }}</span>
          <select
            class="rg-input"
            :value="q.type ?? 'yes_no'"
            :disabled="readonly"
            @change="setType(i, ($event.target as HTMLSelectElement).value as 'yes_no' | 'choice')"
          >
            <option value="yes_no">{{ t('blueprintEditor.questionType.yes_no') }}</option>
            <option value="choice">{{ t('blueprintEditor.questionType.choice') }}</option>
          </select>
          <FieldIssues :codes="at(`questions/${i}/type`)" />
        </label>
        <label class="rg-field">
          <span class="label">{{ t('blueprintEditor.decision.instructions') }}</span>
          <textarea
            class="rg-input bp-prose"
            :value="q.instructions ?? ''"
            :maxlength="limits.instructions"
            :disabled="readonly"
            :aria-invalid="invalid(`questions/${i}/instructions`)"
            :data-testid="`question-${i}-instructions`"
            @input="editQuestion(i, (x) => (x.instructions = ($event.target as HTMLTextAreaElement).value))"
          />
          <span class="hint">{{ t('blueprintEditor.decision.instructionsHint') }}</span>
          <FieldIssues :codes="at(`questions/${i}/instructions`)" />
        </label>
        <div v-if="q.type === 'choice'" class="bp-options">
          <span class="label">{{ t('blueprintEditor.decision.options') }}</span>
          <FieldIssues :codes="at(`questions/${i}/options`)" />
          <div v-for="(o, j) in q.options ?? []" :key="j" class="bp-option">
            <input
              class="rg-input mono"
              :value="o.name ?? ''"
              :maxlength="limits.name"
              :disabled="readonly"
              :aria-label="t('blueprintEditor.decision.optionName')"
              :placeholder="t('blueprintEditor.decision.optionName')"
              :aria-invalid="invalid(`questions/${i}/options/${j}/name`)"
              @input="editQuestion(i, (x) => (x.options![j].name = ($event.target as HTMLInputElement).value))"
            />
            <input
              class="rg-input"
              :value="o.description ?? ''"
              :maxlength="limits.instructions"
              :disabled="readonly"
              :aria-label="t('blueprintEditor.decision.optionDescription')"
              :placeholder="t('blueprintEditor.decision.optionDescription')"
              :aria-invalid="invalid(`questions/${i}/options/${j}/description`)"
              @input="editQuestion(i, (x) => (x.options![j].description = ($event.target as HTMLInputElement).value))"
            />
            <button
              v-if="!readonly"
              type="button"
              class="bp-icon-button"
              :aria-label="t('blueprintEditor.decision.removeOption', { n: j + 1 })"
              :title="t('blueprintEditor.decision.removeOption', { n: j + 1 })"
              @click="removeOption(i, j)"
            >
              <AppIcon name="cross" :size="12" />
            </button>
            <FieldIssues class="bp-option-issues" :codes="[...at(`questions/${i}/options/${j}/name`), ...at(`questions/${i}/options/${j}/description`)]" />
          </div>
          <NButton
            v-if="!readonly && (q.options?.length ?? 0) < limits.options"
            size="tiny"
            class="rg-subtle"
            @click="addOption(i)"
          >
            <AppIcon name="plus" :size="12" />{{ t('blueprintEditor.decision.addOption') }}
          </NButton>
        </div>
      </fieldset>
      <NButton
        v-if="!readonly && questions.length < limits.questions"
        size="small"
        class="rg-subtle bp-add"
        data-testid="add-question"
        @click="addQuestion"
      >
        <AppIcon name="plus" :size="13" />{{ t('blueprintEditor.decision.addQuestion') }}
      </NButton>
    </div>
  </div>
</template>
