<script setup lang="ts">
import { computed, h, nextTick, onBeforeUnmount, onMounted, ref, watch } from 'vue'
import { Translation, useI18n } from 'vue-i18n'
import { RouterLink, useRouter } from 'vue-router'
import { NButton, NDropdown, NSpin, useMessage, type DropdownOption } from 'naive-ui'
import {
  createBlueprint,
  createBlueprintFolder,
  deleteBlueprint,
  deleteBlueprintFolder,
  exportBlueprintFolder,
  getBlueprintOptions,
  listActionFailures,
  listBlueprints,
  listFailedTraces,
  listGroupKvBusyFailures,
  listQuotaFailures,
  previewBlueprintGc,
  runBlueprintGc,
  setBlueprintLayout,
  updateBlueprint,
  updateBlueprintFolder,
} from '../api/gen/sdk.gen'
import type { ActionFailureItem, QuotaFailureItem, GroupKvBusyFailure, BlueprintFile, BlueprintFolder, BlueprintItem, BlueprintLayout, UpdateBlueprintInputBody } from '../api/gen/types.gen'
import { HttpError, statusOf, unwrap } from '../api/result'
import { useGroup } from '../composables/useGroup'
import { useRowLink } from '../composables/useRowLink'
import { dateTime, dayTime, relativeTime } from '../format'
import AppIcon from '../components/AppIcon.vue'
import PageHead from '../components/PageHead.vue'
import DialogShell from '../components/DialogShell.vue'
import SegControl from '../components/SegControl.vue'
import { useConfirm } from '../composables/useConfirm'
import { applySwitch } from '../composables/switchRevert'
import { EVENTS } from '../blueprint/config'
import { saveJson } from '../blueprint/download'
import { gate, parseBlueprintFile, tooLarge, type GateError } from '../blueprint/import/file'
import { freeName } from '../blueprint/import/names'
import { startImport, takeOutcome, type ImportOutcome } from '../blueprint/import/session'
import { BLUEPRINT_DRAG, dropIndex, folderOf, FOLDER_DRAG, moveBlueprint, moveFolder, sameLayout, toLayoutInput } from '../blueprint/layout'

type Notice = { tone: 'tone-red' | 'tone-warning'; text: string }
type EventKind = BlueprintItem['event']
type Drag = { kind: 'blueprint' | 'folder'; id: number }
type Over = { kind: 'blueprint'; folder: number; before: number } | { kind: 'folder'; before: number }

const MANAGE = 'group.blueprints.manage'
const GC = 'group.blueprints.gc'
const REASONS = ['invalid_input', 'name_taken', 'limit_reached', 'folder_is_default', 'folder_empty', 'layout_changed']

const i18n = useI18n()
const { t, locale } = i18n
const te = (key: string) => i18n.te(key)
const router = useRouter()
const openRow = useRowLink()
const { confirm } = useConfirm()
const message = useMessage()
const { group } = useGroup()

const layout = ref<BlueprintLayout | null>(null)
const loadError = ref<number | null>(null)
const loading = ref(false)
const notice = ref<Notice | null>(null)
const busy = ref<string | null>(null)
const now = ref(Date.now())
const announce = ref('')

const creating = ref(false)
const newName = ref('')
const newEvent = ref<EventKind>('message')
const createError = ref<{ summary: string; name?: string; event?: string } | null>(null)
const submitting = ref(false)

const folderCreating = ref(false)
const folderName = ref('')
const folderError = ref<{ summary: string; name?: string } | null>(null)
const noticeBox = ref<HTMLElement | null>(null)

const renaming = ref<number | null>(null)
const renameValue = ref('')
const renameError = ref<string | null>(null)

const importInput = ref<HTMLInputElement | null>(null)
const importing = ref(false)
const pendingFile = ref<BlueprintFile | null>(null)
const importFolder = ref<number | null>(null)
const outcome = ref<ImportOutcome | null>(null)

const drag = ref<Drag | null>(null)
const over = ref<Over | null>(null)

const groupId = computed(() => group.value.id)
const actions = computed(() => group.value.allowed_actions ?? [])
const canManage = computed(() => actions.value.includes(MANAGE))
const canGc = computed(() => actions.value.includes(GC))
const folders = computed(() => layout.value?.folders ?? [])
const total = computed(() => folders.value.reduce((n, f) => n + (f.blueprints?.length ?? 0), 0))
const count = computed(() => layout.value?.blueprint_count ?? total.value)
const limit = computed(() => layout.value?.blueprint_limit ?? 0)
const atLimit = computed(() => !!layout.value && count.value >= limit.value)
const overLimit = computed(() => !!layout.value && count.value > limit.value)
const folderAtLimit = computed(() => !!layout.value && layout.value.folder_count >= layout.value.folder_limit)
const canMove = computed(() => canManage.value && busy.value !== 'layout')
const eventOptions = computed(() => EVENTS.map((e) => ({ value: e, label: t(`blueprintTerms.event.${e}`), testid: `create-event-${e}` })))

watch(notice, (n) => {
  if (n) void nextTick(() => noticeBox.value?.scrollIntoView?.({ block: 'nearest' }))
})

async function load() {
  loading.value = true
  try {
    layout.value = unwrap(await listBlueprints({ path: { group_id: groupId.value } }))
    loadError.value = null
  } catch (err) {
    loadError.value = statusOf(err)
  } finally {
    loading.value = false
  }
}

function debugLeft(b: BlueprintItem) {
  const ms = b.debug_until ? Date.parse(b.debug_until) - now.value : 0
  if (ms <= 0) return null
  const mins = Math.max(1, Math.ceil(ms / 60_000))
  const hrs = Math.floor(mins / 60)
  return hrs ? t('blueprintTerms.hm', { h: hrs, m: mins % 60 }) : t('blueprintTerms.m', { m: mins })
}

function fieldText(code: string) {
  const known = ['required', 'too_long', 'invalid_chars', 'unknown_value']
  return t(`blueprints.field.${known.includes(code) ? code : 'invalid'}`)
}

function failure(err: unknown, subject: 'blueprint' | 'folder' = 'blueprint'): string {
  if (err instanceof HttpError && err.reason && REASONS.includes(err.reason)) {
    if (subject === 'folder' && (err.reason === 'name_taken' || err.reason === 'limit_reached')) return t(`blueprints.folderReason.${err.reason}`, { limit: layout.value?.folder_limit ?? '' })
    return t(`blueprints.reason.${err.reason}`)
  }
  if (statusOf(err) === 404) return subject === 'folder' ? t('blueprints.folderReason.gone') : t('blueprints.reason.gone')
  if (statusOf(err) === 503) return t('common.unavailable')
  return t('common.actionFailed')
}

function nameField(err: unknown): string | undefined {
  for (const f of err instanceof HttpError ? err.errors : []) {
    if (f.location.replace(/^body\./, '') === 'name') return fieldText(f.message)
  }
  return undefined
}

function openCreate() {
  newName.value = ''
  newEvent.value = 'message'
  createError.value = null
  creating.value = true
}

async function submitCreate() {
  createError.value = null
  submitting.value = true
  try {
    const d = unwrap(
      await createBlueprint({
        path: { group_id: groupId.value },
        body: { name: newName.value, event: newEvent.value, source_name: locale.value === 'zh-CN' ? '消息源' : 'Event source' },
      }),
    )
    creating.value = false
    message.success(t('blueprints.created', { name: d.name }))
    await router.push(`/groups/${groupId.value}/blueprints/${d.id}`)
  } catch (err) {
    const e: { summary: string; name?: string; event?: string } = { summary: failure(err) }
    if (err instanceof HttpError && err.reason === 'name_taken') e.name = t('blueprints.reason.name_taken')
    for (const f of err instanceof HttpError ? err.errors : []) {
      const field = f.location.replace(/^body\./, '')
      if (field === 'name' || field === 'event') e[field] = fieldText(f.message)
    }
    createError.value = e
    if (err instanceof HttpError && err.reason === 'limit_reached') void load()
  } finally {
    submitting.value = false
  }
}

function openFolderCreate() {
  folderName.value = ''
  folderError.value = null
  folderCreating.value = true
}

async function submitFolder() {
  folderError.value = null
  submitting.value = true
  try {
    const f = unwrap(await createBlueprintFolder({ path: { group_id: groupId.value }, body: { name: folderName.value } }))
    folderCreating.value = false
    message.success(t('blueprints.folderCreated', { name: f.name }))
    await load()
  } catch (err) {
    folderError.value = { summary: failure(err, 'folder'), name: nameField(err) ?? (err instanceof HttpError && err.reason === 'name_taken' ? failure(err, 'folder') : undefined) }
    if (err instanceof HttpError && err.reason === 'limit_reached') void load()
  } finally {
    submitting.value = false
  }
}

function startRename(f: BlueprintFolder) {
  renaming.value = f.id
  renameValue.value = f.name
  renameError.value = null
  void nextTick(() => document.querySelector<HTMLInputElement>(`[data-testid="rename-input-${f.id}"]`)?.focus())
}

async function submitRename(f: BlueprintFolder) {
  const name = renameValue.value
  if (name === f.name) {
    renaming.value = null
    return
  }
  renameError.value = null
  busy.value = `folder:${f.id}`
  try {
    const next = unwrap(await updateBlueprintFolder({ path: { group_id: groupId.value, folder_id: f.id }, body: { name } }))
    f.name = next.name
    renaming.value = null
  } catch (err) {
    renameError.value = nameField(err) ?? failure(err, 'folder')
  } finally {
    busy.value = null
  }
}

function toggleFolder(e: Event, f: BlueprintFolder) {
  return applySwitch(e, () => folders.value.find((x) => x.id === f.id)?.enabled ?? f.enabled, async (enabled) => {
    notice.value = null
    busy.value = `folder:${f.id}`
    try {
      const next = unwrap(await updateBlueprintFolder({ path: { group_id: groupId.value, folder_id: f.id }, body: { enabled } }))
      f.enabled = next.enabled
    } catch (err) {
      notice.value = { tone: 'tone-red', text: failure(err, 'folder') }
      void load()
    } finally {
      busy.value = null
    }
  })
}

async function askDeleteFolder(f: BlueprintFolder) {
  notice.value = null
  busy.value = `folder:${f.id}`
  let fresh: BlueprintLayout
  try {
    fresh = unwrap(await listBlueprints({ path: { group_id: groupId.value } }))
  } catch (err) {
    notice.value = { tone: 'tone-red', text: failure(err, 'folder') }
    return
  } finally {
    busy.value = null
  }
  layout.value = fresh
  const current = fresh.folders?.find((x) => x.id === f.id)
  if (!current) {
    notice.value = { tone: 'tone-warning', text: t('blueprints.folderReason.gone') }
    return
  }
  const names = (current.blueprints ?? []).map((b) => b.name)
  await ask({
    tone: 'danger',
    title: t('blueprints.folderDeleteTitle'),
    content: () =>
      h('div', { class: 'dialog-body' }, [
        h('p', names.length ? t('blueprints.folderDeleteWithBlueprints', { n: names.length }) : t('blueprints.folderDeleteConfirm')),
        h('div', { class: 'dialog-target' }, current.name),
        names.length
          ? h(
              'ul',
              { class: 'folder-delete-list', 'aria-label': t('blueprints.folderDeleteListLabel', { name: current.name }), 'data-testid': 'folder-delete-list' },
              names.map((n, i) => h('li', { key: i }, n)),
            )
          : null,
      ]),
    positiveText: t('blueprints.delete'),
    action: () => removeFolder(f),
  })
}

async function ask(o: Parameters<typeof confirm>[0]) {
  try {
    await confirm({ ...o, tone: 'danger' })
  } catch (err) {
    notice.value = { tone: 'tone-red', text: failure(err) }
  }
}

async function removeFolder(f: BlueprintFolder) {
  notice.value = null
  busy.value = `folder:${f.id}`
  const res = await deleteBlueprintFolder({ path: { group_id: groupId.value, folder_id: f.id } }).finally(() => (busy.value = null))
  if (res.response?.status === 204) message.success(t('blueprints.folderDeleted'))
  else {
    try {
      unwrap(res)
    } catch (err) {
      notice.value = { tone: statusOf(err) === 404 ? 'tone-warning' : 'tone-red', text: failure(err, 'folder') }
    }
  }
  void load()
}

async function downloadFolder(f: BlueprintFolder) {
  notice.value = null
  busy.value = `download:${f.id}`
  try {
    saveJson(f.name, unwrap(await exportBlueprintFolder({ path: { group_id: groupId.value, folder_id: f.id } })))
  } catch (err) {
    notice.value = { tone: statusOf(err) === 404 || (err instanceof HttpError && err.reason === 'folder_empty') ? 'tone-warning' : 'tone-red', text: failure(err, 'folder') }
    if (statusOf(err) === 404) void load()
  } finally {
    busy.value = null
  }
}

async function patch(b: BlueprintItem, body: UpdateBlueprintInputBody) {
  notice.value = null
  busy.value = `${Object.keys(body)[0]}:${b.id}`
  try {
    const next = unwrap(await updateBlueprint({ path: { group_id: groupId.value, blueprint_id: b.id }, body }))
    for (const f of folders.value) {
      const i = f.blueprints?.findIndex((x) => x.id === b.id) ?? -1
      if (f.blueprints && i >= 0) f.blueprints[i] = { ...f.blueprints[i], ...next }
    }
    now.value = Date.now()
  } catch (err) {
    notice.value = { tone: 'tone-red', text: failure(err) }
    void load()
  } finally {
    busy.value = null
  }
}

function toggleBlueprint(e: Event, b: BlueprintItem) {
  const saved = () => {
    const at = folderOf(folders.value, b.id)
    return at ? (folders.value[at.folder].blueprints?.[at.index].enabled ?? false) : b.enabled
  }
  return applySwitch(e, saved, (enabled) => patch(b, { enabled }))
}

function askDelete(b: BlueprintItem) {
  return ask({
    tone: 'danger',
    title: t('blueprints.deleteTitle'),
    content: () =>
      h('div', { class: 'dialog-body' }, [
        h('p', t('blueprints.deleteConfirm')),
        h('div', { class: 'dialog-target' }, `${b.name} · ${t(`blueprintTerms.event.${b.event}`)} · v${b.current_version}`),
        h('p', { class: 'dialog-warn' }, t('blueprints.deleteIrreversible')),
      ]),
    positiveText: t('blueprints.delete'),
    action: () => remove(b),
  })
}

async function remove(b: BlueprintItem) {
  notice.value = null
  busy.value = `delete:${b.id}`
  const { response } = await deleteBlueprint({ path: { group_id: groupId.value, blueprint_id: b.id } }).finally(() => (busy.value = null))
  if (response?.status === 204) message.success(t('blueprints.deleted'))
  else notice.value = { tone: response?.status === 404 ? 'tone-warning' : 'tone-red', text: failure(new HttpError(response?.status ?? 0)) }
  void load()
}

async function applyLayout(next: BlueprintFolder[], said: string) {
  if (!layout.value || sameLayout(folders.value, next)) return
  notice.value = null
  const prev = layout.value
  layout.value = { ...prev, folders: next }
  busy.value = 'layout'
  try {
    layout.value = unwrap(await setBlueprintLayout({ path: { group_id: groupId.value }, body: { folders: toLayoutInput(next) } }))
    announce.value = said
  } catch (err) {
    layout.value = prev
    if (err instanceof HttpError && err.reason === 'layout_changed') {
      notice.value = { tone: 'tone-warning', text: t('blueprints.reason.layout_changed') }
      await load()
    } else {
      notice.value = { tone: 'tone-red', text: failure(err) }
    }
  } finally {
    busy.value = null
  }
}

function placeText(folderId: number, before: number, list: BlueprintFolder[]) {
  const f = list.find((x) => x.id === folderId)
  return t('blueprints.placed', { folder: f?.name ?? '', n: before + 1 })
}

function moveBlueprintTo(b: BlueprintItem, folderId: number, before: number) {
  const next = moveBlueprint(folders.value, b.id, folderId, before)
  const at = folderOf(next, b.id)
  void applyLayout(next, `${b.name}: ${placeText(folderId, at?.index ?? 0, next)}`)
}

function moveFolderTo(f: BlueprintFolder, before: number) {
  const next = moveFolder(folders.value, f.id, before)
  void applyLayout(next, t('blueprints.folderPlaced', { name: f.name, n: next.findIndex((x) => x.id === f.id) + 1 }))
}

function blueprintMenu(f: BlueprintFolder, i: number): DropdownOption[] {
  const list = f.blueprints ?? []
  const others = folders.value.filter((x) => x.id !== f.id)
  return [
    { key: 'up', label: t('blueprints.moveUp'), disabled: i === 0 },
    { key: 'down', label: t('blueprints.moveDown'), disabled: i === list.length - 1 },
    {
      key: 'to',
      label: t('blueprints.moveTo'),
      disabled: !others.length,
      children: others.map((x) => ({ key: `to:${x.id}`, label: x.name })),
    },
  ]
}

function onBlueprintMenu(f: BlueprintFolder, b: BlueprintItem, i: number, key: string) {
  if (key === 'up') moveBlueprintTo(b, f.id, i - 1)
  else if (key === 'down') moveBlueprintTo(b, f.id, i + 2)
  else if (key.startsWith('to:')) {
    const to = folders.value.find((x) => x.id === Number(key.slice(3)))
    if (to) moveBlueprintTo(b, to.id, to.blueprints?.length ?? 0)
  }
}

function folderMenu(f: BlueprintFolder, fi: number): DropdownOption[] {
  const empty = !f.blueprints?.length
  const download: DropdownOption = { key: 'download', label: t('blueprints.folderDownload'), disabled: empty || busy.value === `download:${f.id}` }
  if (!canManage.value) return [download]
  return [
    download,
    { type: 'divider', key: 'd0' },
    { key: 'up', label: t('blueprints.moveUp'), disabled: fi === 0 || !canMove.value },
    { key: 'down', label: t('blueprints.moveDown'), disabled: fi === folders.value.length - 1 || !canMove.value },
    { type: 'divider', key: 'd1' },
    { key: 'rename', label: t('blueprints.folderRename'), disabled: !canMove.value },
    ...(f.is_default ? [] : [{ key: 'delete', label: t('blueprints.folderDelete'), disabled: !canMove.value || busy.value === `folder:${f.id}` }]),
  ]
}

function onFolderMenu(f: BlueprintFolder, fi: number, key: string) {
  if (key === 'download') void downloadFolder(f)
  else if (key === 'up') moveFolderTo(f, fi - 1)
  else if (key === 'down') moveFolderTo(f, fi + 2)
  else if (key === 'rename') startRename(f)
  else if (key === 'delete') void askDeleteFolder(f)
}

function startDrag(e: DragEvent, d: Drag) {
  if (!canMove.value || !e.dataTransfer) { e.preventDefault(); return; }
  drag.value = d
  e.dataTransfer.effectAllowed = 'move'
  e.dataTransfer.setData(d.kind === 'blueprint' ? BLUEPRINT_DRAG : FOLDER_DRAG, String(d.id))
  e.dataTransfer.setData('text/plain', String(d.id))
}

function endDrag() {
  drag.value = null
  over.value = null
}

function overRow(e: DragEvent, f: BlueprintFolder, i: number) {
  if (drag.value?.kind !== 'blueprint') return
  e.preventDefault()
  e.stopPropagation()
  if (e.dataTransfer) e.dataTransfer.dropEffect = 'move'
  over.value = { kind: 'blueprint', folder: f.id, before: dropIndex(e, i) }
}

function overFolder(e: DragEvent, f: BlueprintFolder, fi: number) {
  if (!drag.value) return
  e.preventDefault()
  if (e.dataTransfer) e.dataTransfer.dropEffect = 'move'
  if (drag.value.kind === 'blueprint') {
    over.value = { kind: 'blueprint', folder: f.id, before: f.blueprints?.length ?? 0 }
  } else {
    over.value = { kind: 'folder', before: dropIndex(e, fi) }
  }
}

function drop(e: DragEvent) {
  e.preventDefault()
  e.stopPropagation()
  const d = drag.value
  const o = over.value
  endDrag()
  if (!d || !o) return
  if (d.kind === 'blueprint' && o.kind === 'blueprint') {
    const at = folderOf(folders.value, d.id)
    const b = at ? (folders.value[at.folder].blueprints?.[at.index] ?? null) : null
    if (b) moveBlueprintTo(b, o.folder, o.before)
  } else if (d.kind === 'folder' && o.kind === 'folder') {
    const f = folders.value.find((x) => x.id === d.id)
    if (f) moveFolderTo(f, o.before)
  }
}

function rowDrop(f: BlueprintFolder, i: number) {
  const o = over.value
  if (o?.kind !== 'blueprint' || o.folder !== f.id) return null
  if (o.before === i) return 'drop-above'
  if (o.before === i + 1 && i === (f.blueprints?.length ?? 0) - 1) return 'drop-below'
  return null
}

function folderDrop(fi: number) {
  const o = over.value
  if (o?.kind !== 'folder') return null
  if (o.before === fi) return 'drop-above'
  if (o.before === fi + 1 && fi === folders.value.length - 1) return 'drop-below'
  return null
}

async function startGc() {
  notice.value = null
  busy.value = 'gc'
  try {
    const { versions } = unwrap(await previewBlueprintGc({ path: { group_id: groupId.value } }))
    if (!versions) {
      message.info(t('blueprints.gcNothing'))
      return
    }
    busy.value = null
    await ask({
      tone: 'danger',
      title: t('blueprints.gcTitle'),
      content: () => h('div', { class: 'dialog-body' }, [h('p', t('blueprints.gcConfirm', { n: versions })), h('p', { class: 'dialog-warn' }, t('blueprints.gcIrreversible'))]),
      positiveText: t('blueprints.gcRun', { n: versions }),
      action: runGc,
    })
  } catch (err) {
    notice.value = { tone: 'tone-red', text: failure(err) }
  } finally {
    busy.value = null
  }
}

async function runGc() {
  busy.value = 'gc'
  try {
    const { deleted } = unwrap(await runBlueprintGc({ path: { group_id: groupId.value } }))
    message.success(t('blueprints.gcDone', { n: deleted }))
  } catch (err) {
    notice.value = { tone: 'tone-red', text: failure(err) }
  } finally {
    busy.value = null
  }
}

const FOLDER_TRIES = 5

function gateText(e: GateError, file?: BlueprintFile): string {
  const name = e.index !== undefined ? (file?.blueprints?.[e.index]?.name ?? '') : ''
  const room = Math.max(0, (layout.value?.blueprint_limit ?? 0) - (layout.value?.blueprint_count ?? 0))
  return t(`blueprintImport.gate.${e.code}`, {
    name,
    n: file?.blueprints?.length ?? 0,
    room,
    limit: e.code === 'folders_full' ? (layout.value?.folder_limit ?? 0) : '',
    nodes: nodeLimit.value,
  })
}

const nodeLimit = ref(50)

function chooseImportFile() {
  if (!importInput.value || importing.value) return
  importInput.value.value = ''
  importInput.value.click()
}

async function onImportFile(e: Event) {
  const input = e.target as HTMLInputElement
  const picked = input.files?.[0]
  if (!picked || importing.value) return
  notice.value = null
  outcome.value = null
  if (tooLarge(picked.size)) {
    notice.value = { tone: 'tone-red', text: gateText({ code: 'too_large' }) }
    return
  }
  importing.value = true
  try {
    const parsed = parseBlueprintFile(await picked.text())
    const [l, o] = await Promise.all([listBlueprints({ path: { group_id: groupId.value } }), getBlueprintOptions({ path: { group_id: groupId.value } })])
    const fresh = unwrap(l)
    const limits = unwrap(o).limits
    layout.value = fresh
    nodeLimit.value = limits.nodes
    if ('error' in parsed) {
      notice.value = { tone: 'tone-red', text: gateText(parsed.error) }
      return
    }
    const refused = gate(parsed.file, fresh, limits)
    if (refused) {
      notice.value = { tone: 'tone-red', text: gateText(refused, parsed.file) }
      return
    }
    if (parsed.file.folder) await importIntoNewFolder(parsed.file, parsed.file.folder.name)
    else {
      pendingFile.value = parsed.file
      importFolder.value = folders.value.find((f) => f.is_default)?.id ?? folders.value[0]?.id ?? null
    }
  } catch (err) {
    notice.value = { tone: 'tone-red', text: failure(err) }
  } finally {
    importing.value = false
  }
}

async function importIntoNewFolder(file: BlueprintFile, base: string) {
  const taken = folders.value.map((f) => f.name)
  let n = 1
  let last: unknown = null
  for (let i = 0; i < FOLDER_TRIES; i++) {
    const next = freeName(base, taken, n)
    try {
      const f = unwrap(await createBlueprintFolder({ path: { group_id: groupId.value }, body: { name: next.name } }))
      await openImport(file, { id: f.id, name: f.name })
      return
    } catch (err) {
      last = err
      if (!(err instanceof HttpError && err.reason === 'name_taken')) break
      taken.push(next.name)
      n = next.n + 1
    }
  }
  notice.value = { tone: 'tone-red', text: failure(last, 'folder') }
  if (last instanceof HttpError && last.reason === 'limit_reached') void load()
}

async function confirmImportFolder() {
  const file = pendingFile.value
  const f = folders.value.find((x) => x.id === importFolder.value)
  if (!file || !f) return
  pendingFile.value = null
  await openImport(file, { id: f.id, name: f.name })
}

async function openImport(file: BlueprintFile, folder: { id: number; name: string }) {
  startImport(groupId.value, file, folder)
  await router.push({ name: 'blueprintImport', params: { groupId: groupId.value } })
}

function outcomeText(o: ImportOutcome): string {
  if (o.aborted === 'folder_gone') return t('blueprintImport.outcome.folderGone', { n: o.created })
  return o.created ? t('blueprintImport.outcome.created') : t('blueprintImport.outcome.none')
}

let timer: ReturnType<typeof setInterval> | undefined
onMounted(() => (timer = setInterval(() => (now.value = Date.now()), 60_000)))
onBeforeUnmount(() => { clearInterval(timer); })

const failures = ref<ActionFailureItem[]>([])
const canViewActions = computed(() => actions.value.includes('group.actions.view'))

async function loadFailures() {
  if (!canViewActions.value) {
    failures.value = []
    return
  }
  try {
    failures.value = unwrap(await listActionFailures({ path: { group_id: groupId.value } })).items ?? []
  } catch {
    failures.value = []
  }
}

function failureParts(f: ActionFailureItem) {
   
  const source = f.source === 'group_setting' ? t('actionLogs.failureSetting') : t('actionLogs.failureBlueprint', { name: f.blueprint_name || t('actionLogs.deletedBlueprint') })
  const right = te(`actionLogs.right.${f.reason}`) ? t(`actionLogs.right.${f.reason}`) : te(`failure.reason.${f.reason}`) ? t(`failure.reason.${f.reason}`) : f.reason
  return { source, right, n: String(f.count), time: dayTime(f.last_at) }
}

const quotaFailures = ref<QuotaFailureItem[]>([])

async function loadQuotaFailures() {
  try {
    quotaFailures.value = unwrap(await listQuotaFailures({ path: { group_id: groupId.value } })).items ?? []
  } catch {
    quotaFailures.value = []
  }
}

const busyFailures = ref<GroupKvBusyFailure[]>([])

async function loadBusyFailures() {
  if (!actions.value.includes('group.blueprints.view')) {
    busyFailures.value = []
    return
  }
  try {
    busyFailures.value = unwrap(await listGroupKvBusyFailures({ path: { group_id: groupId.value } })).items ?? []
  } catch {
    busyFailures.value = []
  }
}

const failedTraces = ref<Map<number, number>>(new Map())

async function loadFailedTraces() {
  try {
    const items = unwrap(await listFailedTraces({ path: { group_id: groupId.value } })).items ?? []
    failedTraces.value = new Map(items.map((i) => [i.blueprint_id, i.count]))
  } catch {
    failedTraces.value = new Map()
  }
}

const tracesLink = (id: number) => ({ path: `/groups/${groupId.value}/blueprints/${id}`, query: { traces: '1' } })

const ago = (iso: string) => relativeTime(iso, locale.value, now.value)

watch(
  groupId,
  () => {
    outcome.value = takeOutcome(groupId.value)
    void load()
    void loadFailures()
    void loadQuotaFailures()
    void loadBusyFailures()
    void loadFailedTraces()
  },
  { immediate: true },
)
</script>

<template>
  <PageHead
    index="04"
    :section="group.title || t('groupTerms.untitled')"
    :title="t('blueprints.title')"
  >
    {{ t('blueprints.desc') }}
    <template
      v-if="layout"
      #actions
    >
      <span class="head-actions">
        <span
          class="quota"
          :class="{ full: atLimit }"
          data-testid="quota"
        >
          <span class="mono">{{ t('blueprints.quota', { n: count, limit }) }}</span>
          <span
            v-if="layout.blueprint_limit_custom"
            class="badge compact tone-accent"
            data-testid="quota-custom"
          >{{ t('blueprints.limitCustom') }}</span>
        </span>
        <NButton
          v-if="canGc"
          class="rg-subtle"
          :loading="busy === 'gc'"
          data-testid="gc"
          @click="startGc"
        >
          <AppIcon
            name="sweep"
            :size="14"
          />{{ t('blueprints.gc') }}
        </NButton>
        <template v-if="canManage">
          <input
            ref="importInput"
            type="file"
            accept=".json,application/json"
            class="sr-only"
            tabindex="-1"
            aria-hidden="true"
            data-testid="import-file"
            @change="onImportFile"
          >
          <NButton
            class="rg-subtle"
            :loading="importing"
            :disabled="importing"
            data-testid="import"
            @click="chooseImportFile"
          >
            <AppIcon
              v-if="!importing"
              name="upload"
              :size="14"
            />{{ t('blueprints.import') }}
          </NButton>
        </template>
        <NButton
          v-if="canManage"
          class="rg-subtle"
          :disabled="folderAtLimit"
          :title="folderAtLimit ? t('blueprints.folderReason.limit_reached', { limit: layout.folder_limit }) : undefined"
          data-testid="create-folder"
          @click="openFolderCreate"
        >
          <AppIcon
            name="folder"
            :size="14"
          />{{ t('blueprints.folderCreate') }}
        </NButton>
        <NButton
          v-if="canManage"
          type="primary"
          :disabled="atLimit"
          data-testid="create"
          @click="openCreate"
        >
          <AppIcon
            name="plus"
            :size="14"
          />{{ t('blueprints.create') }}
        </NButton>
      </span>
    </template>
  </PageHead>

  <section
    v-if="loadError === 404 || loadError === 403"
    class="rg-state"
    data-testid="blueprints-not-found"
  >
    <AppIcon
      name="search"
      :size="22"
    />
    <h2>{{ t('common.notFound') }}</h2>
    <p>{{ t('group.notFoundDesc') }}</p>
  </section>

  <section
    v-else-if="loadError !== null"
    class="rg-state tone-red"
    role="alert"
    data-testid="blueprints-load-error"
  >
    <AppIcon
      name="warn"
      :size="22"
    />
    <h2>{{ loadError === 503 ? t('common.unavailable') : t('blueprints.loadFailed') }}</h2>
    <NButton
      size="small"
      :loading="loading"
      @click="load"
    >
      {{ t('common.retry') }}
    </NButton>
  </section>

  <section
    v-else-if="!layout"
    class="rg-state"
    :aria-busy="true"
  >
    <NSpin size="small" />
  </section>

  <template v-else>
    <div
      v-if="failures.length || quotaFailures.length || busyFailures.length"
      class="failure-notices"
      data-testid="failure-notices"
    >
      <div
        v-for="(f, i) in failures"
        :key="`${f.source}-${f.blueprint_id}-${f.reason}`"
        class="rg-notice tone-warning"
        role="status"
        :data-testid="`failure-notice-${i}`"
      >
        <AppIcon
          name="warn"
          :size="16"
        />
        <Translation
          keypath="actionLogs.failureNotice"
          tag="span"
          scope="global"
        >
          <template #source>
            {{ failureParts(f).source }}
          </template>
          <template #right>
            {{ failureParts(f).right }}
          </template>
          <template #n>
            {{ failureParts(f).n }}
          </template>
          <template #time>
            <time
              class="mono"
              :datetime="f.last_at"
              :title="dateTime(f.last_at)"
            >{{ failureParts(f).time }}</time>
          </template>
        </Translation>
        <RouterLink
          :to="{ path: `/groups/${groupId}/action-logs`, query: { result: 'failed' } }"
          class="rg-link failure-link"
          data-testid="failure-link"
        >
          {{ t('actionLogs.failureLink') }}<AppIcon
            name="arrow"
            :size="13"
          />
        </RouterLink>
      </div>
      <div
        v-for="(f, i) in quotaFailures"
        :key="`quota-${f.blueprint_id}`"
        class="rg-notice tone-warning"
        role="status"
        :data-testid="`quota-failure-${i}`"
      >
        <AppIcon
          name="warn"
          :size="16"
        />
        <Translation
          keypath="blueprints.quotaFailure"
          tag="span"
          scope="global"
        >
          <template #blueprint>
            {{ f.blueprint_name }}
          </template>
          <template #node>
            {{ f.node_name || f.node_id }}
          </template>
          <template #upstream>
            {{ f.llm_upstream.name }}
          </template>
          <template #time>
            <time
              :datetime="f.at"
              :title="dateTime(f.at)"
            >{{ ago(f.at) }}</time>
          </template>
          <template #reset>
            <time
              :datetime="f.reset_at"
              :title="dateTime(f.reset_at)"
            >{{ ago(f.reset_at) }}</time>
          </template>
        </Translation>
      </div>
      <div
        v-for="(f, i) in busyFailures"
        :key="`kv-busy-${f.blueprint_id}-${f.node_id}`"
        class="rg-notice tone-warning"
        role="status"
        :data-testid="`kv-busy-failure-${i}`"
      >
        <AppIcon
          name="warn"
          :size="16"
        />
        <Translation
          keypath="blueprints.kvBusyFailure"
          tag="span"
          scope="global"
        >
          <template #blueprint>
            <RouterLink
              :to="`/groups/${groupId}/blueprints/${f.blueprint_id}`"
              class="rg-link rg-link-inline"
              data-testid="kv-busy-blueprint"
            >{{ f.blueprint_name }}</RouterLink>
          </template>
          <template #node>
            {{ f.node_name || f.node_id }}
          </template>
          <template #time>
            <time
              :datetime="f.at"
              :title="dateTime(f.at)"
            >{{ ago(f.at) }}</time>
          </template>
        </Translation>
      </div>
    </div>
    <div
      v-if="!canManage"
      class="rg-notice"
      role="status"
      data-testid="readonly-notice"
    >
      <AppIcon
        name="lock"
        :size="16"
      /><span>{{ t('blueprints.readonly') }}</span>
    </div>
    <div
      v-if="canManage && overLimit"
      class="rg-notice tone-warning"
      role="status"
      data-testid="over-limit"
    >
      <AppIcon
        name="warn"
        :size="16"
      /><span>{{ t('blueprints.overLimit', { limit }) }}</span>
    </div>
    <div
      v-else-if="canManage && atLimit"
      class="rg-notice"
      role="status"
      data-testid="at-limit"
    >
      <AppIcon
        name="box"
        :size="16"
      /><span>{{ t('blueprints.atLimit', { limit }) }}</span>
    </div>
    <div
      v-if="outcome"
      class="rg-notice"
      :class="outcome.aborted || !outcome.created ? 'tone-warning' : 'tone-accent'"
      role="status"
      data-testid="import-outcome"
    >
      <AppIcon
        :name="outcome.aborted || !outcome.created ? 'warn' : 'check'"
        :size="16"
      /><span>{{ outcomeText(outcome) }}</span>
    </div>
    <div
      v-if="notice"
      ref="noticeBox"
      class="rg-notice"
      :class="notice.tone"
      role="alert"
      data-testid="blueprints-notice"
    >
      <AppIcon
        name="warn"
        :size="16"
      /><span>{{ notice.text }}</span>
      <NButton
        size="tiny"
        quaternary
        class="notice-close"
        :aria-label="t('common.close')"
        data-testid="blueprints-notice-close"
        @click="notice = null"
      >
        <AppIcon
          name="cross"
          :size="12"
        />
      </NButton>
    </div>
    <p
      class="sr-only"
      aria-live="polite"
      data-testid="announce"
    >
      {{ announce }}
    </p>
    <p
      v-if="canManage && (total > 0 || folders.length > 1)"
      class="drag-hint muted"
    >
      <AppIcon
        name="grip"
        :size="13"
      />{{ t('blueprints.dragHint') }}
    </p>

    <section
      v-if="total === 0 && folders.length <= 1"
      class="rg-state"
      data-testid="blueprints-empty"
    >
      <AppIcon
        name="blueprint"
        :size="22"
      />
      <h2>{{ t('blueprints.empty') }}</h2>
      <p>{{ t('blueprints.emptyHint') }}</p>
      <NButton
        v-if="canManage"
        type="primary"
        :disabled="atLimit"
        data-testid="empty-create"
        @click="openCreate"
      >
        <AppIcon
          name="plus"
          :size="14"
        />{{ t('blueprints.create') }}
      </NButton>
    </section>

    <section
      v-for="(f, fi) in folders"
      v-show="total > 0 || folders.length > 1"
      :key="f.id"
      class="rg-panel folder"
      :class="[{ off: !f.enabled, dragging: drag?.kind === 'folder' && drag.id === f.id, imported: outcome?.folderId === f.id }, folderDrop(fi)]"
      :data-testid="`folder-${f.id}`"
      @dragover="overFolder($event, f, fi)"
      @drop="drop"
    >
      <div class="rg-panel-head">
        <div class="folder-title">
          <span
            v-if="canManage"
            class="grip"
            :draggable="canMove"
            :title="t('blueprints.dragFolder')"
            :data-testid="`folder-grip-${f.id}`"
            @dragstart="startDrag($event, { kind: 'folder', id: f.id })"
            @dragend="endDrag"
          >
            <AppIcon
              name="grip"
              :size="15"
            />
          </span>
          <span class="folder-index mono">{{ String(fi + 1).padStart(2, '0') }}</span>
          <form
            v-if="renaming === f.id"
            class="rename"
            :data-testid="`rename-${f.id}`"
            @submit.prevent="submitRename(f)"
          >
            <input
              v-model="renameValue"
              class="rg-input"
              maxlength="32"
              :aria-label="t('blueprints.folderName')"
              :aria-invalid="!!renameError"
              :data-testid="`rename-input-${f.id}`"
              @keydown.esc="renaming = null"
            >
            <NButton
              size="small"
              type="primary"
              attr-type="submit"
              :loading="busy === `folder:${f.id}`"
              :disabled="!renameValue"
            >
              {{ t('common.confirm') }}
            </NButton>
            <NButton
              size="small"
              class="rg-subtle"
              @click="renaming = null"
            >
              {{ t('common.cancel') }}
            </NButton>
            <span
              v-if="renameError"
              class="error"
              role="alert"
              :data-testid="`rename-error-${f.id}`"
            >{{ renameError }}</span>
          </form>
          <h2
            v-else
            class="rg-panel-title"
          >
            <span class="folder-name">{{ f.name }}</span>
            <span
              v-if="f.is_default"
              class="badge compact tone-accent"
            >{{ t('blueprints.folderDefault') }}</span>
            <span
              v-if="!f.enabled"
              class="badge compact"
            >{{ t('blueprints.folderDisabled') }}</span>
          </h2>
        </div>
        <div class="folder-tools">
          <span class="muted mono meta">{{ t('blueprints.count', { n: f.blueprints?.length ?? 0 }) }}</span>
          <label class="folder-switch">
            <input
              type="checkbox"
              role="switch"
              class="rg-switch"
              :checked="f.enabled"
              :disabled="!canManage || busy === `folder:${f.id}`"
              :aria-label="t('blueprints.folderToggle', { name: f.name })"
              :data-testid="`folder-toggle-${f.id}`"
              @change="toggleFolder($event, f)"
            >
          </label>
          <NDropdown
            trigger="click"
            :options="folderMenu(f, fi)"
            @select="(k: string) => onFolderMenu(f, fi, k)"
          >
            <NButton
              size="small"
              quaternary
              class="menu-btn"
              :aria-label="t('blueprints.folderMenu', { name: f.name })"
              :data-testid="`folder-menu-${f.id}`"
            >
              <AppIcon
                name="more"
                :size="15"
              />
            </NButton>
          </NDropdown>
        </div>
      </div>
      <div class="rg-table-wrap">
        <table class="rg-table">
          <thead>
            <tr>
              <th
                v-if="canManage"
                scope="col"
                class="grip-col"
              >
                <span class="sr-only">{{ t('blueprints.order') }}</span>
              </th>
              <th scope="col">
                {{ t('blueprints.name') }}
              </th>
              <th scope="col">
                {{ t('blueprints.event') }}
              </th>
              <th scope="col">
                {{ t('blueprints.enabled') }}
              </th>
              <th scope="col">
                {{ t('blueprints.debug') }}
              </th>
              <th scope="col">
                {{ t('blueprints.onFailure') }}
              </th>
              <th scope="col">
                {{ t('blueprints.version') }}
              </th>
              <th scope="col">
                {{ t('blueprints.updated') }}
              </th>
              <th
                scope="col"
                class="end"
              >
                <span class="sr-only">{{ t('llmUpstreams.actions') }}</span>
              </th>
            </tr>
          </thead>
          <tbody>
            <tr
              v-for="(b, i) in f.blueprints ?? []"
              :key="b.id"
              :class="['rg-row-link', { off: !b.enabled, busy: busy === `delete:${b.id}`, dragging: drag?.kind === 'blueprint' && drag.id === b.id }, rowDrop(f, i)]"
              :draggable="canMove"
              :data-testid="`blueprint-${b.id}`"
              @click="openRow($event, `/groups/${groupId}/blueprints/${b.id}`)"
              @dragstart="startDrag($event, { kind: 'blueprint', id: b.id })"
              @dragend="endDrag"
              @dragover="overRow($event, f, i)"
              @drop="drop"
            >
              <td
                v-if="canManage"
                class="grip-col"
                aria-hidden="true"
                @click.stop
              >
                <span class="grip"><AppIcon
                  name="grip"
                  :size="14"
                /></span>
              </td>
              <td class="lead">
                <RouterLink
                  :to="`/groups/${groupId}/blueprints/${b.id}`"
                  class="title bp-link"
                  draggable="false"
                  :aria-describedby="b.description ? `bp-desc-${b.id}` : undefined"
                  :data-testid="`open-${b.id}`"
                >{{ b.name }}</RouterLink>
                <RouterLink
                  v-if="failedTraces.get(b.id)"
                  :to="tracesLink(b.id)"
                  class="badge compact tone-red mono bp-failed"
                  draggable="false"
                  :title="t('blueprints.failedTracesHint', { n: failedTraces.get(b.id) })"
                  :aria-label="t('blueprints.failedTracesHint', { n: failedTraces.get(b.id) })"
                  :data-testid="`failed-traces-${b.id}`"
                >
                  <AppIcon
                    name="warn"
                    :size="11"
                  />{{ failedTraces.get(b.id) }}
                </RouterLink>
                <small
                  v-if="b.description"
                  :id="`bp-desc-${b.id}`"
                  class="bp-summary"
                  :title="b.description"
                  :data-testid="`description-${b.id}`"
                >{{ b.description }}</small>
              </td>
              <td :data-label="t('blueprints.event')">
                <span class="badge">{{ t(`blueprintTerms.event.${b.event}`) }}</span>
              </td>
              <td :data-label="t('blueprints.enabled')">
                <input
                  type="checkbox"
                  role="switch"
                  class="rg-switch"
                  :checked="b.enabled"
                  :disabled="!canManage || busy === `enabled:${b.id}` || busy === `delete:${b.id}`"
                  :aria-label="t('blueprints.toggle', { name: b.name })"
                  :data-testid="`toggle-${b.id}`"
                  @change="toggleBlueprint($event, b)"
                >
              </td>
              <td :data-label="t('blueprints.debug')">
                <span
                  v-if="debugLeft(b)"
                  class="badge tone-warning mono"
                  :data-testid="`debug-${b.id}`"
                >{{ t('blueprints.debugOn', { time: debugLeft(b) }) }}</span>
                <span
                  v-else
                  class="muted"
                  :data-testid="`debug-${b.id}`"
                >{{ t('blueprints.debugOff') }}</span>
              </td>
              <td :data-label="t('blueprints.onFailure')">
                <span :data-testid="`on-failure-${b.id}`">{{ t(`blueprintTerms.onFailure.${b.on_failure}`) }}</span>
              </td>
              <td
                class="mono"
                :data-label="t('blueprints.version')"
              >
                v{{ b.current_version }}
              </td>
              <td
                class="mono"
                :data-label="t('blueprints.updated')"
              >
                {{ dateTime(b.updated_at) }}
              </td>
              <td class="end">
                <span class="rg-actions">
                  <NButton
                    size="small"
                    class="rg-subtle"
                    :aria-label="t('blueprints.openTracesFor', { name: b.name })"
                    :data-testid="`traces-${b.id}`"
                    @click="router.push(tracesLink(b.id))"
                  >
                    <AppIcon
                      name="lines"
                      :size="14"
                    />{{ t('blueprints.openTraces') }}
                  </NButton>
                  <NDropdown
                    v-if="canManage"
                    trigger="click"
                    :options="blueprintMenu(f, i)"
                    :disabled="!canMove || busy === `delete:${b.id}`"
                    @select="(k: string) => onBlueprintMenu(f, b, i, k)"
                  >
                    <NButton
                      size="small"
                      quaternary
                      class="menu-btn"
                      :aria-label="t('blueprints.blueprintMenu', { name: b.name })"
                      :data-testid="`menu-${b.id}`"
                    >
                      <AppIcon
                        name="more"
                        :size="15"
                      />
                    </NButton>
                  </NDropdown>
                  <NButton
                    v-if="canManage"
                    size="small"
                    class="rg-danger"
                    :disabled="busy === `delete:${b.id}`"
                    :data-testid="`delete-${b.id}`"
                    @click="askDelete(b)"
                  >
                    {{ t('blueprints.delete') }}
                  </NButton>
                </span>
              </td>
            </tr>
            <tr
              v-if="!f.blueprints?.length"
              class="placeholder"
              :class="{ 'drop-into': over?.kind === 'blueprint' && over.folder === f.id }"
            >
              <td :colspan="canManage ? 9 : 8">
                {{ drag?.kind === 'blueprint' ? t('blueprints.dropHere') : t('blueprints.folderEmpty') }}
              </td>
            </tr>
          </tbody>
        </table>
      </div>
    </section>
  </template>

  <DialogShell
    v-model:show="creating"
    :title="t('blueprints.createTitle')"
    :busy="submitting"
    :dirty="!!newName"
    testid="create-dialog"
  >
    <template #desc>
      {{ t('blueprints.createDesc') }}
    </template>
    <form
      id="create-form"
      class="dialog-form"
      data-testid="create-form"
      @submit.prevent="submitCreate"
    >
      <div
        v-if="createError && createError.summary !== createError.name"
        class="rg-notice tone-red"
        role="alert"
        data-testid="create-error"
      >
        <AppIcon
          name="warn"
          :size="16"
        /><span>{{ createError.summary }}</span>
      </div>
      <label class="rg-field">
        <span class="label">{{ t('blueprints.name') }}</span>
        <input
          v-model="newName"
          class="rg-input"
          maxlength="32"
          autocomplete="off"
          data-autofocus
          :aria-invalid="!!createError?.name"
          :aria-describedby="createError?.name ? 'create-name-error' : undefined"
          data-testid="create-name"
        >
        <span
          v-if="createError?.name"
          id="create-name-error"
          class="error"
          role="alert"
          data-testid="create-name-error"
        >{{ createError.name }}</span>
        <span
          v-else
          class="hint"
        >{{ t('blueprints.nameHint') }}</span>
      </label>
      <fieldset class="rg-field events">
        <legend class="label">
          {{ t('blueprints.event') }}
        </legend>
        <SegControl
          v-model="newEvent"
          :options="eventOptions"
          :aria-label="t('blueprints.event')"
        />
        <span
          v-if="createError?.event"
          class="error"
        >{{ createError.event }}</span>
        <span
          v-else
          class="hint"
        >{{ t('blueprints.eventHint') }}</span>
      </fieldset>
    </form>
    <template #footer>
      <NButton
        class="rg-subtle"
        :disabled="submitting"
        @click="creating = false"
      >
        {{ t('common.cancel') }}
      </NButton>
      <NButton
        attr-type="submit"
        form="create-form"
        type="primary"
        :loading="submitting"
        :disabled="submitting || !newName"
        data-testid="create-submit"
      >
        {{ t('blueprints.create') }}
      </NButton>
    </template>
  </DialogShell>

  <DialogShell
    :show="!!pendingFile"
    :title="t('blueprintImport.pickFolder')"
    testid="import-folder-dialog"
    @update:show="(v: boolean) => !v && (pendingFile = null)"
  >
    <template #desc>
      {{ t('blueprintImport.pickFolderDesc', { name: pendingFile?.blueprints?.[0]?.name ?? '' }) }}
    </template>
    <form
      id="import-folder-form"
      class="dialog-form"
      data-testid="import-folder-form"
      @submit.prevent="confirmImportFolder"
    >
      <fieldset class="import-folders">
        <legend class="sr-only">
          {{ t('blueprintImport.pickFolder') }}
        </legend>
        <label
          v-for="f in folders"
          :key="f.id"
          class="import-folder"
          :class="{ on: importFolder === f.id }"
        >
          <input
            v-model="importFolder"
            type="radio"
            name="import-folder"
            :value="f.id"
            :data-autofocus="importFolder === f.id || undefined"
            :data-testid="`import-folder-${f.id}`"
          >
          <span class="import-folder-name">{{ f.name }}</span>
          <span
            v-if="f.is_default"
            class="badge compact tone-accent"
          >{{ t('blueprints.folderDefault') }}</span>
          <span class="muted mono meta">{{ t('blueprints.count', { n: f.blueprints?.length ?? 0 }) }}</span>
        </label>
      </fieldset>
    </form>
    <template #footer>
      <NButton
        class="rg-subtle"
        @click="pendingFile = null"
      >
        {{ t('common.cancel') }}
      </NButton>
      <NButton
        attr-type="submit"
        form="import-folder-form"
        type="primary"
        :disabled="importFolder === null"
        data-testid="import-folder-submit"
      >
        {{ t('blueprintImport.start') }}
      </NButton>
    </template>
  </DialogShell>

  <DialogShell
    v-model:show="folderCreating"
    :title="t('blueprints.folderCreate')"
    :busy="submitting"
    :dirty="!!folderName"
    testid="folder-dialog"
  >
    <template #desc>
      {{ t('blueprints.folderCreateDesc', { n: layout?.folder_count ?? 0, limit: layout?.folder_limit ?? 0 }) }}
    </template>
    <form
      id="folder-form"
      class="dialog-form"
      data-testid="folder-form"
      @submit.prevent="submitFolder"
    >
      <div
        v-if="folderError && folderError.summary !== folderError.name"
        class="rg-notice tone-red"
        role="alert"
        data-testid="folder-error"
      >
        <AppIcon
          name="warn"
          :size="16"
        /><span>{{ folderError.summary }}</span>
      </div>
      <label class="rg-field">
        <span class="label">{{ t('blueprints.folderName') }}</span>
        <input
          v-model="folderName"
          class="rg-input"
          maxlength="32"
          autocomplete="off"
          data-autofocus
          :aria-invalid="!!folderError?.name"
          :aria-describedby="folderError?.name ? 'folder-name-error' : undefined"
          data-testid="folder-name"
        >
        <span
          v-if="folderError?.name"
          id="folder-name-error"
          class="error"
          role="alert"
          data-testid="folder-name-error"
        >{{ folderError.name }}</span>
        <span
          v-else
          class="hint"
        >{{ t('blueprints.folderNameHint') }}</span>
      </label>
    </form>
    <template #footer>
      <NButton
        class="rg-subtle"
        :disabled="submitting"
        @click="folderCreating = false"
      >
        {{ t('common.cancel') }}
      </NButton>
      <NButton
        attr-type="submit"
        form="folder-form"
        type="primary"
        :loading="submitting"
        :disabled="submitting || !folderName"
        data-testid="folder-submit"
      >
        {{ t('blueprints.folderCreate') }}
      </NButton>
    </template>
  </DialogShell>
</template>

<style scoped>
.failure-notices {
  display: contents;
}
.failure-link {
  flex: none;
  margin-left: auto;
}
.head-actions {
  display: flex;
  flex-wrap: wrap;
  align-items: center;
  justify-content: flex-end;
  gap: 8px;
}
.quota {
  display: inline-flex;
  align-items: center;
  gap: 6px;
  margin-right: 4px;
  color: var(--muted);
  font-size: 12px;
}
.quota.full .mono {
  color: var(--warning);
  font-weight: 650;
}
.drag-hint {
  display: flex;
  align-items: center;
  gap: 6px;
  margin: -6px 0 11px;
  font-size: 11px;
}
.meta {
  font-size: 11px;
}
.folder {
  position: relative;
  transition: opacity 0.16s;
}
.folder.dragging {
  opacity: 0.5;
}
.folder.imported {
  border-color: color-mix(in srgb, var(--accent) 60%, var(--edge));
  box-shadow: 0 0 0 2px color-mix(in srgb, var(--accent) 22%, transparent);
}
.import-folders {
  display: grid;
  gap: 4px;
  max-height: 260px;
  margin: 0;
  padding: 0;
  overflow-y: auto;
  border: 0;
}
.import-folder {
  display: flex;
  align-items: center;
  gap: 8px;
  min-height: 36px;
  padding: 6px 10px;
  border: 1px solid var(--edge);
  border-radius: 6px;
  background: var(--bg);
  cursor: pointer;
  transition: border-color 0.16s, background 0.16s;
}
.import-folder:hover {
  border-color: var(--edge-strong);
}
.import-folder.on {
  border-color: var(--accent);
  background: color-mix(in srgb, var(--accent-soft) 58%, var(--surface));
}
.import-folder input {
  accent-color: var(--fill);
}
.import-folder-name {
  flex: 1;
  min-width: 0;
  overflow: hidden;
  color: var(--ink);
  font-size: 12px;
  font-weight: 550;
  text-overflow: ellipsis;
  white-space: nowrap;
}
.folder.drop-above::before,
.folder.drop-below::after {
  content: '';
  position: absolute;
  z-index: 2;
  left: 0;
  right: 0;
  width: auto;
  height: 3px;
  border: 0;
  border-radius: 2px;
  background: var(--accent);
}
.folder.drop-above::before {
  top: -9px;
}
.folder.drop-below::after {
  bottom: -9px;
}
.folder-title {
  display: flex;
  flex: 1;
  align-items: center;
  gap: 8px;
  min-width: 0;
}
.folder-name {
  overflow-wrap: anywhere;
}
.folder-index {
  color: var(--accent);
  font-size: 11px;
}
.folder.off .rg-panel-title {
  color: var(--muted);
}
.folder-tools {
  display: flex;
  align-items: center;
  gap: 10px;
}
.folder-switch {
  display: inline-flex;
}
.rename {
  display: flex;
  flex-wrap: wrap;
  align-items: center;
  gap: 6px;
  min-width: 0;
}
.rename .rg-input {
  width: 200px;
}
.rename .error {
  flex-basis: 100%;
  color: var(--red);
  font-size: 11px;
}
.grip {
  display: inline-grid;
  place-items: center;
  width: 20px;
  height: 24px;
  border-radius: 4px;
  color: var(--muted);
  cursor: grab;
}
.grip:hover {
  background: var(--hover);
  color: var(--ink);
}
.grip-col {
  width: 34px;
  padding-right: 0 !important;
}
.rg-table tr.busy td {
  opacity: 0.55;
}
.notice-close {
  flex: none;
  margin-left: auto;
}
.rg-table tr.dragging td {
  opacity: 0.45;
}
.rg-table tr.drop-above td {
  box-shadow: inset 0 3px 0 var(--accent);
}
.rg-table tr.drop-below td {
  box-shadow: inset 0 -3px 0 var(--accent);
}
.rg-table .placeholder.drop-into td {
  background: var(--accent-soft);
  color: var(--accent);
  outline: 2px dashed var(--accent);
  outline-offset: -6px;
}
.menu-btn {
  width: 28px;
  padding: 0;
}
.rg-table tr.off td {
  color: var(--muted);
}
.bp-link {
  color: var(--ink);
}
.bp-link:hover {
  color: var(--accent);
}
.rg-table .bp-failed {
  margin-left: 7px;
  vertical-align: 1px;
  gap: 3px;
}
.rg-table .bp-failed:hover {
  background: color-mix(in srgb, var(--tone) 18%, var(--surface));
}
.rg-table td small.bp-summary {
  max-width: 220px;
  overflow: hidden;
  color: var(--soft);
  text-overflow: ellipsis;
  white-space: nowrap;
}
.rg-table tr:has(:focus-visible) small.bp-summary {
  white-space: normal;
  overflow-wrap: anywhere;
}
.dialog-form {
  display: grid;
  gap: 15px;
}
.dialog-form .rg-notice {
  margin: 0;
}
.events {
  margin: 0;
  padding: 0;
  border: 0;
}
.events :deep(.rg-seg) {
  justify-self: start;
}
@media (max-width: 650px) {
  .head-actions {
    justify-content: flex-start;
  }
  .grip-col {
    display: none !important;
  }
  .rename .rg-input {
    width: 100%;
  }
  .rg-table td small.bp-summary {
    max-width: 100%;
  }
}
@media (prefers-reduced-motion: reduce) {
  .folder {
    transition: none;
  }
}
</style>

<style>
.folder-delete-list {
  max-height: 172px;
  margin: 6px 0 0;
  padding: 3px 0;
  overflow-y: auto;
  overscroll-behavior: contain;
  border: 1px solid color-mix(in srgb, var(--red) 30%, var(--edge));
  border-radius: 5px;
  background: color-mix(in srgb, var(--red) 5%, var(--side));
  list-style: none;
}
.folder-delete-list li {
  display: flex;
  align-items: center;
  gap: 7px;
  min-height: 26px;
  padding: 3px 9px;
  color: var(--ink);
  font-size: 12px;
  overflow-wrap: anywhere;
}
.folder-delete-list li::before {
  flex: none;
  width: 5px;
  height: 5px;
  border-radius: 50%;
  background: var(--red);
  content: '';
}
.folder-delete-list li + li {
  border-top: 1px solid color-mix(in srgb, var(--edge) 70%, transparent);
}
</style>
