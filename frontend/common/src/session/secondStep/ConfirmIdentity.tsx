import { useCallback, useRef, useState, type FormEvent, type ReactNode } from 'react'
import { Alert, Button, Dialog, DialogActions, DialogContent, DialogTitle, Stack, TextField, Typography } from '@mui/material'
import { Identity, ServiceError } from '../../services/Identity.ts'

// Asks for the password again, or a code, before a change to how somebody
// signs in (forge 88l-3).
export function ConfirmIdentityDialog({ onConfirmed, onCancel }: { onConfirmed: () => void; onCancel: () => void }) {
  const [password, setPassword] = useState('')
  const [error, setError] = useState<string>()
  const [busy, setBusy] = useState(false)
  const submit = async (e: FormEvent) => {
    e.preventDefault()
    e.stopPropagation() // a form this dialog was opened from is not sent
    setBusy(true)
    setError(undefined)
    try {
      await Identity.confirm({ password })
      onConfirmed()
    } catch (err) {
      setError((err as Error).message)
      setBusy(false)
    }
  }
  return (
    <Dialog open onClose={onCancel} fullWidth maxWidth="xs" aria-labelledby="confirm-identity">
      <form onSubmit={(e) => void submit(e)} noValidate>
        <DialogTitle id="confirm-identity">Confirm that it is you</DialogTitle>
        <DialogContent>
          <Stack spacing={2}>
            <Typography>Give your password to change how you sign in.</Typography>
            <TextField label="Password" type="password" autoFocus required autoComplete="current-password" value={password} onChange={(e) => setPassword(e.target.value)} />
            {error && <Alert severity="error">{error}</Alert>}
          </Stack>
        </DialogContent>
        <DialogActions>
          <Button onClick={onCancel}>Cancel</Button>
          <Button type="submit" variant="contained" disabled={busy || !password}>Confirm</Button>
        </DialogActions>
      </form>
    </Dialog>
  )
}

// useConfirmIdentity gives run, which does work the server may answer with
// confirm_needed: then the person is asked, and it is done again. It gives
// undefined when they cancel. The dialog goes where the hook's user draws it.
export function useConfirmIdentity(): { run: <T>(work: () => Promise<T>) => Promise<T | undefined>; dialog: ReactNode } {
  const [asking, setAsking] = useState(false)
  const answer = useRef<(yes: boolean) => void>(undefined)
  const run = useCallback(async <T,>(work: () => Promise<T>): Promise<T | undefined> => {
    try {
      return await work()
    } catch (err) {
      if (!(err instanceof ServiceError) || err.errorCode !== 'confirm_needed') throw err
    }
    const yes = await new Promise<boolean>((resolve) => {
      answer.current = resolve
      setAsking(true)
    })
    setAsking(false)
    return yes ? work() : undefined
  }, [])
  return { run, dialog: asking && <ConfirmIdentityDialog onConfirmed={() => answer.current?.(true)} onCancel={() => answer.current?.(false)} /> }
}
