import type { BlueprintFolder, LayoutFolderInput } from '../api/gen/types.gen'

export const BLUEPRINT_DRAG = 'application/x-madoumaki-blueprint'
export const FOLDER_DRAG = 'application/x-madoumaki-folder'

function copy(folders: BlueprintFolder[]): (BlueprintFolder & { blueprints: NonNullable<BlueprintFolder['blueprints']> })[] {
  return folders.map((f) => ({ ...f, blueprints: [...(f.blueprints ?? [])] }))
}

export function folderOf(folders: BlueprintFolder[], blueprintId: number): { folder: number; index: number } | null {
  for (let fi = 0; fi < folders.length; fi++) {
    const i = (folders[fi].blueprints ?? []).findIndex((b) => b.id === blueprintId)
    if (i >= 0) return { folder: fi, index: i }
  }
  return null
}

// before 是放到目标列表里哪一项的前面，按移动前看到的列表计；等于列表长度就是放到最后
export function moveBlueprint(folders: BlueprintFolder[], blueprintId: number, toFolderId: number, before: number): BlueprintFolder[] {
  const next = copy(folders)
  const from = folderOf(next, blueprintId)
  const to = next.find((f) => f.id === toFolderId)
  if (!from || !to) return folders
  const sameFolder = next[from.folder] === to
  const [b] = next[from.folder].blueprints.splice(from.index, 1)
  const list = to.blueprints
  const at = sameFolder && from.index < before ? before - 1 : before
  list.splice(Math.max(0, Math.min(at, list.length)), 0, b)
  return next
}

export function moveFolder(folders: BlueprintFolder[], folderId: number, before: number): BlueprintFolder[] {
  const next = copy(folders)
  const from = next.findIndex((f) => f.id === folderId)
  if (from < 0) return folders
  const [f] = next.splice(from, 1)
  const at = from < before ? before - 1 : before
  next.splice(Math.max(0, Math.min(at, next.length)), 0, f)
  return next
}

export function sameLayout(a: BlueprintFolder[], b: BlueprintFolder[]): boolean {
  return JSON.stringify(toLayoutInput(a)) === JSON.stringify(toLayoutInput(b))
}

export function toLayoutInput(folders: BlueprintFolder[]): LayoutFolderInput[] {
  return folders.map((f) => ({ id: f.id, blueprint_ids: (f.blueprints ?? []).map((b) => b.id) }))
}

// 拖到一行上时，落在这一行的上半就放在它前面，下半就放在它后面
export function dropIndex(e: DragEvent, rowIndex: number): number {
  const el = e.currentTarget as HTMLElement | null
  if (!el) return rowIndex
  const r = el.getBoundingClientRect()
  return e.clientY > r.top + r.height / 2 ? rowIndex + 1 : rowIndex
}
