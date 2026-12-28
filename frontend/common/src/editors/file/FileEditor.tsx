// A PDF (forge 84c-1) or Word file (forge 84c-3) of a Volume in a tab, with
// who else has it open and what can be done with it.

import { lazy, Suspense, useCallback, useMemo, useState } from 'react'
import { Box, Snackbar } from '@mui/material'
import DownloadIcon from '@mui/icons-material/Download'
import { log } from '../../logging/index.ts'
import { usePresence } from '../../live/index.ts'
import { Volume } from '../../services/Volume.ts'
import { useCan } from '../../session/permissions.ts'
import { useSession } from '../../session/session.ts'
import { useWorkbenchSubject } from '../../workbench/context/WorkbenchContext.ts'
import { useContributions } from '../../workbench/extensions/index.ts'
import type { EditorProps } from '../../workbench/points.ts'
import { useInstalledApps } from '../../ui/editorKinds.ts'
import { downloadFile } from '../volume/downloadFile.ts'
import type { FileObject } from './FileObject.ts'
import { fileLink } from './openFile.ts'
import { fileActions } from './points.ts'
import { presenceOf } from './presence.ts'
import { said, type ToolbarItem } from './view.ts'

const PdfView = lazy(() => import('./PdfView.tsx'))
const WordView = lazy(() => import('./WordView.tsx'))

function FileEditor({ object, registry, tabId }: EditorProps<FileObject>) {
  const { path, id, type, name } = object
  const [at, setAt] = useState<{ page: number; pages: number }>()
  const [selected, setSelected] = useState('')
  const [note, setNote] = useState<string>()
  const { others } = usePresence(presenceOf(id), at ? { page: at.page } : {})
  useWorkbenchSubject(
    tabId,
    { type: 'file', id, label: name, summary: object.helpText },
    { selection: at || selected ? { part: at && `page ${at.page} of ${at.pages}`, items: selected ? [selected] : undefined } : undefined },
  )

  const { account } = useSession()
  const can = useCan()
  useInstalledApps() // an app that comes or goes brings or takes its actions
  const offered = useContributions(fileActions, { can, tenantId: account?.tenantId })
  const actions: ToolbarItem[] = [
    ...offered.filter((a) => a.types.includes(type)).map((a) => ({
      title: a.title,
      icon: <a.icon fontSize="small" />,
      does: () => {
        setNote(a.doing)
        Promise.resolve(a.run({ registry }, { path, type, name })).then(
          () => setNote(undefined),
          (err: unknown) => {
            log.In('kb').fromError(err).With('action', a.id).error('cannot do this with the file')
            setNote(said(err))
          },
        )
      },
    })),
    { title: 'Download', icon: <DownloadIcon fontSize="small" />, does: () => downloadFile(path, type), stays: true },
  ]
  const source = useMemo(() => Volume.pages(path, type), [path, type])
  const onPage = useCallback((page: number, pages: number) => setAt({ page, pages }), [])
  const View = type === 'word' ? WordView : PdfView
  return (
    <Box sx={{ height: 1, position: 'relative' }}>
      <Suspense>
        <View source={source} name={name} place={id} others={others} link={(page) => fileLink(id, page)} actions={actions}
          onPage={onPage} onSelect={({ text }) => setSelected(text.slice(0, 200))} />
      </Suspense>
      <Snackbar open={!!note} message={note} sx={{ position: 'absolute' }} onClose={(_, why) => why !== 'clickaway' && setNote(undefined)} />
    </Box>
  )
}

export default FileEditor
