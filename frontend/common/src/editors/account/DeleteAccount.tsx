import { useEffect, useState } from 'react'
import { Alert, Box, Button, CircularProgress, Dialog, DialogActions, DialogContent, DialogTitle, Stack, Typography } from '@mui/material'
import { Identity, type LeavingResponse } from '../../services/Identity.ts'
import { Settle } from '../../session/Settle.tsx'
import { settled } from '../../session/leaving.ts'
import { useConfirmIdentity } from '../../session/secondStep/ConfirmIdentity.tsx'
import { showAccountTab } from './showTab.ts'

function DeleteAccountDialog({ onClose }: { onClose: () => void }) {
  const [look, setLook] = useState<LeavingResponse>()
  const [chosen, setChosen] = useState<string[]>([])
  const [busy, setBusy] = useState(false)
  const [error, setError] = useState<string>()
  const { run, dialog } = useConfirmIdentity('delete your account')
  useEffect(() => {
    Identity.leaving().then(setLook, (err: Error) => setError(err.message))
  }, [])
  const leave = async () => {
    setBusy(true)
    setError(undefined)
    try {
      const done = await run(() => Identity.leave(chosen))
      if (done) {
        location.replace(`/leaving?until=${encodeURIComponent(done.until ?? '')}`)
        return
      }
    } catch (err) {
      setError((err as Error).message)
      Identity.leaving().then(setLook, () => undefined) // something may have changed since
    }
    setBusy(false)
  }
  return (
    <>
      <Dialog open onClose={busy ? undefined : onClose} fullWidth maxWidth="sm" aria-labelledby="delete-account">
        <DialogTitle id="delete-account">Delete your account?</DialogTitle>
        <DialogContent>
          <Stack spacing={2}>
            {look ? <Settle look={look} chosen={chosen} onChange={setChosen} disabled={busy} /> : !error && <CircularProgress size={24} aria-label="Loading" />}
            {look && <Typography variant="body2" color="text.secondary">A copy you made of your things is removed too, and cannot be downloaded once you are signed out. Download it first.</Typography>}
            {error && <Alert severity="error">{error}</Alert>}
          </Stack>
        </DialogContent>
        <DialogActions sx={{ flexWrap: 'wrap', rowGap: 1 }}>
          <Button disabled={busy} sx={{ mr: 'auto' }} onClick={() => { onClose(); showAccountTab('tenants') }}>Take your things first…</Button>
          <Button onClick={onClose} disabled={busy}>Cancel</Button>
          <Button color="error" variant="contained" disabled={busy || !look || !settled(look, chosen)} onClick={() => void leave()}>Delete my account</Button>
        </DialogActions>
      </Dialog>
      {dialog}
    </>
  )
}

// The person's own way out (forge 88k-9)
function DeleteAccount() {
  const [open, setOpen] = useState(false)
  return (
    <Stack spacing={2} sx={{ maxWidth: 420 }}>
      <Typography variant="h6" component="h2">Delete your account</Typography>
      <Typography variant="body2" color="text.secondary">It closes at once, and what is yours is removed after seven days. You see what goes and what stays before anything happens.</Typography>
      <Box>
        <Button color="error" variant="outlined" onClick={() => setOpen(true)}>Delete my account…</Button>
      </Box>
      {open && <DeleteAccountDialog onClose={() => setOpen(false)} />}
    </Stack>
  )
}

export default DeleteAccount
