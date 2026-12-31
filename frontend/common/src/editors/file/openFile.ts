import type { EditorRegistry } from '../../pages/workbench/EditorRegistry.ts'
import { fileTypes } from '../../services/Volume.ts'
import { fileUsed } from '../files/used.ts'
import { FileObject } from './FileObject.ts'
import { goTo, type Place } from './places.ts'

// Opens a PDF or Word file (folders from the knowledge base root, then its name without
// the extension) in a tab, or focuses the one it is open in, and goes to
// place when one is given
export function openFile(registry: EditorRegistry, path: readonly string[], type: string, place?: Place) {
  const object = new FileObject(path, type, fileTypes.find((t) => t.type === type)?.extension ?? '')
  if (place) goTo(object.id, place)
  registry.edit(object)
  fileUsed(path, type)
}

// The link to a file, or to a page of a PDF, which the chat, a page or a
// message can hold
export function fileLink(file: string, page?: number): string {
  return `workbench:file/${file.split('/').map(encodeURIComponent).join('/')}${page ? `?page=${page}` : ''}`
}
