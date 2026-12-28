// A spreadsheet room's content (forge 80a-3): the shared document is the
// workbook's own (sheets/workbook.ts), and the file's text its JSON, the
// same for a Volume's .sheet.json and a record's sheet field.

import type * as Y from 'yjs'
import { ask, settle } from '../../sheets/proposals.ts'
import { Workbook } from '../../sheets/workbook.ts'
import type { ContentFactory } from '../markdown/collab/CollabSession.ts'

const books = new WeakMap<Y.Doc, Workbook>()

export function workbookOf(doc: Y.Doc): Workbook {
  let w = books.get(doc)
  if (!w) books.set(doc, (w = new Workbook(doc)))
  return w
}

export const sheetContent: ContentFactory = (doc) => {
  const w = workbookOf(doc)
  let size = 0
  return {
    seed: (text) => {
      size = text.length
      if (!w.load(text)) return false
      settle(w)
      return true
    },
    text: () => {
      const text = w.save()
      size = text.length
      return text
    },
    edits: false,
    propose: (cells) => ask(w, cells),
    bridgeCursors: false,
    // a large workbook is written less often than each second somebody pauses
    saveDelay: () => (size > 500_000 ? 5000 : 1000),
  }
}
