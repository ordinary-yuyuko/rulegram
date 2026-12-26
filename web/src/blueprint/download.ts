const SUFFIX = '.madoumaki.json'
const UNSAFE = /[/\\:*?"<>|]/g

export function fileName(name: string): string {
  return `${name.replace(UNSAFE, '_')}${SUFFIX}`
}

export function fileText(data: unknown): string {
  return JSON.stringify(data, null, 2)
}

export function saveJson(name: string, data: unknown): void {
  const url = URL.createObjectURL(new Blob([fileText(data)], { type: 'application/json' }))
  const a = document.createElement('a')
  a.href = url
  a.download = fileName(name)
  a.style.display = 'none'
  document.body.append(a)
  a.click()
  a.remove()
  setTimeout(() => { URL.revokeObjectURL(url); }, 0)
}
