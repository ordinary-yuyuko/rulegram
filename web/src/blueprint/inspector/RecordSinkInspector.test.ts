import { afterEach, beforeEach, describe, expect, it } from 'vitest'
import { enableAutoUnmount, mount } from '@vue/test-utils'
import { i18n } from '../../i18n'
import type { GrantSet } from '../../api/gen/types.gen'
import type { RecordConfig } from '../config'
import type { Issue } from '../issues'
import RecordSinkInspector from './RecordSinkInspector.vue'

const GRANTS: GrantSet = { references: true, public_pages: true, images: true, personal_channel: true, image_storage: true }
const DENIED: GrantSet = { ...GRANTS, image_storage: false }

function mountInspector(config: RecordConfig, extra: { issues?: Issue[]; warnings?: Issue[]; grants?: GrantSet | null; readonly?: boolean } = {}) {
  return mount(RecordSinkInspector, { props: { config, ...extra }, global: { plugins: [i18n] } })
}

enableAutoUnmount(afterEach)

describe('RecordSinkInspector', () => {
  beforeEach(() => {
    i18n.global.locale.value = 'en'
  })

  it('offers the two image storage options, metadata only first and chosen', () => {
    const w = mountInspector({ image_storage: 'metadata' })
    const options = w.findAll('[data-testid^="record-storage-"]')
    expect(options.map((o) => o.attributes('data-testid'))).toEqual(['record-storage-metadata', 'record-storage-stored'])
    expect(options[0].text()).toContain('Metadata only')
    expect(options[1].text()).toContain('Store images')
    expect(options[0].attributes('aria-checked')).toBe('true')
    expect(options[1].attributes('aria-checked')).toBe('false')
  })

  it('switches to storing images and back', async () => {
    const w = mountInspector({ image_storage: 'metadata' })
    await w.get('[data-testid="record-storage-stored"]').trigger('click')
    expect(w.emitted('update')!.at(-1)).toEqual([{ image_storage: 'stored' }])
    await w.setProps({ config: { image_storage: 'stored' } })
    expect(w.get('[data-testid="record-storage-stored"]').attributes('aria-checked')).toBe('true')
    await w.get('[data-testid="record-storage-metadata"]').trigger('click')
    expect(w.emitted('update')!.at(-1)).toEqual([{ image_storage: 'metadata' }])
  })

  it('does not emit when the chosen option is clicked again or when read-only', async () => {
    const w = mountInspector({ image_storage: 'metadata' })
    await w.get('[data-testid="record-storage-metadata"]').trigger('click')
    expect(w.emitted('update')).toBeUndefined()
    const r = mountInspector({ image_storage: 'metadata' }, { readonly: true })
    expect(r.get('[data-testid="record-storage-stored"]').attributes('disabled')).toBeDefined()
  })

  it('uses the shared segmented control and points it at its problems', () => {
    const w = mountInspector({ image_storage: 'metadata' }, { grants: DENIED, issues: [{ code: 'unknown_value', path: 'config/image_storage' }] })
    const group = w.get('.rg-seg[role="radiogroup"]')
    expect(group.find('[data-testid="record-grant"]').exists()).toBe(true)
    expect(group.get('[data-testid="record-storage-metadata"]').text()).toContain('Metadata only')
    const ids = group.attributes('aria-describedby')!.split(' ')
    expect(ids.map((id) => w.find(`[id="${id}"]`).text()).join(' ')).toContain('Not one of the allowed values')
  })

  it('shows errors on the image storage field', () => {
    const w = mountInspector({ image_storage: 'metadata' }, { issues: [{ code: 'unknown_value', path: 'config/image_storage' }] })
    expect(w.text()).toContain('Not one of the allowed values')
  })

  it('lets the group store images when it is allowed to', async () => {
    const w = mountInspector({ image_storage: 'metadata' }, { grants: GRANTS })
    expect(w.get('[data-testid="record-storage-stored"]').attributes('disabled')).toBeUndefined()
    expect(w.find('[data-testid="record-grant"]').exists()).toBe(false)
    await w.get('[data-testid="record-storage-stored"]').trigger('click')
    expect(w.emitted('update')!.at(-1)).toEqual([{ image_storage: 'stored' }])
  })

  it('disables storing images when the group is not allowed to, and says Root has to allow it', async () => {
    const w = mountInspector({ image_storage: 'metadata' }, { grants: DENIED })
    const stored = w.get('[data-testid="record-storage-stored"]')
    expect(stored.attributes('disabled')).toBeDefined()
    expect(w.get('[data-testid="record-grant"]').text()).toBe('Needs Root to allow it')
    expect(w.get('[data-testid="record-storage-metadata"]').attributes('disabled')).toBeUndefined()
    await stored.trigger('click')
    expect(w.emitted('update')).toBeUndefined()
    expect(w.find('[data-testid="record-not-granted"]').exists()).toBe(false)
  })

  it('warns when images are stored without permission, and still lets it go back to metadata only', async () => {
    const w = mountInspector(
      { image_storage: 'stored' },
      { grants: DENIED, warnings: [{ code: 'not_granted', path: 'config/image_storage', param: 'image_storage' }] },
    )
    expect(w.get('[data-testid="record-storage-stored"]').attributes('aria-checked')).toBe('true')
    expect(w.get('[data-testid="record-not-granted"]').text()).toContain('switched to metadata only on save')
    await w.get('[data-testid="record-storage-metadata"]').trigger('click')
    expect(w.emitted('update')!.at(-1)).toEqual([{ image_storage: 'metadata' }])
  })

  it('says nothing will be stored when the event source has images off', () => {
    const w = mountInspector({ image_storage: 'stored' }, { grants: GRANTS, warnings: [{ code: 'image_storage_inactive', path: 'config/image_storage' }] })
    expect(w.get('[data-testid="record-inactive"]').text()).toBe('The event source does not have images turned on, so nothing will be stored')
    expect(mountInspector({ image_storage: 'stored' }, { grants: GRANTS }).find('[data-testid="record-inactive"]').exists()).toBe(false)
  })

  it('shows the permission texts in Chinese', () => {
    i18n.global.locale.value = 'zh-CN'
    const w = mountInspector(
      { image_storage: 'stored' },
      {
        grants: DENIED,
        warnings: [
          { code: 'not_granted', path: 'config/image_storage', param: 'image_storage' },
          { code: 'image_storage_inactive', path: 'config/image_storage' },
        ],
      },
    )
    expect(w.get('[data-testid="record-grant"]').text()).toBe('需要 Root 允许')
    expect(w.get('[data-testid="record-inactive"]').text()).toBe('消息源没打开图片，不会存')
    expect(w.get('[data-testid="record-not-granted"]').text()).toContain('保存时会改成只存元数据')
  })
})
