import { useCallback, useEffect, useRef, useState, type FormEvent, type ReactNode } from 'react'
import { Alert, Button, Dialog, DialogActions, DialogContent, DialogTitle, Stack, TextField, Typography } from '@mui/material'
import { Identity, ServiceError } from '../../services/Identity.ts'
import { getPasskey, usePasskeys } from './passkeys.ts'

// Asks for the password again, or a passkey, before a change to how somebody
// signs in (forge 88l-3).
export function ConfirmIdentityDialog({ onConfirmed, onCancel, to = 'change how you sign in' }: { onConfirmed: () => void; onCancel: () => void; to?: string }) {
  const [password, setPassword] = useState('')
  const [error, setError] = useState<string>()
  const [busy, setBusy] = useState(false)
  const passkeys = usePasskeys()
  const [has, setHas] = useState(false)
  useEffect(() => {
    // Not knowing only leaves the button out
    if (passkeys) Identity.factors().then((f) => setHas(f.factors.some((x) => x.kind === 'passkey')), () => undefined)
  }, [passkeys])
  const confirm = async (proof: () => Promise<Parameters<typeof Identity.confirm>[0]>) => {
    setBusy(true)
    setError(undefined)
    try {
      await Identity.confirm(await proof())
      onConfirmed()
    } catch (err) {
      setError((err as Error).message)
      setBusy(false)
    }
  }
  const submit = (e: FormEvent) => {
    e.preventDefault()
    e.stopPropagation() // a form this dialog was opened from is not sent
    void confirm(async () => ({ password }))
  }
  return (
    <Dialog open onClose={onCancel} fullWidth maxWidth="xs" aria-labelledby="confirm-identity">
      <form onSubmit={submit} noValidate>
        <DialogTitle id="confirm-identity">Confirm that it is you</DialogTitle>
        <DialogContent>
          <Stack spacing={2}>
            <Typography>Give your password{has ? ', or use your passkey,' : ''} to {to}.</Typography>
            <TextField label="Password" type="password" autoFocus required autoComplete="current-password" value={password} onChange={(e) => setPassword(e.target.value)} />
            {error && <Alert severity="error">{error}</Alert>}
          </Stack>
        </DialogContent>
        <DialogActions>
          {has && <Button disabled={busy} sx={{ mr: 'auto' }} onClick={() => void confirm(async () => ({ method: 'passkey', ...(await getPasskey('confirm')) }))}>Use your passkey</Button>}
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
// to is what it is for, after "to".
export function useConfirmIdentity(to?: string): { run: <T>(work: () => Promise<T>) => Promise<T | undefined>; dialog: ReactNode } {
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
  return { run, dialog: asking && <ConfirmIdentityDialog to={to} onConfirmed={() => answer.current?.(true)} onCancel={() => answer.current?.(false)} /> }
}
