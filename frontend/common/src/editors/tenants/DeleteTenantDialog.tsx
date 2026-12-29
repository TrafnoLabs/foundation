import { useState } from 'react'
import { Alert, Button, Dialog, DialogActions, DialogContent, DialogTitle, Stack, TextField, Typography } from '@mui/material'
import { Tenants, type TenantSummary } from '../../services/Tenants.ts'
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
  const [busy, setBusy] = useState(false)
  const [error, setError] = useState<string>()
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
          <Button onClick={onClose} disabled={busy}>Cancel</Button>
          <Button type="submit" color="error" variant="contained" disabled={busy || !sameName(typed, tenant.name)}>
            Delete tenant
          </Button>
        </DialogActions>
      </form>
    </Dialog>
  )
}

export default DeleteTenantDialog
