import { afterEach, beforeEach, describe, expect, it } from 'vitest'
import { enableAutoUnmount, flushPromises, mount } from '@vue/test-utils'
import type { GroupAdminItem } from '../../api/gen/types.gen'
import { i18n } from '../../i18n'
import ActionInspector from './ActionInspector.vue'

const ADMINS: GroupAdminItem[] = [
  { telegram_id: 1, display_name: 'Owner', admin_type: 'owner', username: 'boss' },
  { telegram_id: 2, display_name: 'Admin', admin_type: 'admin', username: null },
]
const LIMITS = { mentions: 2, delete_after: 169200, dm_recipients: 2, template: 2000 }

function mountInspector(kind: string, config: Record<string, unknown>, extra: Record<string, unknown> = {}) {
  return mount(ActionInspector, { props: { kind: kind as never, config, admins: ADMINS, limits: LIMITS, ...extra }, global: { plugins: [i18n] }, attachTo: document.body })
}

const last = (w: ReturnType<typeof mountInspector>) => w.emitted('update')!.at(-1)![0] as Record<string, unknown>

enableAutoUnmount(afterEach)

describe('ActionInspector', () => {
  beforeEach(() => {
    i18n.global.locale.value = 'en'
  })

  describe('send message', () => {
    const base = { text: 'hi', mention_admins: false, mentions: [] as unknown[], delete_after: 0 }

    it('picks people from the group admin list and adds usernames on Enter without the @', async () => {
      const w = mountInspector('send_message', base)
      await w.get('[data-testid="send-admin-2"]').setValue(true)
      expect(last(w).mentions).toEqual([{ id: 2 }])
      await w.setProps({ config: { ...base, mentions: [{ id: 2 }] } })
      await w.get('[data-testid="send-username"]').setValue('@Someone ')
      await w.get('[data-testid="send-username"]').trigger('keydown', { key: 'Enter' })
      expect(last(w).mentions).toEqual([{ id: 2 }, { username: 'Someone' }])
      await w.setProps({ config: { ...base, mentions: [{ id: 2 }, { username: 'Someone' }] } })
      expect(w.get('[data-testid="send-admin-1"]').attributes('disabled')).toBeDefined()
      expect(w.get('[data-testid="send-username"]').attributes('disabled')).toBeDefined()
    })

    it('shows a stored ID no longer in the admin list and lets it be removed', async () => {
      const w = mountInspector('send_message', { ...base, mentions: [{ id: 9 }, { username: 'x' }] })
      const gone = w.get('[data-testid="send-gone-9"]')
      expect(gone.text()).toContain('No longer in the group admin list')
      await gone.get('button').trigger('click')
      expect(last(w).mentions).toEqual([{ username: 'x' }])
    })

    it('sets mentioning all admins and the delete delay, and has the notes', async () => {
      const w = mountInspector('send_message', base)
      await w.get('[data-testid="send-mention-admins"]').setValue(true)
      expect(last(w).mention_admins).toBe(true)
      await w.get('[data-testid="send-delete-after"]').setValue('60')
      expect(last(w).delete_after).toBe(60)
      expect(w.find('[data-testid="action-note-deleteMax"]').exists()).toBe(true)
      expect(w.find('[data-testid="action-note-kickMention"]').exists()).toBe(true)
      expect(w.get('[data-testid="action-note-braces"]').text()).toContain('{{ "{{" }}')
    })

    it('hands the errors and warnings on the text to the text input', async () => {
      const w = mountInspector('send_message', { ...base, text: '' }, {
        issues: [{ path: 'config/text', code: 'tpl_unclosed', from: 0, to: 2 }],
        warnings: [{ path: 'config/text', code: 'message_empty' }],
      })
      await flushPromises()
      expect(w.get('[data-testid="action-text-issues"]').text()).toContain('has no matching')
      expect(w.get('[data-testid="action-text-warnings"]').text()).toContain('The text is empty')
      expect(w.get('[data-testid="action-text"]').classes()).toContain('template')
    })
  })

  describe('DM admins', () => {
    it('switches the recipients and picks admins up to the limit', async () => {
      const w = mountInspector('dm_admins', { to: 'owner', selected: [], text: '' })
      expect(w.find('[data-testid="dm-selected"]').exists()).toBe(false)
      await w.get('[data-testid="dm-to-selected"]').trigger('click')
      expect(last(w)).toEqual({ to: 'selected', selected: [], text: '' })
      await w.setProps({ config: { to: 'selected', selected: [1, 7], text: '' } })
      expect(w.get('[data-testid="dm-gone-7"]').text()).toContain('No longer in the group admin list')
      expect(w.get('[data-testid="dm-admin-2"]').attributes('disabled')).toBeDefined()
      await w.get('[data-testid="dm-admin-1"]').setValue(false)
      expect(last(w).selected).toEqual([7])
      await w.get('[data-testid="dm-to-admins"]').trigger('click')
      expect(last(w)).toEqual({ to: 'admins', selected: [], text: '' })
      expect(w.find('[data-testid="action-note-dm"]').exists()).toBe(true)
    })
  })
})
