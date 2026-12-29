import { useEffect, useState } from 'react'
import { Alert, Button, Dialog, DialogActions, DialogContent, DialogTitle, List, ListItem, ListItemText, Stack, Typography } from '@mui/material'
import { Tenants, type TenantRemoval } from '../../services/Tenants.ts'
import { useConfirmIdentity } from '../../session/secondStep/ConfirmIdentity.tsx'
import { TimeStamp } from '../../time/TimeStamp.tsx'
import { isDue } from './deleted.ts'

const nameOf = (r: TenantRemoval) => r.name || (r.personal ? 'A personal tenant' : `Tenant ${r.tenantId}`)

// How a deleted tenant stands, under its name
function Standing({ r }: { r: TenantRemoval }) {
  const day = (value: string | undefined) => <TimeStamp value={value} format="date" variant="body2" />
  if (r.state === 'done') return <>Removed {day(r.doneAt)}. Backups keep it until they run out.</>
  if (r.state === 'running' && r.problem) return <>Not all of it is removed yet: {r.problem} It is tried again by itself.</>
  if (r.state === 'running') return <>Being removed{r.step ? `: ${r.step}` : ''}</>
  if (r.ordered) return <>Removing it begins in a moment</>
  const people = r.people === undefined ? '' : ` · ${r.people} member${r.people === 1 ? '' : 's'}`
  if (r.personal && !r.own) return <>Deleted {day(r.deletedAt)}. {isDue(r) ? 'Its time is over; its data stays until it is removed.' : <>Only its person can bring it back, until {day(r.removeAt)}</>}</>
  if (!r.canRestore) return <>Deleted before deleted tenants could be brought back. Its data is still here until you remove it.</>
  return isDue(r)
    ? <>Deleted {day(r.deletedAt)}{people}. Kept for 60 days; its data stays until it is removed.</>
    : <>Deleted {day(r.deletedAt)}{people}. Can be brought back until {day(r.removeAt)}</>
}

// The deleted tenants (forge 88k-10): everybody's for a Super Administrator
// in Administration › Tenants, a person's own in their account. Each can be
// brought back until its data is being removed, which is asked for here and
// confirmed with a password or a passkey.
function DeletedTenants({ removals, onChange }: { removals: TenantRemoval[]; onChange: () => void }) {
  const [asking, setAsking] = useState<TenantRemoval>()
  const [error, setError] = useState<string>()
  const [done, setDone] = useState<string>()
  const [busy, setBusy] = useState(false)
  const { run, dialog } = useConfirmIdentity('remove its data')
  const moving = removals.some((r) => r.state === 'running' || (r.state === 'closed' && r.ordered))
  useEffect(() => {
    if (!moving) return
    const t = setInterval(onChange, 3000)
    return () => clearInterval(t)
  }, [moving, onChange])

  const act = async (work: () => Promise<unknown>, said: string) => {
    setBusy(true)
    setError(undefined)
    setDone(undefined)
    try {
      if (await run(work)) setDone(said)
    } catch (err) {
      setError((err as Error).message)
    } finally {
      setBusy(false)
      onChange()
    }
  }

  return (
    <Stack spacing={1}>
      <Typography variant="subtitle1" component="h3">Deleted tenants</Typography>
      {done && <Alert severity="success" onClose={() => setDone(undefined)}>{done}</Alert>}
      {error && <Alert severity="error" onClose={() => setError(undefined)}>{error}</Alert>}
      <List dense disablePadding aria-label="Deleted tenants">
        {removals.map((r) => (
          <ListItem key={r.tenantId} disableGutters sx={{ gap: 1, flexWrap: { xs: 'wrap', sm: 'nowrap' } }}>
            <ListItemText primary={nameOf(r)} secondary={<Standing r={r} />} slotProps={{ secondary: { component: 'div' } }} />
            {r.state === 'closed' && !r.ordered && (
              <Stack direction="row" spacing={1} sx={{ flexShrink: 0 }}>
                {r.canRestore && (
                  <Button size="small" variant="outlined" disabled={busy} aria-label={`Bring back ${nameOf(r)}`} onClick={() => void act(() => Tenants.restore(r.tenantId), `${nameOf(r)} is back, with its members and their roles.`)}>
                    Bring back
                  </Button>
                )}
                {r.canRemove && <Button size="small" color="error" disabled={busy} aria-label={`Remove the data of ${nameOf(r)} now`} onClick={() => setAsking(r)}>
                  Remove now…
                </Button>}
              </Stack>
            )}
          </ListItem>
        ))}
      </List>
      <Dialog open={!!asking} onClose={() => setAsking(undefined)} fullWidth maxWidth="sm">
        <DialogTitle>Remove everything in {asking && nameOf(asking)}?</DialogTitle>
        <DialogContent>
          <Typography variant="body2">
            Its records, files, documents, chats, mail and settings are removed for good. This cannot be undone, and nobody can bring it back afterwards. Backups made until now still hold it
            until they run out.
          </Typography>
        </DialogContent>
        <DialogActions>
          <Button onClick={() => setAsking(undefined)}>Cancel</Button>
          <Button
            color="error"
            variant="contained"
            onClick={() => {
              const r = asking
              setAsking(undefined)
              if (r) void act(() => Tenants.removeNow(r.tenantId), `Removing the data of ${nameOf(r)} begins in a moment.`)
            }}
          >
            Remove for good
          </Button>
        </DialogActions>
      </Dialog>
      {dialog}
    </Stack>
  )
}

export default DeletedTenants
