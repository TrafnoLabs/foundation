import { useCallback, useEffect, useState } from 'react'
import {
  Alert, Button, Chip, Dialog, DialogActions, DialogContent, DialogTitle, ListItemText, Stack, Table, TableBody, TableCell, TableContainer, TableHead, TableRow, TextField, Typography,
} from '@mui/material'
import { Invitations, type Invitation, type InvitationStatus } from '../../services/Invitations.ts'
import ListSearchBox from '../../search/ListSearchBox.tsx'
import { useListSearch } from '../../search/useListSearch.ts'

const statuses: Record<InvitationStatus, { label: string; color: 'default' | 'info' | 'success' | 'warning' | 'error' }> = {
  settingUp: { label: 'Setting up', color: 'info' },
  failed: { label: 'Setup failed', color: 'error' },
  invited: { label: 'Invited', color: 'default' },
  accepted: { label: 'Accepted', color: 'success' },
  expired: { label: 'Expired', color: 'warning' },
  cancelled: { label: 'Cancelled', color: 'default' },
}

const day = (t: string) => new Date(t).toLocaleDateString(undefined, { dateStyle: 'medium' })

function detail(i: Invitation): string {
  if (i.status === 'settingUp') return i.error ? `${i.error}. Trying again soon.` : (i.step ?? '')
  if (i.status === 'failed') return i.error ?? ''
  if (i.status === 'accepted' && i.acceptedAt) return day(i.acceptedAt)
  if (i.status !== 'invited') return ''
  const mail = i.mailError ? `The email was not sent: ${i.mailError}` : i.mailedAt ? `Emailed ${day(i.mailedAt)}` : 'Not emailed'
  return `${mail}. The link works until ${day(i.expiresAt)}.`
}

function LinkDialog({ of, url, onClose }: { of: Invitation; url: string; onClose: () => void }) {
  const [copied, setCopied] = useState(false)
  return (
    <Dialog open onClose={onClose} fullWidth maxWidth="sm">
      <DialogTitle>Link for {of.name || of.email}</DialogTitle>
      <DialogContent>
        <Stack spacing={2} sx={{ pt: 1 }}>
          <TextField label="Invitation link" value={url} onFocus={(e) => e.target.select()} slotProps={{ input: { readOnly: true } }} />
          <Typography variant="body2" color="text.secondary">Send it only to {of.email}: whoever opens it first can take the tenant.</Typography>
        </Stack>
      </DialogContent>
      <DialogActions>
        <Button onClick={onClose}>Close</Button>
        <Button variant="contained" onClick={() => void navigator.clipboard.writeText(url).then(() => setCopied(true), () => setCopied(false))}>{copied ? 'Copied' : 'Copy'}</Button>
      </DialogActions>
    </Dialog>
  )
}

function CancelDialog({ of, onClose, onRun }: { of: Invitation; onClose: () => void; onRun: () => void }) {
  return (
    <Dialog open onClose={onClose}>
      <DialogTitle>Cancel {of.name || of.email}'s invitation?</DialogTitle>
      <DialogContent>
        <Typography variant="body2">Their link stops working and the tenant {of.tenantName} is deleted, with anything put in it. If others are in it already, it stays.</Typography>
      </DialogContent>
      <DialogActions>
        <Button onClick={onClose}>Keep it</Button>
        <Button variant="contained" color="error" onClick={onRun}>Cancel invitation</Button>
      </DialogActions>
    </Dialog>
  )
}

// The invitations sent, newest first (forge 88g). A setup runs on the
// server, so the list is read again while one does.
export default function InvitationsTab({ onChanged }: { onChanged: () => void }) {
  const [list, setList] = useState<Invitation[]>()
  const [error, setError] = useState<string>()
  const [said, setSaid] = useState<string>()
  const [busy, setBusy] = useState(false)
  const [link, setLink] = useState<{ of: Invitation; url: string }>()
  const [cancelling, setCancelling] = useState<Invitation>()

  const load = useCallback(() => Invitations.list().then((r) => setList(r.invitations), (err: Error) => setError(err.message)), [])
  const { shown, needed, box } = useListSearch(list ?? [], (i) => ({ id: i.id, title: i.name || i.email, keywords: i.email, text: `${i.tenantName} ${statuses[i.status].label} ${i.invitedBy ?? ''}` }))
  const settingUp = !!list?.some((i) => i.status === 'settingUp')
  useEffect(() => {
    void load()
    const timer = setInterval(() => void load(), settingUp ? 2000 : 20000)
    return () => clearInterval(timer)
  }, [load, settingUp])

  const run = async (work: () => Promise<string | undefined>) => {
    setBusy(true)
    setError(undefined)
    setSaid(undefined)
    try {
      setSaid(await work())
    } catch (err) {
      setError((err as Error).message)
    }
    setBusy(false)
    void load()
  }
  const cancel = (i: Invitation) =>
    run(async () => {
      setCancelling(undefined)
      const r = await Invitations.cancel(i.id)
      onChanged()
      return r.tenantKept ? `The invitation is cancelled. ${i.tenantName} stays, since others are in it.` : `The invitation is cancelled and ${i.tenantName} is deleted.`
    })

  return (
    <Stack sx={{ flex: 1, minHeight: 0 }}>
      {error && <Alert severity="error" onClose={() => setError(undefined)} sx={{ m: 1 }}>{error}</Alert>}
      {said && <Alert severity="success" onClose={() => setSaid(undefined)} sx={{ m: 1 }}>{said}</Alert>}
      {list?.length === 0 && <Typography color="text.secondary" sx={{ p: 2 }}>No one is invited yet. Invite someone to give them a tenant of their own, set up for them.</Typography>}
      {needed && <ListSearchBox {...box} label="Search invitations" sx={{ p: 1, maxWidth: 420 }} />}
      {!!list?.length && (
        <TableContainer sx={{ flex: 1, minHeight: 0 }}>
          <Table size="small" stickyHeader aria-label="Invitations">
            <TableHead>
              <TableRow>
                <TableCell>Person</TableCell>
                <TableCell>Tenant</TableCell>
                <TableCell>Status</TableCell>
                <TableCell>Invited</TableCell>
                <TableCell />
              </TableRow>
            </TableHead>
            <TableBody>
              {shown.map((i) => {
                const open = i.status === 'invited' || i.status === 'expired'
                return (
                  <TableRow key={i.id} hover>
                    <TableCell><ListItemText primary={i.name || i.email} secondary={i.name ? i.email : undefined} sx={{ my: 0 }} /></TableCell>
                    <TableCell>{i.tenantName}</TableCell>
                    <TableCell>
                      <Chip size="small" color={statuses[i.status].color} label={statuses[i.status].label} />
                      <Typography variant="body2" color="text.secondary">{detail(i)}</Typography>
                    </TableCell>
                    <TableCell>{day(i.createdAt)}{i.invitedBy && ` by ${i.invitedBy}`}</TableCell>
                    <TableCell align="right" sx={{ whiteSpace: 'nowrap' }}>
                      {i.status === 'failed' && <Button size="small" disabled={busy} onClick={() => void run(async () => void (await Invitations.retry(i.id)))}>Try again</Button>}
                      {i.status === 'invited' && !i.personal && (
                        <Button size="small" disabled={busy} onClick={() => void run(async () => void setLink({ of: i, url: (await Invitations.link(i.id)).url }))}>Copy link</Button>
                      )}
                      {open && (
                        <Button size="small" disabled={busy} onClick={() => void run(async () => (await Invitations.send(i.id), `Emailed ${i.email}.`))}>{i.mailedAt ? 'Send again' : 'Send email'}</Button>
                      )}
                      {(open || i.status === 'failed' || i.status === 'settingUp') && <Button size="small" color="error" disabled={busy} onClick={() => setCancelling(i)}>Cancel</Button>}
                    </TableCell>
                  </TableRow>
                )
              })}
            </TableBody>
          </Table>
        </TableContainer>
      )}
      {link && <LinkDialog {...link} onClose={() => setLink(undefined)} />}
      {cancelling && <CancelDialog of={cancelling} onClose={() => setCancelling(undefined)} onRun={() => void cancel(cancelling)} />}
    </Stack>
  )
}
