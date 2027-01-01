import { lazy, Suspense, useCallback, useEffect, useMemo } from 'react'
import { Box, CircularProgress, Stack } from '@mui/material'
import { Layout, Model, type IJsonModel, type TabNode } from 'flexlayout-react'
import type * as Y from 'yjs'
import { useWorkbenchContext, useWorkbenchSubject } from '../../workbench/context/WorkbenchContext.ts'
import type { EditorProps } from '../../workbench/points.ts'
import type { CollabSession } from './collab/CollabSession.ts'
import { useCollabSession, useCollabState } from './collab/useCollabSession.ts'
import { log } from '../../logging/index.ts'
import { addressOf, headingLine, linkedFile, linkedPicture } from './links.ts'
import type { PictureOf } from './live/pictures.ts'
import { API_BASE } from '../../services/http/client.ts'
import GuidesBar from '../volume/GuidesBar.tsx'
import { useGuides } from '../volume/useGuides.ts'
import { openMarkdownAt } from './openMarkdown.ts'
import { revealLines } from './reveal.ts'
import MarkdownStatusBar from './MarkdownStatusBar.tsx'
import { fileTypes } from '../../services/Volume.ts'
import DeletedFile from '../files/DeletedFile.tsx'
import { useRenamed } from '../files/useRenamed.ts'
import { MarkdownObject } from './MarkdownObject.ts'

// Each view is its own chunk, so its editor library loads only when shown
const LivePreviewView = lazy(() => import('./live/LivePreviewView.tsx'))
const SourceView = lazy(() => import('./source/SourceView.tsx'))
const WysiwygView = lazy(() => import('./wysiwyg/WysiwygView.tsx'))

const json: IJsonModel = {
  global: { tabEnableClose: false, tabSetEnableMaximize: false },
  borders: [],
  layout: {
    type: 'row',
    weight: 100,
    children: [
      {
        type: 'tabset',
        weight: 100,
        children: [
          { type: 'tab', name: 'Live Preview', component: 'live' },
          { type: 'tab', name: 'Source', component: 'source' },
          { type: 'tab', name: 'WYSIWYG', component: 'wysiwyg' },
        ],
      },
    ],
  },
}

const nowhere: readonly string[] = []

const loading = <CircularProgress size={28} sx={{ m: 2 }} />

interface ViewProps {
  session: CollabSession
  onLink: (href: string) => boolean
  picture: PictureOf
  hidden?: readonly string[] // guides whose lines Live Preview leaves out
}

// Each view binds to the session's shared document; views appear once it has loaded
function MarkdownView({ session, component, onLink, picture, hidden }: ViewProps & { component: string }) {
  switch (component) {
    case 'live':
      return (
        <Suspense fallback={loading}>
          <LivePreviewView session={session} onLink={onLink} picture={picture} hidden={hidden} />
        </Suspense>
      )
    case 'source':
      return (
        <Suspense fallback={loading}>
          <SourceView session={session} />
        </Suspense>
      )
    case 'wysiwyg':
      return (
        <Suspense fallback={loading}>
          <WysiwygView session={session} onLink={onLink} picture={picture} />
        </Suspense>
      )
    default:
      return null
  }
}

function SessionLayout({ session, onLink, picture, hidden }: ViewProps) {
  // One model per editor, unlike DevToolsTab's single module-level model
  const model = useMemo(() => Model.fromJson(json), [])
  const state = useCollabState(session)
  const factory = useCallback(
    (node: TabNode) => <MarkdownView session={session} component={node.getComponent() ?? ''} onLink={onLink} picture={picture} hidden={hidden} />,
    [session, onLink, picture, hidden],
  )

  return (
    <Stack sx={{ height: '100%', minHeight: 0 }}>
      <Box sx={{ position: 'relative', flexGrow: 1 }}>
        {state.loaded ? (
          <Layout model={model} factory={factory} />
        ) : (
          <Stack sx={{ height: '100%', alignItems: 'center', justifyContent: 'center' }}>
            <CircularProgress size={28} />
          </Stack>
        )}
      </Box>
      <MarkdownStatusBar state={state} />
    </Stack>
  )
}

// Tells the workbench context what this editor edits, its selected lines,
// and when the local user edits it
function useMarkdownSubject(tabId: string, object: MarkdownObject, session: CollabSession) {
  const state = useCollabState(session)
  const store = useWorkbenchContext()
  useWorkbenchSubject(
    tabId,
    { type: 'markdown', id: object.fileId, label: object.name, summary: object.helpText },
    { selection: state.selection ? { lines: state.selection } : undefined, dirty: state.saving || !!state.pending },
  )
  useEffect(() => {
    let last = 0
    const observer = (_: Y.YTextEvent, transaction: Y.Transaction) => {
      // Edits from a view carry its binding as origin; seeding, remote updates and tool edits do not count
      if (!transaction.local || transaction.origin == null || transaction.origin === 'tool' || Date.now() - last < 5000) return
      last = Date.now()
      store.touch(tabId, 'edited')
    }
    session.ytext.observe(observer)
    return () => session.ytext.unobserve(observer)
  }, [session, store, tabId])
}

// Edits a markdown file with everyone who has it open: Live Preview, Source
// and WYSIWYG views of the same document, autosaved by the server-elected writer
function MarkdownEditor({ object, registry, tabId }: EditorProps<MarkdownObject>) {
  const session = useCollabSession(object.fileId, object.readOnly)
  useMarkdownSubject(tabId, object, session)
  const state = useCollabState(session)
  useRenamed(registry, object, object.type, state.renamed, (to) => new MarkdownObject(object.fileId, to, object.type, fileTypes.find((t) => t.type === object.type)?.extension ?? '', object.readOnly))
  const { fileId, path } = object
  // A link to another file of the Volume, or to a heading of this one, stays in the workbench
  const onLink = useCallback(
    (href: string) => {
      const file = linkedFile(path, href)
      if (file) {
        openMarkdownAt(registry, file).catch((err: unknown) => log.fromError(err).With('file', file).error('cannot open the linked file'))
        return true
      }
      if (!href.startsWith('#')) return false
      const line = headingLine(session.ytext.toString(), href.slice(1))
      if (line) revealLines(fileId, line, line)
      return true
    },
    [fileId, path, registry, session],
  )
  const picture = useCallback(
    (url: string) => {
      const file = linkedPicture(path, url)
      return file && `${API_BASE}/kb/volumes/pictures/${addressOf(file)}`
    },
    [path],
  )
  // The documentation's list of guides leaves out those of applications that are not installed (forge 170j-12)
  const guides = useGuides(path.length === 3 && path[2] === 'index' ? path.slice(0, -1) : nowhere)
  return (
    <Stack sx={{ height: '100%', minHeight: 0 }}>
      <GuidesBar guides={guides} />
      <DeletedFile state={state} onClose={() => registry.close(tabId)} />
      <Box sx={{ flexGrow: 1, minHeight: 0 }}>
        <SessionLayout session={session} onLink={onLink} picture={picture} hidden={guides.hidden} />
      </Box>
    </Stack>
  )
}

export default MarkdownEditor
