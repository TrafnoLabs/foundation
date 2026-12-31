import type { EditorRegistry } from '../../pages/workbench/EditorRegistry.ts'
import { openFile } from '../file/openFile.ts'
import { openMarkdown } from '../markdown/openMarkdown.ts'
import { openDocument } from '../richtext/openDocument.ts'
import { openSheet } from '../sheet/openSheet.ts'

// Opens a Library's file (folders from the knowledge base root, then its
// name without the extension) in the editor or viewer of its kind
export async function openAny(registry: EditorRegistry, path: readonly string[], type: string): Promise<void> {
  if (type === 'markdown') await openMarkdown(registry, path, type)
  else if (type === 'document') await openDocument(registry, path)
  else if (type === 'sheet') await openSheet(registry, path)
  else openFile(registry, path, type)
}
