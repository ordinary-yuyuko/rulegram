<script setup lang="ts">
import { computed, h, onMounted, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import { NButton, NSpin, useDialog, useMessage } from 'naive-ui'
import { deleteLlmUpstreamTemplate, listLlmUpstreamTemplates, listLlmUpstreams, updateLlmUpstream, updateLlmUpstreamTemplate } from '../api/gen/sdk.gen'
import type { LlmUpstreamTemplate, PlatformLlmUpstream, PlatformLlmUpstreamDetail } from '../api/gen/types.gen'
import { HttpError, REASON_HEADER, statusOf, unwrap } from '../api/result'
import { describeError, protocolKey } from '../channels'
import AppIcon from '../components/AppIcon.vue'
import PageHead from '../components/PageHead.vue'
import ChannelLimit from '../components/channels/ChannelLimit.vue'
import PlatformChannelEditor from '../components/channels/PlatformChannelEditor.vue'
import TemplateEditor from '../components/channels/TemplateEditor.vue'

type Notice = { tone: 'tone-red' | 'tone-warning'; text: string }

const { t } = useI18n()
const dialog = useDialog()
const message = useMessage()

const channels = ref<PlatformLlmUpstream[] | null>(null)
const channelsError = ref<number | null>(null)
const channelsLoading = ref(false)
const channelsNotice = ref<Notice | null>(null)
const editingChannel = ref<number | 'new' | null>(null)

const templates = ref<LlmUpstreamTemplate[] | null>(null)
const templatesError = ref<number | null>(null)
const templatesLoading = ref(false)
const templatesNotice = ref<Notice | null>(null)
const editingTemplate = ref<number | 'new' | null>(null)

const limitNotFound = ref(false)
const busy = ref<string | null>(null)

const notFound = computed(() => channelsError.value === 404 || templatesError.value === 404 || limitNotFound.value)
const editingTemplateObj = computed(() =>
  typeof editingTemplate.value === 'number' ? (templates.value?.find((x) => x.id === editingTemplate.value) ?? null) : null,
)

async function loadChannels() {
  channelsLoading.value = true
  try {
    channels.value = unwrap(await listLlmUpstreams()).items ?? []
    channelsError.value = null
  } catch (err) {
    channelsError.value = statusOf(err)
  } finally {
    channelsLoading.value = false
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

function onChannelSaved(d: PlatformLlmUpstreamDetail) {
  const { models: _models, ...item } = d
  channels.value = upsert(channels.value, item)
  editingChannel.value = d.id
}

function onTemplateSaved(tpl: LlmUpstreamTemplate) {
  templates.value = upsert(templates.value, tpl)
  editingTemplate.value = tpl.id
}

async function toggleChannel(c: PlatformLlmUpstream, enabled: boolean) {
  channelsNotice.value = null
  busy.value = `channel:${c.id}`
  try {
    const d = unwrap(await updateLlmUpstream({ path: { llm_upstream_id: c.id }, body: { enabled } }))
    const { models: _models, ...item } = d
    channels.value = upsert(channels.value, item)
  } catch (err) {
    channelsNotice.value = { tone: 'tone-red', text: describeError(t, err).summary }
    if (statusOf(err) === 404) void loadChannels()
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

function askDeleteTemplate(tpl: LlmUpstreamTemplate) {
  dialog.error({
    title: t('channels.templateDeleteTitle'),
    content: () =>
      h('div', { class: 'dialog-body' }, [
        h('p', t('channels.templateDeleteConfirm')),
        h('div', { class: 'dialog-target mono' }, `${tpl.name} · ${tpl.base_url}`),
      ]),
    positiveText: t('channels.delete'),
    negativeText: t('common.cancel'),
    onPositiveClick: () => removeTemplate(tpl),
  })
}

async function removeTemplate(tpl: LlmUpstreamTemplate) {
  templatesNotice.value = null
  const { response } = await deleteLlmUpstreamTemplate({ path: { template_id: tpl.id } })
  if (response?.status === 204) {
    message.success(t('channels.templateDeleted'))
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
  if (!c.has_key) return t('channels.noKey')
  return c.key_last4 ? `••••${c.key_last4}` : '••••••••'
}

onMounted(() => {
  void loadChannels()
  void loadTemplates()
})
</script>

<template>
  <PageHead index="07" :section="t('nav.root')" :title="t('channels.title')">
    {{ t('channels.desc') }}
  </PageHead>

  <section v-if="notFound" class="rg-state" data-testid="not-found">
    <AppIcon name="search" :size="22" />
    <h2>{{ t('common.notFound') }}</h2>
    <p>{{ t('channels.notFoundDesc') }}</p>
  </section>

  <template v-else>
    <section class="rg-panel" data-testid="channels-panel" :aria-busy="channelsLoading">
      <div class="rg-panel-head">
        <div>
          <h2 class="rg-panel-title"><AppIcon name="plug" :size="16" />{{ t('channels.platformTitle') }}</h2>
          <p class="rg-panel-desc">{{ t('channels.platformDesc') }}</p>
        </div>
        <NButton type="primary" :disabled="editingChannel === 'new'" data-testid="channel-add" @click="editingChannel = 'new'">
          <template #icon><AppIcon name="plus" :size="14" /></template>
          {{ t('channels.addPlatform') }}
        </NButton>
      </div>
      <div v-if="channelsNotice" class="rg-notice" :class="channelsNotice.tone" role="alert" data-testid="channels-notice">
        <AppIcon name="warn" :size="16" /><span>{{ channelsNotice.text }}</span>
      </div>
      <div v-if="channelsError !== null" class="rg-notice tone-red" role="alert" data-testid="channels-error">
        <AppIcon name="warn" :size="16" />
        <span>{{ channelsError === 503 ? t('common.unavailable') : t('common.loadFailed') }}</span>
        <NButton size="small" :loading="channelsLoading" @click="loadChannels">{{ t('common.retry') }}</NButton>
      </div>
      <div class="rg-table-wrap">
        <table class="rg-table">
          <thead>
            <tr>
              <th scope="col">{{ t('channels.name') }}</th>
              <th scope="col">{{ t('channels.protocol') }}</th>
              <th scope="col">{{ t('channels.enabled') }}</th>
              <th scope="col">{{ t('channels.key') }}</th>
              <th scope="col">{{ t('channels.presetCount') }}</th>
              <th scope="col" class="end"><span class="sr-only">{{ t('channels.actions') }}</span></th>
            </tr>
          </thead>
          <tbody>
            <tr
              v-for="c in channels ?? []"
              :key="c.id"
              :class="{ selected: editingChannel === c.id, off: !c.enabled }"
              :data-testid="`channel-${c.id}`"
            >
              <td class="lead">
                <span class="title">{{ c.name }}</span>
                <small class="mono">{{ c.base_url }}</small>
              </td>
              <td :data-label="t('channels.protocol')">
                <span class="badge proto">{{ t(`protocols.${protocolKey(c.protocol)}`) }}</span>
              </td>
              <td :data-label="t('channels.enabled')">
                <label class="toggle">
                  <input
                    type="checkbox"
                    role="switch"
                    class="rg-switch"
                    :checked="c.enabled"
                    :disabled="busy === `channel:${c.id}`"
                    :aria-label="t('channels.toggle', { name: c.name })"
                    :data-testid="`channel-toggle-${c.id}`"
                    @change="toggleChannel(c, ($event.target as HTMLInputElement).checked)"
                  />
                  <span :class="c.enabled ? 'on' : 'muted'">{{ t(c.enabled ? 'channels.on' : 'channels.off') }}</span>
                </label>
              </td>
              <td :data-label="t('channels.key')">
                <span v-if="c.has_key" class="badge tone-good" :data-testid="`channel-key-${c.id}`"><AppIcon name="key" :size="11" /><span class="mono">{{ keyLabel(c) }}</span></span>
                <span v-else class="badge tone-warning" :data-testid="`channel-key-${c.id}`">{{ keyLabel(c) }}</span>
              </td>
              <td class="mono" :data-label="t('channels.presetCount')">{{ c.model_count }}</td>
              <td class="end">
                <NButton size="small" class="rg-subtle" :data-testid="`channel-edit-${c.id}`" @click="editingChannel = c.id">{{ t('channels.edit') }}</NButton>
              </td>
            </tr>
            <tr v-if="channels && channels.length === 0" class="placeholder" data-testid="channels-empty">
              <td colspan="6">{{ t('channels.platformEmpty') }}</td>
            </tr>
            <tr v-else-if="!channels && channelsLoading" class="placeholder">
              <td colspan="6"><NSpin size="small" /></td>
            </tr>
          </tbody>
        </table>
      </div>
    </section>

    <PlatformChannelEditor
      v-if="editingChannel !== null"
      :channel-id="editingChannel === 'new' ? null : editingChannel"
      @saved="onChannelSaved"
      @close="editingChannel = null"
    />

    <section class="rg-panel" data-testid="templates-panel" :aria-busy="templatesLoading">
      <div class="rg-panel-head">
        <div>
          <h2 class="rg-panel-title"><AppIcon name="stack" :size="16" />{{ t('channels.templatesTitle') }}</h2>
          <p class="rg-panel-desc">{{ t('channels.templatesDesc') }}</p>
        </div>
        <NButton type="primary" :disabled="editingTemplate === 'new'" data-testid="template-add" @click="editingTemplate = 'new'">
          <template #icon><AppIcon name="plus" :size="14" /></template>
          {{ t('channels.addTemplate') }}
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
              <th scope="col">{{ t('channels.name') }}</th>
              <th scope="col">{{ t('channels.protocol') }}</th>
              <th scope="col">{{ t('channels.baseUrl') }}</th>
              <th scope="col">{{ t('channels.enabled') }}</th>
              <th scope="col">{{ t('channels.groupCount') }}</th>
              <th scope="col" class="end"><span class="sr-only">{{ t('channels.actions') }}</span></th>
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
              <td :data-label="t('channels.protocol')">
                <span class="badge proto">{{ t(`protocols.${protocolKey(tpl.protocol)}`) }}</span>
              </td>
              <td class="mono url" :data-label="t('channels.baseUrl')">{{ tpl.base_url }}</td>
              <td :data-label="t('channels.enabled')">
                <label class="toggle">
                  <input
                    type="checkbox"
                    role="switch"
                    class="rg-switch"
                    :checked="tpl.enabled"
                    :disabled="busy === `template:${tpl.id}`"
                    :aria-label="t('channels.toggle', { name: tpl.name })"
                    :data-testid="`template-toggle-${tpl.id}`"
                    @change="toggleTemplate(tpl, ($event.target as HTMLInputElement).checked)"
                  />
                  <span :class="tpl.enabled ? 'on' : 'muted'">{{ t(tpl.enabled ? 'channels.on' : 'channels.off') }}</span>
                </label>
              </td>
              <td :data-label="t('channels.groupCount')">
                <span class="mono">{{ tpl.group_count }}</span>
              </td>
              <td class="end">
                <span class="rg-actions">
                  <NButton size="small" class="rg-subtle" :data-testid="`template-edit-${tpl.id}`" @click="editingTemplate = tpl.id">{{ t('channels.edit') }}</NButton>
                  <NButton size="small" class="rg-danger" :data-testid="`template-delete-${tpl.id}`" @click="askDeleteTemplate(tpl)">{{ t('channels.delete') }}</NButton>
                </span>
              </td>
            </tr>
            <tr v-if="templates && templates.length === 0" class="placeholder" data-testid="templates-empty">
              <td colspan="6">{{ t('channels.templatesEmpty') }}</td>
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

    <ChannelLimit @not-found="limitNotFound = true" />
  </template>
</template>

<style scoped>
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
.toggle {
  display: inline-flex;
  align-items: center;
  gap: 7px;
  font-size: 11px;
  cursor: pointer;
}
.toggle .on {
  color: var(--good);
  font-weight: 550;
}
</style>
