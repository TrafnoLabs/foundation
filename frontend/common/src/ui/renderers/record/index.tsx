// The renderers of the starter library's primitives (forge 04e): the
// record.* family, presence.avatars, mui.breadcrumbs and connection.form

import { useEffect, useRef, useSyncExternalStore, type ComponentType } from 'react'
import { Breadcrumbs, Link, Typography } from '@mui/material'
import { live } from '../../../live/LiveConnection.ts'
import { PresenceAvatars } from '../../../live/PresenceAvatars.tsx'
import type { PresentUser } from '../../../live/usePresence.ts'
import type { RendererProps } from '../../points.ts'
import { useUiHost } from '../../UiHostContext.ts'
import { RecordFieldEditor } from './FieldEditor.tsx'
import { RecordFieldValue } from './FieldValue.tsx'
import { RecordForm } from './RecordForm.tsx'
import { ConnectionForm } from '../connectors/ConnectionForm.tsx'

const str = (v: unknown) => (v === undefined || v === null ? '' : String(v))

// presence.avatars: who is in an object, from its users prop (a presence:
// binding); with join, this window is in that object while it is shown
// (with state, forge 07o: what this window is doing there, merged with
// what other parts of the page say)
function PresenceAvatarsRenderer(p: RendererProps) {
  const join = str(p.props.join)
  const stateKey = JSON.stringify(p.props.state ?? {})
  const held = useRef<ReturnType<typeof live.holdPresence>>(undefined)
  // in the tenant the page runs in (a guest's page, forge 68g-2)
  const { tenant, dry } = useUiHost()
  useEffect(() => {
    if (!join || dry) return
    held.current = live.holdPresence(join, JSON.parse(stateKey), tenant)
    return () => {
      held.current?.release()
      held.current = undefined
    }
    // the state follows below without leaving and joining again
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [join, tenant, dry])
  useEffect(() => held.current?.update(JSON.parse(stateKey)), [stateKey])
  const me = useSyncExternalStore((l) => live.onStatus(l), () => live.getHello()?.connection)
  const users = ((p.props.users as PresentUser[] | undefined) ?? []).filter((u) => p.props.self || u.connection !== me)
  return <PresenceAvatars users={users} max={(p.props.max as number) ?? 5} />
}

interface Crumb {
  label: string
  id?: string
}

function MuiBreadcrumbs(p: RendererProps) {
  const items = (p.props.items as Crumb[] | undefined) ?? []
  return (
    <Breadcrumbs aria-label="breadcrumbs">
      {items.map((c, i) =>
        i === items.length - 1 ? (
          <Typography key={i} variant="body2" color="text.primary">{c.label}</Typography>
        ) : (
          <Link key={i} component="button" variant="body2" underline="hover" color="inherit" onClick={() => p.emit('navigate', { id: c.id ?? c.label, index: i })}>
            {c.label}
          </Link>
        ),
      )}
    </Breadcrumbs>
  )
}

export const starterRenderers: Record<string, ComponentType<RendererProps>> = {
  'record.fieldEditor': RecordFieldEditor,
  'record.fieldValue': RecordFieldValue,
  'record.form': RecordForm,
  'presence.avatars': PresenceAvatarsRenderer,
  'mui.breadcrumbs': MuiBreadcrumbs,
  'connection.form': ConnectionForm,
}
