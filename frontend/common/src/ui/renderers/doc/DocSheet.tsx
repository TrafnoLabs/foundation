// doc.sheet (forge 80a-3): a record's sheet field, a workbook edited
// together in the field's collaboration room and saved with record.update
// by the room's writer.

import { useEffect, useRef, useState } from 'react'
import { Alert, Box, Typography } from '@mui/material'
import { Collab } from '../../../services/Collab.ts'
import { useCollabSession, useCollabState } from '../../../editors/markdown/collab/useCollabSession.ts'
import { sheetContent } from '../../../editors/sheet/content.ts'
import { SheetView, type SheetSelection } from '../../../editors/sheet/SheetView.tsx'
import { useUiHost } from '../../UiHostContext.ts'
import type { RendererProps } from '../../points.ts'

const str = (v: unknown) => (v === undefined || v === null ? '' : String(v))

export interface SheetFieldProps {
  entity: string
  id: string
  field: string
  toolbar?: boolean
  quiet?: boolean
  height?: number
  disabled?: boolean
  label?: string
  onSaved?(at: number): void
  onSelection?(s: SheetSelection): void
}

export default function DocSheet(p: RendererProps) {
  const now = useRef(p)
  now.current = p
  return (
    <SheetField entity={str(p.props.entity)} id={str(p.props.id)} field={str(p.props.field)} toolbar={p.props.toolbar !== false} quiet={!!p.props.quiet}
      height={p.props.height as number | undefined} disabled={!!p.props.disabled} label={str(p.props.label) || undefined}
      onSaved={(at) => now.current.handles('saved') && now.current.emit('saved', { at })}
      onSelection={(s) => now.current.handles('selection') && now.current.emit('selection', { ...s })} />
  )
}

type Room = { fileId: string; readOnly: boolean } | { error: string }

export function SheetField(p: SheetFieldProps) {
  const { entity, id, field } = p
  const { tenant } = useUiHost()
  const [room, setRoom] = useState<Room>()
  const [attempt, setAttempt] = useState(0)
  useEffect(() => {
    if (!entity || !id || !field) return
    let alive = true
    Collab.openDoc({ kind: 'record', ref: { entity, id, field }, ...(tenant ? { tenant } : {}) })
      .then((r) => alive && setRoom(r.fileId ? { fileId: r.fileId, readOnly: !!r.readOnly } : { error: r.message ?? 'cannot open' }))
      .catch((e: Error) => alive && setRoom({ error: e.message }))
    return () => {
      alive = false
    }
  }, [entity, id, field, attempt, tenant])
  if (!entity || !id || !field) return <Typography variant="body2" color="text.secondary">Save the record to edit this together.</Typography>
  if (!room) return <Box sx={{ minHeight: p.height ?? 200, height: p.height ? undefined : '100%' }} />
  if ('error' in room) return <Alert severity="error" variant="outlined">{room.error}</Alert>
  return (
    <Open key={room.fileId} room={room} p={p}
      // A dropped room (the server restarted, or the room emptied) is opened again
      onClosed={() => setTimeout(() => setAttempt((a) => a + 1), 500)} />
  )
}

function Open({ room, p, onClosed }: { room: { fileId: string; readOnly: boolean }; p: SheetFieldProps; onClosed(): void }) {
  const { dry } = useUiHost()
  const readOnly = room.readOnly || !!p.disabled || !!dry
  const session = useCollabSession(room.fileId, readOnly, sheetContent)
  const state = useCollabState(session)
  const now = useRef({ onClosed, onSaved: p.onSaved })
  now.current = { onClosed, onSaved: p.onSaved }
  useEffect(() => {
    if (state.status === 'closed') now.current.onClosed()
  }, [state.status])
  useEffect(() => {
    if (state.lastSavedAt) now.current.onSaved?.(state.lastSavedAt)
  }, [state.lastSavedAt])
  return <SheetView session={session} readOnly={readOnly} label={p.label} toolbar={p.toolbar} quiet={p.quiet} maxHeight={p.height} onSelection={p.onSelection} />
}
