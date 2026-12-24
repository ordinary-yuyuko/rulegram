const FIELD = '.rg-field, fieldset'
const CONTROL = '[role="radiogroup"], input:not([type="hidden"]), select, textarea, [contenteditable="true"]'
const NOTE = '.hint, .error'

let seq = 0

export function linkDescriptions(root: Element) {
  for (const field of root.querySelectorAll(FIELD)) {
    const control = [...field.querySelectorAll<HTMLElement>(CONTROL)].find((c) => c.closest(FIELD) === field || c.parentElement?.closest(FIELD) === field)
    if (!control) continue
    const notes = [...field.querySelectorAll<HTMLElement>(NOTE)].filter((n) => n.closest(FIELD) === field)
    const ids = notes.map((n) => n.id || (n.id = `bp-note-${++seq}`))
    const added = (control.dataset.describedNotes ?? '').split(' ').filter(Boolean)
    const base = (control.getAttribute('aria-describedby') ?? '').split(' ').filter((x) => x && !added.includes(x))
    const next = [...base, ...ids.filter((x) => !base.includes(x))]
    control.dataset.describedNotes = ids.filter((x) => !base.includes(x)).join(' ')
    if (next.length) control.setAttribute('aria-describedby', next.join(' '))
    else control.removeAttribute('aria-describedby')
  }
}
