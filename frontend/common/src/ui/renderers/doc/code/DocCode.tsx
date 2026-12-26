// doc.code (forge 23e-4b): a record's text field as code in Monaco, edited
// together. The field's room (Collab.openDoc, kind record) is joined as
// doc.markdown joins it, and bound to Monaco with y-monaco as the Markdown
// editor's Source view is; the room's writer saves the field. markers are
// drawn as Monaco markers; diffWith shows a read-only diff in its place.

import '../../../../editors/markdown/source/monacoSetup.ts'
import { useEffect, useRef, useState } from 'react'
import Editor, { DiffEditor, type OnMount } from '@monaco-editor/react'
import * as monaco from 'monaco-editor'
import { Alert, Box, Stack, Tooltip, Typography } from '@mui/material'
import { MonacoBinding } from 'y-monaco'
import { Collab } from '../../../../services/Collab.ts'
import { useCollabSession, useCollabState } from '../../../../editors/markdown/collab/useCollabSession.ts'
import { useRemoteCursorStyles } from '../../../../editors/markdown/source/remoteCursors.ts'
import type { RendererProps } from '../../../points.ts'
import { toMarkers } from './codeMarkers.ts'
import { useMonacoTheme } from '../../../../theme/useMonacoTheme.ts'

type MonacoEditor = Parameters<OnMount>[0]
type Room = { fileId: string; readOnly: boolean } | { error: string }

const str = (v: unknown) => (v === undefined || v === null ? '' : String(v))

export function DocCode(p: RendererProps) {
  const entity = str(p.props.entity)
  const id = str(p.props.id)
  const field = str(p.props.field)
  const [room, setRoom] = useState<Room>()
  const [attempt, setAttempt] = useState(0)
  useEffect(() => {
    if (!entity || !id || !field) return
    let alive = true
    Collab.openDoc({ kind: 'record', ref: { entity, id, field } })
      .then((r) => alive && setRoom(r.fileId ? { fileId: r.fileId, readOnly: !!r.readOnly } : { error: r.message ?? 'cannot open' }))
      .catch((e: Error) => alive && setRoom({ error: e.message }))
    return () => {
      alive = false
    }
  }, [entity, id, field, attempt])
  const height = typeof p.props.height === 'number' ? p.props.height : 480
  if (!entity || !id || !field) return <Typography variant="body2" color="text.secondary">Save the record to edit this together.</Typography>
  if (!room) return <Box sx={{ height }} />
  if ('error' in room) return <Alert severity="error" variant="outlined">{room.error}</Alert>
  return (
    <CodeEditor key={room.fileId} fileId={room.fileId} readOnly={room.readOnly || !!p.props.readOnly} p={p} height={height}
      onClosed={() => setTimeout(() => setAttempt((a) => a + 1), 500)} />
  )
}

function CodeEditor({ fileId, readOnly, p, height, onClosed }: { fileId: string; readOnly: boolean; p: RendererProps; height: number; onClosed(): void }) {
  const diffWith = typeof p.props.diffWith === 'string' ? p.props.diffWith : undefined
  const session = useCollabSession(fileId, readOnly || diffWith !== undefined)
  const state = useCollabState(session)
  const [editor, setEditor] = useState<MonacoEditor>()
  const language = str(p.props.language) || 'shell'
  useRemoteCursorStyles(session.awareness)

  // The editor bound to the shared text
  useEffect(() => {
    const model = editor?.getModel()
    if (!editor || !model) return
    const binding = new MonacoBinding(session.ytext, model, new Set([editor]), session.awareness)
    return () => binding.destroy()
  }, [editor, session])

  // The findings as markers, again whenever they or the model change
  const markersKey = JSON.stringify(p.props.markers ?? [])
  useEffect(() => {
    const model = editor?.getModel()
    if (!model) return
    monaco.editor.setModelMarkers(model, 'doc.code', toMarkers(JSON.parse(markersKey)))
    return () => {
      if (!model.isDisposed()) monaco.editor.setModelMarkers(model, 'doc.code', [])
    }
  }, [editor, markersKey])

  // The text as it is now, for the diff
  const [text, setText] = useState(() => session.ytext.toString())
  useEffect(() => {
    if (diffWith === undefined) return
    const update = () => setText(session.ytext.toString())
    update()
    session.ytext.observe(update)
    return () => session.ytext.unobserve(update)
  }, [session, diffWith])

  // replace {text, n}: the whole text replaced once per new n, in one
  // transaction, so it saves and undoes as one change. The n seen when the
  // editor opened is taken as done, so opening again replaces nothing.
  const replace = p.props.replace as { text?: unknown; n?: unknown } | undefined
  const replaceN = replace && typeof replace.n === 'number' ? replace.n : undefined
  const replaceText = replace && typeof replace.text === 'string' ? replace.text : undefined
  const doneN = useRef(replaceN)
  useEffect(() => {
    if (replaceN === undefined || replaceN === doneN.current || replaceText === undefined) return
    if (!state.loaded || readOnly || diffWith !== undefined) return
    doneN.current = replaceN
    const y = session.ytext
    if (y.toString() === replaceText) return
    y.doc?.transact(() => {
      y.delete(0, y.length)
      y.insert(0, replaceText)
    })
  }, [replaceN, replaceText, state.loaded, readOnly, diffWith, session])

  const closedRef = useRef(onClosed)
  closedRef.current = onClosed
  useEffect(() => {
    if (state.status === 'closed') closedRef.current()
  }, [state.status])

  const locked = readOnly || !state.loaded || state.status === 'closed'
  const monacoTheme = useMonacoTheme()
  const label = str(p.props.label) || undefined
  return (
    <Box sx={{ border: 1, borderColor: 'divider', borderRadius: 1, bgcolor: 'background.paper', overflow: 'hidden', ...(p.props.sx as object) }} data-doc-code={fileId} aria-label={label}>
      <Box sx={{ height }}>
        {diffWith !== undefined ? (
          <DiffEditor
            language={language}
            original={diffWith}
            modified={text}
            theme={monacoTheme}
            originalModelPath={`inmemory://code/${fileId}.base`}
            modifiedModelPath={`inmemory://code/${fileId}.diff`}
            keepCurrentOriginalModel
            keepCurrentModifiedModel
            options={{ readOnly: true, originalEditable: false, minimap: { enabled: false }, automaticLayout: true, scrollBeyondLastLine: false, renderSideBySide: true }}
          />
        ) : (
          <Editor
            language={language}
            path={`inmemory://code/${fileId}`}
            theme={monacoTheme}
            onMount={setEditor}
            options={{ minimap: { enabled: false }, automaticLayout: true, scrollBeyondLastLine: false, tabSize: 2, readOnly: locked, ariaLabel: label }}
          />
        )}
      </Box>
      <Stack direction="row" spacing={1} sx={{ px: 1, py: 0.25, borderTop: 1, borderColor: 'divider', alignItems: 'center' }}>
        <Typography variant="caption" color={state.saveError ? 'error' : 'text.secondary'} sx={{ flex: 1 }} data-doc-status>
          {diffWith !== undefined ? 'Comparing: left is the built-in, right is this script' : statusText(state.status, readOnly, state.saving, state.saveError, state.lastSavedAt)}
        </Typography>
        {state.peers.map((peer) => (
          <Tooltip key={peer.clientId} title={peer.name}>
            <Box sx={{ width: 10, height: 10, borderRadius: '50%', bgcolor: peer.color }} />
          </Tooltip>
        ))}
      </Stack>
    </Box>
  )
}

function statusText(status: string, readOnly: boolean, saving: boolean, error?: string, savedAt?: number): string {
  if (status === 'offline') return 'Offline: changes are kept and sent when the connection returns'
  if (status === 'connecting' || status === 'syncing') return 'Connecting…'
  if (readOnly) return 'Read-only'
  if (error) return error
  if (saving) return 'Saving…'
  if (savedAt) return 'Saved'
  return ''
}

export default DocCode
