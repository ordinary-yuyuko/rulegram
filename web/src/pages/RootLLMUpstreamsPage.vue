<script setup lang="ts">
import { computed, h, onMounted, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import { NButton, NSpin, useDialog, useMessage } from 'naive-ui'
import { deleteLlmUpstream, deleteLlmUpstreamTemplate, listLlmUpstreamTemplates, listLlmUpstreams, updateLlmUpstream, updateLlmUpstreamTemplate } from '../api/gen/sdk.gen'
import type { LlmUpstreamTemplate, PlatformLlmUpstream, PlatformLlmUpstreamDetail } from '../api/gen/types.gen'
import { HttpError, REASON_HEADER, statusOf, unwrap } from '../api/result'
import { describeError, protocolKey } from '../llmUpstreams'
import AppIcon from '../components/AppIcon.vue'
import PageHead from '../components/PageHead.vue'
import LLMUpstreamLimit from '../components/llm-upstreams/LLMUpstreamLimit.vue'
import PlatformLLMUpstreamEditor from '../components/llm-upstreams/PlatformLLMUpstreamEditor.vue'
import ProgramIdentityPanel from '../components/llm-upstreams/ProgramIdentityPanel.vue'
import TemplateEditor from '../components/llm-upstreams/TemplateEditor.vue'

type Notice = { tone: 'tone-red' | 'tone-warning'; text: string }

const { t } = useI18n()
const dialog = useDialog()
const message = useMessage()

const llmUpstreams = ref<PlatformLlmUpstream[] | null>(null)
const llmUpstreamsError = ref<number | null>(null)
const llmUpstreamsLoading = ref(false)
const llmUpstreamsNotice = ref<Notice | null>(null)
const editingLLMUpstream = ref<number | 'new' | null>(null)

const templates = ref<LlmUpstreamTemplate[] | null>(null)
const templatesError = ref<number | null>(null)
const templatesLoading = ref(false)
const templatesNotice = ref<Notice | null>(null)
const editingTemplate = ref<number | 'new' | null>(null)

const limitNotFound = ref(false)
const busy = ref<string | null>(null)

const notFound = computed(() => llmUpstreamsError.value === 404 || templatesError.value === 404 || limitNotFound.value)
const editingTemplateObj = computed(() =>
  typeof editingTemplate.value === 'number' ? (templates.value?.find((x) => x.id === editingTemplate.value) ?? null) : null,
)

async function loadLLMUpstreams() {
  llmUpstreamsLoading.value = true
  try {
    llmUpstreams.value = unwrap(await listLlmUpstreams()).items ?? []
    llmUpstreamsError.value = null
  } catch (err) {
    llmUpstreamsError.value = statusOf(err)
  } finally {
    llmUpstreamsLoading.value = false
  }
}

async function loadTemplates() {
  templatesLoading.value = true
  try {
    templates.value = unwrap(await listLlmUpstreamTemplates()).items ?? []
    templatesError.value = null
  } catch (err) {
    templatesError.value = statusOf(err)
  } finally {
    templatesLoading.value = false
  }
}

function upsert<T extends { id: number }>(list: T[] | null, item: T): T[] {
  const rest = (list ?? []).filter((x) => x.id !== item.id)
  return [...rest, item].sort((a, b) => a.id - b.id)
}

function onLLMUpstreamSaved(d: PlatformLlmUpstreamDetail) {
  const { presets: _presets, ...item } = d
  llmUpstreams.value = upsert(llmUpstreams.value, item)
  editingLLMUpstream.value = d.id
}

function onTemplateSaved(tpl: LlmUpstreamTemplate) {
  templates.value = upsert(templates.value, tpl)
  editingTemplate.value = tpl.id
}

async function toggleLLMUpstream(c: PlatformLlmUpstream, enabled: boolean) {
  llmUpstreamsNotice.value = null
  busy.value = `llm-upstream:${c.id}`
  try {
    const d = unwrap(await updateLlmUpstream({ path: { llm_upstream_id: c.id }, body: { enabled } }))
    const { presets: _presets, ...item } = d
    llmUpstreams.value = upsert(llmUpstreams.value, item)
  } catch (err) {
    llmUpstreamsNotice.value = { tone: 'tone-red', text: describeError(t, err).summary }
    if (statusOf(err) === 404) void loadLLMUpstreams()
  } finally {
    busy.value = null
  }
}

async function toggleTemplate(tpl: LlmUpstreamTemplate, enabled: boolean) {
  templatesNotice.value = null
  busy.value = `template:${tpl.id}`
  try {
    templates.value = upsert(templates.value, unwrap(await updateLlmUpstreamTemplate({ path: { template_id: tpl.id }, body: { enabled } })))
  } catch (err) {
    templatesNotice.value = { tone: 'tone-red', text: describeError(t, err).summary }
    if (statusOf(err) === 404) void loadTemplates()
  } finally {
    busy.value = null
  }
}

function askDeleteLLMUpstream(c: PlatformLlmUpstream) {
  dialog.error({
    title: t('llmUpstreams.platformDeleteTitle'),
    content: () =>
      h('div', { class: 'dialog-body' }, [
        h('p', t('llmUpstreams.platformDeleteConfirm')),
        h('div', { class: 'dialog-target mono' }, `${c.name} · ${c.base_url}`),
      ]),
    positiveText: t('llmUpstreams.delete'),
    negativeText: t('common.cancel'),
    onPositiveClick: () => removeLLMUpstream(c),
  })
}

async function removeLLMUpstream(c: PlatformLlmUpstream) {
  llmUpstreamsNotice.value = null
  const { response } = await deleteLlmUpstream({ path: { llm_upstream_id: c.id } })
  if (response?.status === 204) {
    message.success(t('llmUpstreams.platformDeleted'))
    if (editingLLMUpstream.value === c.id) editingLLMUpstream.value = null
  } else {
    llmUpstreamsNotice.value = { tone: 'tone-red', text: describeError(t, new HttpError(response?.status ?? 0)).summary }
  }
  void loadLLMUpstreams()
}

function askDeleteTemplate(tpl: LlmUpstreamTemplate) {
  dialog.error({
    title: t('llmUpstreams.templateDeleteTitle'),
    content: () =>
      h('div', { class: 'dialog-body' }, [
        h('p', t('llmUpstreams.templateDeleteConfirm')),
        h('div', { class: 'dialog-target mono' }, `${tpl.name} · ${tpl.base_url}`),
      ]),
    positiveText: t('llmUpstreams.delete'),
    negativeText: t('common.cancel'),
    onPositiveClick: () => removeTemplate(tpl),
  })
}

async function removeTemplate(tpl: LlmUpstreamTemplate) {
  templatesNotice.value = null
  const { response } = await deleteLlmUpstreamTemplate({ path: { template_id: tpl.id } })
  if (response?.status === 204) {
    message.success(t('llmUpstreams.templateDeleted'))
    if (editingTemplate.value === tpl.id) editingTemplate.value = null
  } else {
    const reason = response?.headers.get(REASON_HEADER) ?? null
    templatesNotice.value = {
      tone: reason === 'template_in_use' ? 'tone-warning' : 'tone-red',
      text: describeError(t, new HttpError(response?.status ?? 0, reason)).summary,
    }
  }
  void loadTemplates()
}

function keyLabel(c: PlatformLlmUpstream) {
  if (!c.has_key) return t('llmUpstreams.noKey')
  return c.key_last4 ? `••••${c.key_last4}` : '••••••••'
}

onMounted(() => {
  void loadLLMUpstreams()
  void loadTemplates()
})
</script>

<template>
  <PageHead index="07" :section="t('nav.root')" :title="t('llmUpstreams.title')">
    {{ t('llmUpstreams.desc') }}
  </PageHead>

  <section v-if="notFound" class="rg-state" data-testid="not-found">
    <AppIcon name="search" :size="22" />
    <h2>{{ t('common.notFound') }}</h2>
    <p>{{ t('llmUpstreams.notFoundDesc') }}</p>
  </section>

  <template v-else>
    <section class="rg-panel" data-testid="llm-upstreams-panel" :aria-busy="llmUpstreamsLoading">
      <div class="rg-panel-head">
        <div>
          <h2 class="rg-panel-title"><AppIcon name="plug" :size="16" />{{ t('llmUpstreams.platformTitle') }}</h2>
          <p class="rg-panel-desc">{{ t('llmUpstreams.platformDesc') }}</p>
        </div>
        <NButton type="primary" :disabled="editingLLMUpstream === 'new'" data-testid="llm-upstream-add" @click="editingLLMUpstream = 'new'">
          <template #icon><AppIcon name="plus" :size="14" /></template>
          {{ t('llmUpstreams.addPlatform') }}
        </NButton>
      </div>
      <div v-if="llmUpstreamsNotice" class="rg-notice" :class="llmUpstreamsNotice.tone" role="alert" data-testid="llm-upstreams-notice">
        <AppIcon name="warn" :size="16" /><span>{{ llmUpstreamsNotice.text }}</span>
      </div>
      <div v-if="llmUpstreamsError !== null" class="rg-notice tone-red" role="alert" data-testid="llm-upstreams-error">
        <AppIcon name="warn" :size="16" />
        <span>{{ llmUpstreamsError === 503 ? t('common.unavailable') : t('common.loadFailed') }}</span>
        <NButton size="small" :loading="llmUpstreamsLoading" @click="loadLLMUpstreams">{{ t('common.retry') }}</NButton>
      </div>
      <div class="rg-table-wrap">
        <table class="rg-table">
          <thead>
            <tr>
              <th scope="col">{{ t('llmUpstreams.name') }}</th>
              <th scope="col">{{ t('llmUpstreams.protocol') }}</th>
              <th scope="col">{{ t('llmUpstreams.enabled') }}</th>
              <th scope="col">{{ t('llmUpstreams.key') }}</th>
              <th scope="col">{{ t('llmUpstreams.presetCount') }}</th>
              <th scope="col" class="end"><span class="sr-only">{{ t('llmUpstreams.actions') }}</span></th>
            </tr>
          </thead>
          <tbody>
            <tr
              v-for="c in llmUpstreams ?? []"
              :key="c.id"
              :class="{ selected: editingLLMUpstream === c.id, off: !c.enabled }"
              :data-testid="`llm-upstream-${c.id}`"
            >
              <td class="lead">
                <span class="title">
                  {{ c.name }}
                  <span v-if="c.allow_images" class="badge compact tone-accent images-mark" :data-testid="`llm-upstream-images-${c.id}`">{{ t('llmUpstreams.imagesAllowed') }}</span>
                  <span
                    v-if="c.warnings?.includes('retries_exceed_task_timeout')"
                    class="badge compact tone-warning images-mark warn-mark"
                    :title="t('llmUpstreams.retry.exceeds')"
                    :data-testid="`llm-upstream-warn-${c.id}`"
                  >
                    <AppIcon name="warn" :size="10" />{{ t('llmUpstreams.retry.warnMark') }}
                  </span>
                </span>
                <small class="mono">{{ c.base_url }}</small>
              </td>
              <td :data-label="t('llmUpstreams.protocol')">
                <span class="badge proto">{{ t(`protocols.${protocolKey(c.protocol)}`) }}</span>
              </td>
              <td :data-label="t('llmUpstreams.enabled')">
                <input
                  type="checkbox"
                  role="switch"
                  class="rg-switch"
                  :checked="c.enabled"
                  :disabled="busy === `llm-upstream:${c.id}`"
                  :aria-label="t('llmUpstreams.toggle', { name: c.name })"
                  :data-testid="`llm-upstream-toggle-${c.id}`"
                  @change="toggleLLMUpstream(c, ($event.target as HTMLInputElement).checked)"
                />
              </td>
              <td :data-label="t('llmUpstreams.key')">
                <span v-if="c.has_key" class="badge" :data-testid="`llm-upstream-key-${c.id}`"><AppIcon name="key" :size="11" /><span class="mono">{{ keyLabel(c) }}</span></span>
                <span v-else class="badge tone-warning" :data-testid="`llm-upstream-key-${c.id}`">{{ keyLabel(c) }}</span>
              </td>
              <td class="mono" :data-label="t('llmUpstreams.presetCount')">{{ c.preset_count }}</td>
              <td class="end">
                <span class="rg-actions">
                  <NButton size="small" class="rg-subtle" :data-testid="`llm-upstream-edit-${c.id}`" @click="editingLLMUpstream = c.id">{{ t('llmUpstreams.edit') }}</NButton>
                  <NButton size="small" class="rg-danger" :data-testid="`llm-upstream-delete-${c.id}`" @click="askDeleteLLMUpstream(c)">{{ t('llmUpstreams.delete') }}</NButton>
                </span>
              </td>
            </tr>
            <tr v-if="llmUpstreams && llmUpstreams.length === 0" class="placeholder" data-testid="llm-upstreams-empty">
              <td colspan="6">{{ t('llmUpstreams.platformEmpty') }}</td>
            </tr>
            <tr v-else-if="!llmUpstreams && llmUpstreamsLoading" class="placeholder">
              <td colspan="6"><NSpin size="small" /></td>
            </tr>
          </tbody>
        </table>
      </div>
    </section>

    <PlatformLLMUpstreamEditor
      v-if="editingLLMUpstream !== null"
      :llm-upstream-id="editingLLMUpstream === 'new' ? null : editingLLMUpstream"
      @saved="onLLMUpstreamSaved"
      @close="editingLLMUpstream = null"
    />

    <section class="rg-panel" data-testid="templates-panel" :aria-busy="templatesLoading">
      <div class="rg-panel-head">
        <div>
          <h2 class="rg-panel-title"><AppIcon name="stack" :size="16" />{{ t('llmUpstreams.templatesTitle') }}</h2>
          <p class="rg-panel-desc">{{ t('llmUpstreams.templatesDesc') }}</p>
        </div>
        <NButton type="primary" :disabled="editingTemplate === 'new'" data-testid="template-add" @click="editingTemplate = 'new'">
          <template #icon><AppIcon name="plus" :size="14" /></template>
          {{ t('llmUpstreams.addTemplate') }}
        </NButton>
      </div>
      <div v-if="templatesNotice" class="rg-notice" :class="templatesNotice.tone" role="alert" data-testid="templates-notice">
        <AppIcon name="warn" :size="16" /><span>{{ templatesNotice.text }}</span>
      </div>
      <div v-if="templatesError !== null" class="rg-notice tone-red" role="alert" data-testid="templates-error">
        <AppIcon name="warn" :size="16" />
        <span>{{ templatesError === 503 ? t('common.unavailable') : t('common.loadFailed') }}</span>
        <NButton size="small" :loading="templatesLoading" @click="loadTemplates">{{ t('common.retry') }}</NButton>
      </div>
      <div class="rg-table-wrap">
        <table class="rg-table">
          <thead>
            <tr>
              <th scope="col">{{ t('llmUpstreams.name') }}</th>
              <th scope="col">{{ t('llmUpstreams.protocol') }}</th>
              <th scope="col">{{ t('llmUpstreams.baseUrl') }}</th>
              <th scope="col">{{ t('llmUpstreams.enabled') }}</th>
              <th scope="col">{{ t('llmUpstreams.groupCount') }}</th>
              <th scope="col" class="end"><span class="sr-only">{{ t('llmUpstreams.actions') }}</span></th>
            </tr>
          </thead>
          <tbody>
            <tr
              v-for="tpl in templates ?? []"
              :key="tpl.id"
              :class="{ selected: editingTemplate === tpl.id, off: !tpl.enabled }"
              :data-testid="`template-${tpl.id}`"
            >
              <td class="lead"><span class="title">{{ tpl.name }}</span></td>
              <td :data-label="t('llmUpstreams.protocol')">
                <span class="badge proto">{{ t(`protocols.${protocolKey(tpl.protocol)}`) }}</span>
              </td>
              <td class="mono url" :data-label="t('llmUpstreams.baseUrl')">{{ tpl.base_url }}</td>
              <td :data-label="t('llmUpstreams.enabled')">
                <input
                  type="checkbox"
                  role="switch"
                  class="rg-switch"
                  :checked="tpl.enabled"
                  :disabled="busy === `template:${tpl.id}`"
                  :aria-label="t('llmUpstreams.toggle', { name: tpl.name })"
                  :data-testid="`template-toggle-${tpl.id}`"
                  @change="toggleTemplate(tpl, ($event.target as HTMLInputElement).checked)"
                />
              </td>
              <td :data-label="t('llmUpstreams.groupCount')">
                <span class="mono">{{ tpl.group_count }}</span>
              </td>
              <td class="end">
                <span class="rg-actions">
                  <NButton size="small" class="rg-subtle" :data-testid="`template-edit-${tpl.id}`" @click="editingTemplate = tpl.id">{{ t('llmUpstreams.edit') }}</NButton>
                  <NButton size="small" class="rg-danger" :data-testid="`template-delete-${tpl.id}`" @click="askDeleteTemplate(tpl)">{{ t('llmUpstreams.delete') }}</NButton>
                </span>
              </td>
            </tr>
            <tr v-if="templates && templates.length === 0" class="placeholder" data-testid="templates-empty">
              <td colspan="6">{{ t('llmUpstreams.templatesEmpty') }}</td>
            </tr>
            <tr v-else-if="!templates && templatesLoading" class="placeholder">
              <td colspan="6"><NSpin size="small" /></td>
            </tr>
          </tbody>
        </table>
      </div>
    </section>

    <TemplateEditor
      v-if="editingTemplate !== null"
      :template="editingTemplateObj"
      @saved="onTemplateSaved"
      @close="editingTemplate = null"
    />

    <LLMUpstreamLimit @not-found="limitNotFound = true" />

    <ProgramIdentityPanel @not-found="limitNotFound = true" />
  </template>
</template>

<style scoped>
.images-mark {
  margin-left: 6px;
  vertical-align: 1px;
}
.warn-mark {
  cursor: help;
}
.rg-table tr.selected {
  background: color-mix(in srgb, var(--accent-soft) 58%, var(--surface));
  box-shadow: inset 2px 0 var(--accent);
}
.rg-table tr.selected:hover {
  background: var(--accent-soft);
}
.rg-table tr.off .title {
  color: var(--muted);
}
.proto {
  font-family: var(--sans);
}
.url {
  overflow-wrap: anywhere;
  color: var(--soft);
}
</style>
