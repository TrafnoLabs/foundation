// The panel that makes a message a ticket of the reader's own support desk
// (forge 60d-2): who asked and what, and what the ticket starts with. From
// then on the message's thread is the ticket's conversation. Mounted by
// FeedbackPanel.

import { useEffect, useRef, useState } from 'react'
import {
  Alert, Button, Checkbox, Chip, CircularProgress, Dialog, DialogActions, DialogContent, DialogTitle, FormControlLabel, Link, MenuItem, Stack, TextField, Typography,
} from '@mui/material'
import type { EditorRegistry } from '../pages/workbench/EditorRegistry.ts'
import { useFormFactor } from '../ui/formFactor.ts'
import { openWorkbenchLink } from '../workbench/links.ts'
import { Feedback, openFeedback, statusColors, statusLabels, type FeedbackPost, type TicketView } from './feedback.ts'

const priorities = ['low', 'normal', 'high', 'urgent']

export function TicketPanel({ post, registry }: { post: FeedbackPost; registry: EditorRegistry }) {
  const compact = useFormFactor() === 'phone'
  const [view, setView] = useState<TicketView>()
  const [error, setError] = useState('')
  const [busy, setBusy] = useState(false)
  const [subject, setSubject] = useState('')
  const [team, setTeam] = useState('')
  const [priority, setPriority] = useState('normal')
  const [mine, setMine] = useState(false)
  const filled = useRef(false)

  const show = (v: TicketView) => {
    setView(v)
    if (filled.current) return
    filled.current = true
    setSubject(v.title)
  }
  useEffect(() => {
    const stop = new AbortController()
    Feedback.ticketLook(post, stop.signal).then(show, (e: Error) => { if (!stop.signal.aborted) setError(e.message) })
    return () => stop.abort()
  }, [post])

  const close = () => openFeedback(undefined)
  const run = async (fn: () => Promise<unknown>) => {
    setBusy(true)
    setError('')
    try {
      await fn()
      show(await Feedback.ticketLook(post))
    } catch (e) {
      setError((e as Error).message)
    } finally {
      setBusy(false)
    }
  }
  const open = (ticket: string) => {
    void openWorkbenchLink(registry, `workbench:supTicket/${ticket}`)
    close()
  }

  const ticket = view?.ticket
  const may = !!view?.support && view.mayOpen && !ticket
  return (
    <Dialog open onClose={() => !busy && close()} fullWidth maxWidth="sm" fullScreen={compact} data-feedback-ticket={post.message}>
      <DialogTitle>{ticket ? 'A support ticket' : 'Make a ticket'}</DialogTitle>
      <DialogContent>
        <Stack spacing={2} sx={{ pt: 1 }}>
          {error && <Alert severity="error" onClose={() => setError('')}>{error}</Alert>}
          {!view && !error && <CircularProgress size={24} />}
          {view && !view.support && <Alert severity="info">Install Support in your own workspace to make tickets from messages.</Alert>}
          {view?.support && !view.mayOpen && !ticket && <Alert severity="info">Your role in Support does not open tickets.</Alert>}
          {ticket && (
            <>
              <Stack direction="row" spacing={1} sx={{ alignItems: 'center' }}>
                <Link component="button" type="button" variant="body2" underline="hover" onClick={() => open(ticket.id)} noWrap sx={{ flex: 1, minWidth: 0, textAlign: 'left' }}>
                  {`${ticket.ref} ${ticket.title}`}
                </Link>
                <Chip size="small" variant="outlined" label={statusLabels[ticket.status] ?? ticket.status} color={statusColors[ticket.status] ?? 'default'} />
              </Stack>
              <Typography variant="body2" color="text.secondary">
                The thread under this message is the ticket’s conversation. What you reply on the ticket is posted here as you, and what is said here comes to the ticket.
              </Typography>
            </>
          )}
          {may && (
            <>
              <Stack spacing={0.5} sx={{ borderLeft: 3, borderColor: 'divider', pl: 1.5 }}>
                <Typography variant="body2" sx={{ overflowWrap: 'anywhere' }}>
                  <b>{view.poster.name || 'Someone in chat'}</b>{view.poster.email ? ` · ${view.poster.email}` : ''}
                </Typography>
                <Typography variant="body2" color="text.secondary" sx={{ overflowWrap: 'anywhere' }}>{view.excerpt || view.title}</Typography>
              </Stack>
              <TextField label="Subject" value={subject} onChange={(e) => setSubject(e.target.value)} size="small" fullWidth />
              <Stack direction="row" spacing={2} useFlexGap sx={{ flexWrap: 'wrap' }}>
                {view.teams.length > 0 && (
                  <TextField select label="Team" value={team} onChange={(e) => setTeam(e.target.value)} size="small" sx={{ minWidth: 180, flex: 1 }}>
                    <MenuItem value="">No team</MenuItem>
                    {view.teams.map((t) => <MenuItem key={t.id} value={t.id}>{t.name}</MenuItem>)}
                  </TextField>
                )}
                <TextField select label="Priority" value={priority} onChange={(e) => setPriority(e.target.value)} size="small" sx={{ minWidth: 130 }}>
                  {priorities.map((p) => <MenuItem key={p} value={p}>{p[0].toUpperCase() + p.slice(1)}</MenuItem>)}
                </TextField>
              </Stack>
              <FormControlLabel control={<Checkbox size="small" checked={mine} onChange={(e) => setMine(e.target.checked)} />} label="Give it to me" />
              <Typography variant="body2" color="text.secondary">
                Replies on the ticket are posted in this message’s thread as whoever writes them. What is said there, from now on and since the message, comes to the ticket.
              </Typography>
            </>
          )}
          {(may || ticket) && !view.member && (
            <Alert severity="info">You are not in {view.channel ? `#${view.channel}` : 'this channel'}. Join it before you reply on the ticket, or the reply cannot be posted here.</Alert>
          )}
        </Stack>
      </DialogContent>
      <DialogActions>
        {ticket && view.mayOpen && <Button color="inherit" onClick={() => void run(() => Feedback.unlink(post, ticket.id))} disabled={busy}>Unlink</Button>}
        <Button onClick={close} disabled={busy}>{ticket ? 'Close' : 'Cancel'}</Button>
        {ticket && <Button variant="contained" onClick={() => open(ticket.id)} disabled={busy}>Open ticket</Button>}
        {may && (
          <Button variant="contained" onClick={() => void run(() => Feedback.makeTicket(post, { subject, team, priority, mine }))} disabled={busy || !subject.trim()}
            startIcon={busy ? <CircularProgress size={16} color="inherit" /> : undefined}>
            Make ticket
          </Button>
        )}
      </DialogActions>
    </Dialog>
  )
}
