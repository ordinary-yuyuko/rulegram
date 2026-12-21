import { afterEach, beforeEach, describe, expect, it } from 'vitest'
import { enableAutoUnmount, mount } from '@vue/test-utils'
import { i18n } from '../../i18n'
import type { RecordConfig } from '../config'
import type { Issue } from '../issues'
import RecordSinkInspector from './RecordSinkInspector.vue'

function mountInspector(config: RecordConfig, extra: { issues?: Issue[]; readonly?: boolean } = {}) {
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

  it('shows errors on the image storage field', () => {
    const w = mountInspector({ image_storage: 'metadata' }, { issues: [{ code: 'unknown_value', path: 'config/image_storage' }] })
    expect(w.text()).toContain('Not one of the allowed values')
  })
})
