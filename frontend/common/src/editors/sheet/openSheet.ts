import type { EditorRegistry } from '../../pages/workbench/EditorRegistry.ts'
import { Collab } from '../../services/Collab.ts'
import { fileUsed } from '../files/used.ts'
import { SheetObject } from './SheetObject.ts'

// Opens the spreadsheet at path (folders from the knowledge base root, then
// the file's name), or focuses the one already open, and resolves with its
// collaboration room
export async function openSheet(registry: EditorRegistry, path: readonly string[]): Promise<string | undefined> {
  const response = await Collab.openFile({ path: { folders: [...path] }, type: 'sheet' })
  if (response.fileId) {
    registry.edit(new SheetObject(response.fileId, path, response.readOnly))
    fileUsed(path, 'sheet')
  }
  return response.fileId
}
