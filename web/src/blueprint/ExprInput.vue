<script lang="ts">
import { StreamLanguage, syntaxHighlighting } from '@codemirror/language'
import { tokenize, type Token } from './expr/tokenize'

type LineState = { line: string; tokens: Token[]; afterDot: boolean }
type TemplateState = { afterDot: boolean; inside: boolean }

function styleOf(t: Token, afterDot: boolean): string | null {
  switch (t.type) {
    case 'ident':
      return afterDot ? 'propertyName' : 'variableName'
    case 'keyword':
      return 'keyword'
    case 'string':
      return 'string'
    case 'number':
      return 'number'
    case 'operator':
      return 'operator'
    case 'punct':
      return 'punctuation'
    case 'hash':
      return 'meta'
    default:
      return 'invalid'
  }
}

const language = StreamLanguage.define<LineState>({
  name: 'condexpr',
  startState: () => ({ line: '', tokens: [], afterDot: false }),
  copyState: (s) => ({ ...s }),
  token(stream, state) {
    if (stream.eatSpace()) return null
    if (state.line !== stream.string) {
      state.line = stream.string
      state.tokens = tokenize(stream.string)
    }
    const tok = state.tokens.find((t) => t.from === stream.pos)
    if (!tok) {
      stream.next()
      return null
    }
    stream.pos = tok.to
    const afterDot = state.afterDot
    state.afterDot = tok.text === '.' || tok.text === '?.'
    return styleOf(tok, afterDot)
  },
})

const templateLanguage = StreamLanguage.define<TemplateState>({
  name: 'condexpr-template',
  startState: () => ({ afterDot: false, inside: false }),
  copyState: (s) => ({ ...s }),
  token(stream, state) {
    if (!state.inside) {
      if (stream.match('{{')) {
        state.inside = true
        state.afterDot = false
        return 'punctuation'
      }
      while (!stream.eol() && !stream.match('{{', false)) stream.next()
      return null
    }
    if (stream.match('}}')) {
      state.inside = false
      return 'punctuation'
    }
    if (stream.eatSpace()) return null
    const close = stream.string.indexOf('}}', stream.pos)
    const end = close < 0 ? stream.string.length : close
    const tok = tokenize(stream.string.slice(stream.pos, end))[0]
    if (!tok) {
      stream.next()
      return null
    }
    stream.pos += tok.to
    const afterDot = state.afterDot
    state.afterDot = tok.text === '.' || tok.text === '?.'
    return styleOf(tok, afterDot)
  },
})

const CLASSES: Record<string, string> = {
  variableName: 'bp-x-ref',
  propertyName: 'bp-x-field',
  keyword: 'bp-x-keyword',
  string: 'bp-x-string',
  number: 'bp-x-number',
  operator: 'bp-x-op',
  punctuation: 'bp-x-punct',
  meta: 'bp-x-hash',
  invalid: 'bp-x-invalid',
}

const highlight = syntaxHighlighting({
  style: (tags) => tags.map((t) => CLASSES[String(t)]).filter(Boolean).join(' ') || null,
})

const TYPE: Record<string, string> = { struct: 'namespace', string: 'text', number: 'constant', bool: 'constant', list: 'variable', any: 'variable' }
</script>

<script setup lang="ts">
import { onBeforeUnmount, onMounted, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { autocompletion, type CompletionContext, type CompletionResult } from '@codemirror/autocomplete'
import { defaultKeymap, history, historyKeymap } from '@codemirror/commands'
import { setDiagnostics, type Diagnostic } from '@codemirror/lint'
import { Compartment, EditorState, type Extension } from '@codemirror/state'
import { EditorView, keymap } from '@codemirror/view'
import { complete, completeTemplate, type Scope } from './expr/complete'
import type { Issue } from './issues'
import { useIssueText } from './text'

const props = defineProps<{
  modelValue: string
  template?: boolean
  single?: boolean
  scope?: Scope
  errors?: Issue[]
  warnings?: Issue[]
  readonly?: boolean
  invalid?: boolean
  labelledby?: string
  describedby?: string
}>()
const emit = defineEmits<{ 'update:modelValue': [value: string] }>()
const { locale, t } = useI18n()
const issueText = useIssueText()

const host = ref<HTMLElement | null>(null)
let view: EditorView | null = null
let syncing = false
const editing = new Compartment()
const attrs = new Compartment()

function source(ctx: CompletionContext): CompletionResult | null {
  const text = ctx.state.doc.toString()
  const r = (props.template ? completeTemplate : complete)(text, ctx.pos, props.scope ?? {})
  if (!r?.options.length) return null
  const before = text.slice(r.from - 1, r.from)
  if (!ctx.explicit && r.from === r.to && before !== '.' && before !== r.quote) return null
  const close = r.quote && text.slice(ctx.pos, ctx.pos + 1) !== r.quote ? r.quote : ''
  return {
    from: r.from,
    to: r.to,
    validFor: /^[\p{L}\p{N}_$]*$/u,
    options: r.options.map((o) => ({ label: o.label, type: TYPE[o.kind], detail: r.quote ? undefined : o.nullable ? `${o.kind} · ${t('blueprintEditor.condition.maybeNil')}` : o.kind, apply: o.label + close })),
  }
}

function editingExtensions(): Extension {
  if (props.readonly) return [EditorState.readOnly.of(true), EditorView.editable.of(false)]
  return [history(), keymap.of([...defaultKeymap, ...historyKeymap]), autocompletion({ override: [source], icons: false })]
}

function contentAttrs(): Extension {
  const a: Record<string, string> = { 'aria-multiline': 'true', spellcheck: 'false', autocapitalize: 'off', autocorrect: 'off' }
  if (props.labelledby) a['aria-labelledby'] = props.labelledby
  if (props.describedby) a['aria-describedby'] = props.describedby
  if (props.invalid) a['aria-invalid'] = 'true'
  if (props.readonly) a['aria-readonly'] = 'true'
  return EditorView.contentAttributes.of(a)
}

function diagnostics(): Diagnostic[] {
  if (props.readonly || !view) return []
  const len = view.state.doc.length
  const out: Diagnostic[] = []
  const add = (list: Issue[] | undefined, severity: 'error' | 'warning', text: (i: Issue) => string) => {
    for (const i of list ?? []) {
      if (i.from === undefined || i.to === undefined) continue
      const from = Math.min(Math.max(i.from, 0), len)
      const to = Math.min(Math.max(i.to, from), len)
      out.push({ from, to, severity, message: text(i) })
    }
  }
  add(props.errors, 'error', issueText.error)
  add(props.warnings, 'warning', issueText.warning)
  return out
}

function syncDiagnostics() {
  if (view) view.dispatch(setDiagnostics(view.state, diagnostics()))
}

onMounted(() => {
  if (!host.value) throw new Error('ExprInput host is not mounted')
  view = new EditorView({
    parent: host.value,
    state: EditorState.create({
      doc: props.modelValue,
      extensions: [
        props.template ? templateLanguage : language,
        highlight,
        EditorView.lineWrapping,
        editing.of(editingExtensions()),
        attrs.of(contentAttrs()),
        EditorView.updateListener.of((u) => {
          if (u.docChanged && !syncing) emit('update:modelValue', u.state.doc.toString())
        }),
      ],
    }),
  })
  syncDiagnostics()
})

onBeforeUnmount(() => {
  view?.destroy()
  view = null
})

watch(
  () => props.modelValue,
  (v) => {
    if (!view || v === view.state.doc.toString()) return
    syncing = true
    try {
      view.dispatch({ changes: { from: 0, to: view.state.doc.length, insert: v } })
    } finally {
      syncing = false
    }
  },
)

watch(
  () => props.readonly,
  () => view?.dispatch({ effects: editing.reconfigure(editingExtensions()) }),
)

watch(
  () => [props.invalid, props.labelledby, props.describedby, props.readonly],
  () => view?.dispatch({ effects: attrs.reconfigure(contentAttrs()) }),
)

watch(() => [props.errors, props.warnings, props.readonly, locale.value], syncDiagnostics)

defineExpose({ focus: () => view?.focus() })
</script>

<template>
  <div
    ref="host"
    class="bp-expr-input"
    :class="{ readonly, invalid, template, single }"
  />
</template>

<style>
.bp-expr-input .cm-editor {
  min-height: 72px;
  border: 1px solid var(--edge);
  border-radius: 5px;
  background: var(--bg);
  color: var(--ink);
  font: 12px / 1.6 var(--mono);
  transition: border-color 0.16s;
}
.bp-expr-input .cm-editor.cm-focused {
  border-color: var(--accent);
  outline: 1px solid var(--accent);
}
.bp-expr-input.invalid .cm-editor {
  border-color: color-mix(in srgb, var(--red) 60%, var(--edge));
}
.bp-expr-input.readonly .cm-editor {
  background: var(--surface-2);
  color: var(--soft);
}
.bp-expr-input .cm-scroller {
  font: inherit;
  line-height: inherit;
}
.bp-expr-input.template .cm-scroller {
  max-height: 240px;
  overflow: auto;
}
.bp-expr-input .cm-content {
  min-height: 70px;
  padding: 5px 0;
  caret-color: var(--accent);
}
.bp-expr-input.single .cm-editor {
  min-height: 32px;
}
.bp-expr-input.single .cm-content {
  min-height: 30px;
}
.bp-expr-input .cm-line {
  padding: 0 8px;
}
.bp-expr-input .cm-cursor {
  border-left: 1.5px solid var(--accent);
}
.bp-expr-input .cm-selectionBackground,
.bp-expr-input .cm-focused .cm-selectionBackground,
.bp-expr-input .cm-content ::selection {
  background: var(--accent-soft) !important;
}
.bp-x-ref {
  color: var(--accent);
  font-weight: 600;
}
.bp-x-field {
  color: var(--ink);
}
.bp-x-keyword {
  color: var(--violet);
  font-weight: 600;
}
.bp-x-string {
  color: var(--good);
}
.bp-x-number {
  color: var(--coral);
}
.bp-x-op,
.bp-x-punct {
  color: var(--muted);
}
.bp-x-hash {
  color: var(--warning);
  font-weight: 600;
}
.bp-x-invalid {
  color: var(--red);
}
.bp-expr-input .cm-lintRange {
  background: none;
  text-decoration: underline wavy;
  text-decoration-skip-ink: none;
  text-underline-offset: 3px;
}
.bp-expr-input .cm-lintRange-error {
  text-decoration-color: var(--red);
  background-color: color-mix(in srgb, var(--red) 12%, transparent);
}
.bp-expr-input .cm-lintRange-warning {
  text-decoration-color: var(--warning);
  background-color: color-mix(in srgb, var(--warning) 12%, transparent);
}
.bp-expr-input .cm-tooltip {
  border: 1px solid var(--edge-strong);
  border-radius: 6px;
  background: var(--surface);
  color: var(--ink);
  box-shadow: var(--shadow);
  overflow: hidden;
}
.bp-expr-input .cm-tooltip-autocomplete > ul {
  max-height: 14em;
  font: 12px / 1.5 var(--mono);
}
.bp-expr-input .cm-tooltip-autocomplete > ul > li {
  display: flex;
  align-items: baseline;
  gap: 10px;
  padding: 3px 10px;
}
.bp-expr-input .cm-tooltip-autocomplete > ul > li[aria-selected] {
  background: var(--accent-soft);
  color: var(--ink);
}
.bp-expr-input .cm-completionMatchedText {
  color: var(--accent);
  text-decoration: none;
  font-weight: 650;
}
.bp-expr-input .cm-completionDetail {
  margin-left: auto;
  color: var(--muted);
  font-style: normal;
  font-size: 10px;
}
.bp-expr-input .cm-tooltip-lint {
  padding: 0;
}
.bp-expr-input .cm-diagnostic {
  padding: 6px 10px;
  font: 12px / 1.45 var(--sans);
  border-left-width: 3px;
}
.bp-expr-input .cm-diagnostic-error {
  border-left-color: var(--red);
}
.bp-expr-input .cm-diagnostic-warning {
  border-left-color: var(--warning);
}
</style>
