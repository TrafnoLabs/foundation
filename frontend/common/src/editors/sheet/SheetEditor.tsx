// Edits a Volume's spreadsheet with everyone who has it open (forge 80a-3)

import { useCallback, useEffect, useState } from 'react'
import { Box, Stack } from '@mui/material'
import { useWorkbenchContext, useWorkbenchSubject } from '../../workbench/context/WorkbenchContext.ts'
import type { EditorProps } from '../../workbench/points.ts'
import { FormFactorContext } from '../../ui/compact.ts'
import { useFormFactor } from '../../ui/formFactor.ts'
import { useCollabSession, useCollabState } from '../markdown/collab/useCollabSession.ts'
import { sheetContent, workbookOf } from './content.ts'
import DeletedFile from '../files/DeletedFile.tsx'
import { useRenamed } from '../files/useRenamed.ts'
import { SheetObject } from './SheetObject.ts'
import { SheetView, type SheetSelection } from './SheetView.tsx'

function SheetEditor({ object, tabId, registry }: EditorProps<SheetObject>) {
  const session = useCollabSession(object.fileId, object.readOnly, sheetContent)
  const state = useCollabState(session)
  const store = useWorkbenchContext()
  useRenamed(registry, object, 'sheet', state.renamed, (path) => new SheetObject(object.fileId, path, object.readOnly))
  const [selection, setSelection] = useState<SheetSelection>()
  useWorkbenchSubject(
    tabId,
    { type: 'sheet', id: object.fileId, label: object.name, summary: object.helpText },
    { selection: selection ? { part: selection.sheet, node: selection.cells } : undefined, dirty: state.saving || !!state.pending },
  )
  // The local user's edits mark the subject edited, at most every 5 seconds
  useEffect(() => {
    const w = workbookOf(session.doc)
    let last = 0
    const after = (tx: { local: boolean; origin: unknown; changed: Map<unknown, unknown> }) => {
      if (!tx.local || !tx.origin || !tx.changed.size || Date.now() - last < 5000) return
      last = Date.now()
      store.touch(tabId, 'edited')
    }
    w.doc.on('afterTransaction', after)
    return () => w.doc.off('afterTransaction', after)
  }, [session, store, tabId])
  const told = useCallback((s: SheetSelection) => setSelection(s), [])
  const form = useFormFactor()
  return (
    <FormFactorContext.Provider value={form}>
      <Stack sx={{ height: '100%', minHeight: 0 }}>
        <DeletedFile state={state} onClose={() => registry.close(tabId)} />
        <Box sx={{ flexGrow: 1, minHeight: 0 }}>
          <SheetView session={session} readOnly={object.readOnly} label={object.name} onSelection={told} />
        </Box>
      </Stack>
    </FormFactorContext.Provider>
  )
}

export default SheetEditor
