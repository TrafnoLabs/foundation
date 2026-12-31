// feedback.action and feedback.status (forge 68n-1): the button that opens
// the panel making a post a task, and the chip of how what a post became
// stands. The panel is the workbench's, so the button draws nothing in the
// guest client, and the chip is only a chip there. feedback.crm (forge
// 68n-2) is the button that adds a post to the reader's own CRM, and
// feedback.ticket (forge 60d-2) the one that makes it a support ticket, and
// feedback.triage (forge 68n-3) what the space's triage agent proposes.

import { useState } from 'react'
import { Button, Chip, CircularProgress, Paper, Stack, Typography } from '@mui/material'
import type { RendererProps } from '../../points.ts'
import { crmNoteId, Feedback, openFeedback, statusColors, statusLabels, useFeedbackPanel, type FeedbackDuplicate, type FeedbackStatus } from '../../../feedback/feedback.ts'
import { useCan } from '../../../session/permissions.ts'
import { useSession } from '../../../session/session.ts'
import { useLiveTenant, useQuery } from '../../../live/useQuery.ts'
import { openWorkbenchLink } from '../../../workbench/links.ts'
import { useCompact } from '../../compact.ts'
import { useUiHost } from '../../UiHostContext.ts'
import { NamedIcon } from '../mui/icons.tsx'

const str = (v: unknown) => (v === undefined || v === null ? '' : String(v))

export function FeedbackAction(p: RendererProps) {
  const tenant = useLiveTenant()
  const compact = useCompact()
  const message = str(p.props.message)
  if (!useFeedbackPanel() || !message) return null
  return (
    <Button sx={compact ? { minHeight: 44 } : undefined} startIcon={<NamedIcon name="task_alt" />} onClick={() => openFeedback({ message, tenant })}>
      {p.props.status ? 'Tasks…' : 'Make a task'}
    </Button>
  )
}

// Its words say when the post is a note already: the note has an id of the
// post's in the reader's own tenant, and its record is followed there. Then
// it opens the contact.
export function FeedbackCrm(p: RendererProps) {
  const tenant = useLiveTenant()
  const compact = useCompact()
  const session = useSession()
  const can = useCan()
  const { registry } = useUiHost()
  const message = str(p.props.message)
  const own = session.account?.tenantId || '1'
  const on = (entity: string) => `tenant:${own}/app:crm/entity:${entity}`
  const may = useFeedbackPanel() && !!message && can('record.create', on('crmContact')) && can('record.create', on('crmActivity'))
  const note = useQuery<{ contact?: string } | null>(may && p.props.quiet !== true ? 'records.get' : undefined, { entity: 'crmActivity', id: crmNoteId({ message, tenant }, own) }, { tenant: '' })
  if (!may) return null
  const contact = str(note.data?.contact)
  const open = () => (contact && registry ? void openWorkbenchLink(registry, `workbench:crmContact/${contact}`) : openFeedback({ message, tenant, into: 'crm' }))
  return (
    <Button sx={compact ? { minHeight: 44 } : undefined} startIcon={<NamedIcon name="contacts" />} onClick={open}>
      {note.data ? 'In CRM' : 'Add to CRM'}
    </Button>
  )
}

// For those who open tickets in their own tenant's support desk
export function FeedbackTicket(p: RendererProps) {
  const tenant = useLiveTenant()
  const compact = useCompact()
  const session = useSession()
  const can = useCan()
  const message = str(p.props.message)
  if (!useFeedbackPanel() || !message || !can('record.create', `tenant:${session.account?.tenantId || '1'}/app:support/entity:supTicket`)) return null
  return (
    <Button sx={compact ? { minHeight: 44 } : undefined} startIcon={<NamedIcon name="support_agent" />} onClick={() => openFeedback({ message, tenant, into: 'ticket' })}>
      Make a ticket
    </Button>
  )
}

export function FeedbackStatusChip(p: RendererProps) {
  const tenant = useLiveTenant()
  const panel = useFeedbackPanel()
  const message = str(p.props.message)
  const status = str(p.props.status) as FeedbackStatus
  if (!statusLabels[status]) return null
  const open = panel && p.props.can === true && message ? () => openFeedback({ message, tenant }) : undefined
  return <Chip size="small" variant="outlined" label={statusLabels[status]} color={statusColors[status]} onClick={open} data-feedback-status={status} />
}

interface Triage {
  state?: string
  title?: string
  kind?: string | null
  priority?: string
  summary?: string
  duplicates?: FeedbackDuplicate[]
  at?: string
}

// A check that has not answered for this long is not coming; the panel can
// ask again
const checkFor = 3 * 60 * 1000

// What the agent proposes for a post, until someone accepts or dismisses it
export function FeedbackTriageCard(p: RendererProps) {
  const tenant = useLiveTenant()
  const compact = useCompact()
  const panel = useFeedbackPanel()
  const [error, setError] = useState('')
  const [busy, setBusy] = useState(false)
  const [now] = useState(() => Date.now())
  const message = str(p.props.message)
  const t = (p.props.proposal ?? {}) as Triage
  if (!panel || !message) return null
  if (t.state === 'checking' && now - Date.parse(str(t.at)) < checkFor) {
    return (
      <Stack direction="row" spacing={1} sx={{ alignItems: 'center', py: 0.5 }}>
        <CircularProgress size={14} />
        <Typography variant="body2" color="text.secondary">Checking what this repeats…</Typography>
      </Stack>
    )
  }
  if (t.state !== 'proposed') return null
  const dismiss = async () => {
    setBusy(true)
    setError('')
    try {
      await Feedback.dismiss({ message, tenant })
    } catch (e) {
      setError((e as Error).message)
    } finally {
      setBusy(false)
    }
  }
  const size = compact ? { minHeight: 44 } : undefined
  return (
    <Paper variant="outlined" sx={{ p: 1.5, my: 1 }} data-feedback-triage={message}>
      <Stack spacing={0.75}>
        <Stack direction="row" spacing={1} useFlexGap sx={{ alignItems: 'center', flexWrap: 'wrap' }}>
          <NamedIcon name="auto_awesome" />
          <Typography variant="caption" color="text.secondary">Proposed task, seen by moderators only</Typography>
          {t.kind && <Chip size="small" variant="outlined" label={capital(t.kind)} />}
          {t.priority && <Chip size="small" variant="outlined" label={`${capital(t.priority)} priority`} color={t.priority === 'urgent' ? 'error' : t.priority === 'high' ? 'warning' : 'default'} />}
        </Stack>
        <Typography variant="subtitle2" sx={{ overflowWrap: 'anywhere' }}>{str(t.title)}</Typography>
        {t.summary && <Typography variant="body2" color="text.secondary" sx={{ overflowWrap: 'anywhere' }}>{t.summary}</Typography>}
        {(t.duplicates ?? []).map((d) => (
          <Typography key={`${d.where}/${d.id}`} variant="body2" sx={{ overflowWrap: 'anywhere' }}>
            <b>{d.same ? 'The same as' : 'Related to'}</b> {d.where === 'task' ? `${d.ref} ${d.title}${d.status === 'done' ? ' (done)' : ''}` : `the post “${d.title}”`}{d.why ? `: ${d.why}` : ''}
          </Typography>
        ))}
        {error && <Typography variant="body2" color="error">{error}</Typography>}
        <Stack direction="row" spacing={1}>
          <Button size="small" variant="contained" sx={size} disabled={busy} onClick={() => openFeedback({ message, tenant })}>Accept…</Button>
          <Button size="small" sx={size} disabled={busy} onClick={() => void dismiss()}>Dismiss</Button>
        </Stack>
      </Stack>
    </Paper>
  )
}

const capital = (s: string) => s.charAt(0).toUpperCase() + s.slice(1)
