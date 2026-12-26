export async function copyText(text: string): Promise<boolean> {
  const viaApi = navigator.clipboard?.writeText
    ? await Promise.resolve()
        .then(() => navigator.clipboard.writeText(text))
        .then(
        () => true,
        () => false,
      )
    : false
  return viaApi || viaTextarea(text)
}

function viaTextarea(text: string): boolean {
  const area = document.createElement('textarea')
  area.value = text
  area.setAttribute('readonly', '')
  area.style.position = 'fixed'
  area.style.opacity = '0'
  const before = document.activeElement as HTMLElement | null
  document.body.appendChild(area)
  try {
    area.select()
    area.focus()
    // eslint-disable-next-line @typescript-eslint/no-deprecated -- deliberate fallback when the async clipboard API is unavailable
    return document.execCommand('copy')
  } catch {
    return false
  } finally {
    area.remove()
    before?.focus?.()
  }
}
