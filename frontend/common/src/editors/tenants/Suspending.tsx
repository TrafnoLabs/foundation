import { useState } from 'react'
import { Alert, Button, Dialog, DialogActions, DialogContent, DialogTitle, Stack, TextField, Typography } from '@mui/material'
import { Tenants, type TenantSummary, type TenantSuspension } from '../../services/Tenants.ts'
import { TimeStamp } from '../../time/TimeStamp.tsx'

// Suspending a tenant and lifting it (forge 88k-5): both say what happens,
// and keep who did it and why.
export function SuspendDialog({ tenant, lift, onClose, onDone }: { tenant: TenantSummary; lift: boolean; onClose: () => void; onDone: (said: string) => void }) {
  const [why, setWhy] = useState('')
  const [busy, setBusy] = useState(false)
  const [error, setError] = useState<string>()
  const go = async () => {
    setBusy(true)
    setError(undefined)
    try {
      await (lift ? Tenants.lift(tenant.id, why.trim()) : Tenants.suspend(tenant.id, why.trim()))
      onDone(lift ? `${tenant.name} is open again.` : `${tenant.name} is suspended.`)
    } catch (err) {
      setError((err as Error).message)
      setBusy(false)
    }
  }
  return (
    <Dialog open onClose={busy ? undefined : onClose} fullWidth maxWidth="sm" aria-labelledby="suspend-title">
      <form
        onSubmit={(e) => {
          e.preventDefault()
          if (!busy && (lift || why.trim())) void go()
        }}
      >
        <DialogTitle id="suspend-title">{lift ? `Lift the suspension of ${tenant.name}?` : `Suspend ${tenant.name}?`}</DialogTitle>
        <DialogContent>
          <Stack spacing={2}>
            <Typography variant="body2">
              {lift
                ? 'Its people can sign in again within seconds, and its public pages, mail and automatic work go on. What was due while it was suspended is not done afterwards. Its Owner is told by email.'
                : 'Within seconds nobody can sign in to it. Its public pages say they are not available, and its automatic work, mail and connections stop. Nothing is deleted, and lifting it brings all of it back.'}
            </Typography>
            {!lift && <Typography variant="body2">A subscription goes on being charged. To stop that too, end it in the Subscription tab.</Typography>}
            {error && <Alert severity="error">{error}</Alert>}
            <TextField
              autoFocus
              multiline
              size="small"
              label="Why"
              helperText={lift ? 'Kept for administrators. You can leave it empty.' : 'Kept with your name, and mailed to its Owner.'}
              value={why}
              onChange={(e) => setWhy(e.target.value)}
              disabled={busy}
              slotProps={{ htmlInput: { maxLength: 300 } }}
            />
          </Stack>
        </DialogContent>
        <DialogActions>
          <Button onClick={onClose} disabled={busy}>Cancel</Button>
          <Button type="submit" variant="contained" color={lift ? 'primary' : 'error'} disabled={busy || (!lift && !why.trim())}>
            {lift ? 'Lift' : 'Suspend'}
          </Button>
        </DialogActions>
      </form>
    </Dialog>
  )
}

// What a tenant's page says of its suspensions, the one it is under first.
export function Suspensions({ all, onLift }: { all: TenantSuspension[]; onLift: () => void }) {
  const [open, setOpen] = useState(false)
  const now = all[0]?.liftedAt ? undefined : all[0]
  const past = all.filter((s) => s.liftedAt)
  return (
    <Stack spacing={1} sx={{ mb: 1 }}>
      {now && (
        <Alert severity="warning" action={<Button color="inherit" size="small" onClick={onLift}>Lift…</Button>}>
          Suspended <TimeStamp value={now.at} variant="body2" />{now.by && ` by ${now.by}`}: {now.why}
        </Alert>
      )}
      {past.length > 0 && (
        <Button size="small" color="inherit" sx={{ alignSelf: 'flex-start' }} aria-expanded={open} onClick={() => setOpen(!open)}>
          {past.length === 1 ? 'Suspended once before' : `Suspended ${past.length} times before`}
        </Button>
      )}
      {open && past.map((s) => (
        <Typography key={s.at} variant="body2" color="text.secondary">
          <TimeStamp value={s.at} format="date" variant="body2" /> to <TimeStamp value={s.liftedAt!} format="date" variant="body2" />
          {s.by && `, by ${s.by}`}: {s.why}{s.liftedBy && ` Lifted by ${s.liftedBy}${s.liftedWhy ? `: ${s.liftedWhy}` : ''}`}
        </Typography>
      ))}
    </Stack>
  )
}
