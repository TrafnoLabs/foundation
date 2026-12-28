import type { EditorRegistry } from '../../pages/workbench/EditorRegistry.ts'
import { Collab } from '../../services/Collab.ts'
import { fileTypes } from '../../services/Volume.ts'
import { MarkdownObject } from './MarkdownObject.ts'
import { openDocument } from '../richtext/openDocument.ts'
import { arrive } from '../sheet/arrivals.ts'
import { openSheet } from '../sheet/openSheet.ts'
import { downloadFile } from '../volume/downloadFile.ts'
import { openFile } from '../file/openFile.ts'
import { revealLines } from './reveal.ts'

// Opens the file at path (folders from the knowledge base root, then the
// file's name) in a MarkdownEditor, or focuses the one already open, and
// resolves with the file's collaboration room
export async function openMarkdown(registry: EditorRegistry, path: readonly string[], type: string): Promise<string | undefined> {
  const response = await Collab.openFile({ path: { folders: [...path] }, type })
  const extension = fileTypes.find((t) => t.type === type)?.extension ?? ''
  if (response.fileId) registry.edit(new MarkdownObject(response.fileId, path, type, extension, response.readOnly))
  return response.fileId
}

// Opens a file named by its path from the knowledge base root with its
// extension ("veritas/notes.md"), selecting lines from…to when given; a
// document file opens in the rich-text editor (its lines are its derived
// Markdown's, not yet mapped to blocks), a spreadsheet in its own, at the
// rows the lines tell of, and a PDF in its viewer, at the page or with the
// lines marked (forge 84c-1). about tells more of a cited passage: how it
// starts, and what it was cited for.
export async function openMarkdownAt(registry: EditorRegistry, path: string, lines?: [number, number], about: { page?: number; starts?: string; claim?: string } = {}) {
  const parts = path.split('/')
  const name = parts.pop() ?? ''
  const fileType = fileTypes.find((t) => name.endsWith(t.extension))
  if (!fileType) throw new Error(`cannot open ${path}: unknown file type`)
  const stem = [...parts, name.slice(0, -fileType.extension.length)]
  if (fileType.type === 'document') {
    await openDocument(registry, stem)
    return
  }
  if (fileType.type === 'sheet') {
    const fileId = await openSheet(registry, stem)
    if (fileId && lines) arrive(fileId, { lines })
    return
  }
  if (fileType.type === 'pdf') {
    const { page, starts, claim } = about
    openFile(registry, stem, fileType.type, lines || page ? { page, passage: lines && { lines, starts, claim } } : undefined)
    return
  }
  if (!fileType.editable) {
    downloadFile(stem, fileType.type)
    return
  }
  const fileId = await openMarkdown(registry, stem, fileType.type)
  if (fileId && lines) revealLines(fileId, lines[0], lines[1])
}
