import { useEffect, useState } from 'react'
import { Alert, Button, Dialog, DialogActions, DialogContent, DialogTitle, Stack, TextField, Typography } from '@mui/material'
import { Tenants, type Side, type TenantSummary } from '../../services/Tenants.ts'
import TakeThingsDialog from '../account/TakeThingsDialog.tsx'
import { sameName } from './deleted.ts'

interface DeleteTenantDialogProps {
  tenant: TenantSummary
  current: boolean // the one this window shows
  only: boolean // the person is in no other
  onClose: () => void
  onDeleted: () => void
}

// Deleting a tenant (forge 88k-10): says what happens at once and what
// happens later, and wants its name typed, since everybody in it is stopped
// in the middle of their work.
function DeleteTenantDialog({ tenant, current, only, onClose, onDeleted }: DeleteTenantDialogProps) {
  const [typed, setTyped] = useState('')
  const [side, setSide] = useState<Side>() // none for who is not in it, who can take nothing
  const [taking, setTaking] = useState(false)
  const [busy, setBusy] = useState(false)
  const [error, setError] = useState<string>()
  useEffect(() => {
    // Not knowing only leaves the button out
    Tenants.mine().then((r) => setSide(r.sides.find((s) => s.id === tenant.id)), () => undefined)
  }, [tenant.id])
  const remove = async () => {
    setBusy(true)
    setError(undefined)
    try {
      await Tenants.delete(tenant.id)
      onDeleted()
    } catch (err) {
      setError((err as Error).message)
      setBusy(false)
    }
  }
  return (
    <>
      <Dialog open onClose={busy ? undefined : onClose} fullWidth maxWidth="sm">
        <form
          onSubmit={(e) => {
            e.preventDefault()
            if (sameName(typed, tenant.name) && !busy) void remove()
          }}
        >
          <DialogTitle>Delete {tenant.name}?</DialogTitle>
          <DialogContent>
            <Stack spacing={2}>
              <Typography variant="body2">
                It closes at once. {tenant.members === 1 ? 'Its one member is' : `Its ${tenant.members} members are`} signed out of it and nobody can open it. Its automatic
                work stops, mail to its addresses is refused, and its public pages, forms and booking links stop working.
              </Typography>
              <Typography variant="body2">
                For 60 days it can be brought back as it was, by its Owners, by whoever deleted it, or by a Super Administrator. After that everything in it can be removed for good.
              </Typography>
              {only && <Alert severity="warning">You are in no other tenant, so you will not be able to sign in. Only a Super Administrator can bring this one back for you.</Alert>}
              {current && !only && <Alert severity="info">This window shows this tenant. It opens another of yours afterwards.</Alert>}
              {error && <Alert severity="error">{error}</Alert>}
              <TextField autoFocus size="small" label={`Type ${tenant.name} to confirm`} value={typed} onChange={(e) => setTyped(e.target.value)} disabled={busy} autoComplete="off" />
            </Stack>
          </DialogContent>
          <DialogActions>
            {side && <Button disabled={busy} sx={{ mr: 'auto' }} onClick={() => setTaking(true)}>Take your things first…</Button>}
            <Button onClick={onClose} disabled={busy}>Cancel</Button>
            <Button type="submit" color="error" variant="contained" disabled={busy || !sameName(typed, tenant.name)}>
              Delete tenant
            </Button>
          </DialogActions>
        </form>
      </Dialog>
      {side && taking && <TakeThingsDialog tenant={side} owner={!!side.owner} deleting onClose={() => setTaking(false)} />}
    </>
  )
}

export default DeleteTenantDialog
