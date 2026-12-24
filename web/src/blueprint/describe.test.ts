import { describe, expect, it } from 'vitest'
import { linkDescriptions } from './describe'

function html(s: string) {
  const root = document.createElement('div')
  root.innerHTML = s
  return root
}

describe('linkDescriptions', () => {
  it('points the control of a field at its hint and its error', () => {
    const root = html('<label class="rg-field"><span class="label">N</span><input /><span class="hint">H</span><p class="error">E</p></label>')
    linkDescriptions(root)
    const ids = root.querySelector('input')!.getAttribute('aria-describedby')!.split(' ')
    expect(ids.map((id) => root.querySelector(`[id="${id}"]`)!.textContent)).toEqual(['H', 'E'])
  })

  it('keeps what a control already says and drops a gone error', () => {
    const root = html('<div class="rg-field"><select aria-describedby="own"></select><p class="error">E</p></div>')
    linkDescriptions(root)
    expect(root.querySelector('select')!.getAttribute('aria-describedby')!.split(' ')[0]).toBe('own')
    root.querySelector('.error')!.remove()
    linkDescriptions(root)
    expect(root.querySelector('select')!.getAttribute('aria-describedby')).toBe('own')
  })

  it('describes a segmented group and leaves fields without notes alone', () => {
    const root = html('<fieldset class="rg-field"><div role="radiogroup"></div><span class="hint">H</span></fieldset><label class="rg-field"><input /></label>')
    linkDescriptions(root)
    expect(root.querySelector('[role="radiogroup"]')!.getAttribute('aria-describedby')).toBeTruthy()
    expect(root.querySelectorAll('input')[0].hasAttribute('aria-describedby')).toBe(false)
  })
})
