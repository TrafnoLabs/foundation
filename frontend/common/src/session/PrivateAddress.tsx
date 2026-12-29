import { useCallback, useRef, useState, type FormEvent, type ReactNode } from 'react'
import { Alert, Button, Checkbox, Dialog, DialogActions, DialogContent, DialogTitle, FormControlLabel, Link, Stack, TextField, Typography } from '@mui/material'
import { Identity, ServiceError, type PrivateAddressResponse } from '../services/Identity.ts'
import CodeField from './secondStep/CodeField.tsx'
import { useConfirmIdentity } from './secondStep/ConfirmIdentity.tsx'

// Gives a private address or changes it (forge 79a-3): the address, a code
// mailed to it, done.
export function PrivateAddressDialog({ now, onDone, onCancel }: { now?: string; onDone: (a: PrivateAddressResponse) => void; onCancel: () => void }) {
  const [address, setAddress] = useState('')
  const [same, setSame] = useState(false) // it is the account's own
  const [mine, setMine] = useState(false)
  const [sent, setSent] = useState<string>()
  const [code, setCode] = useState('')
  const [wrong, setWrong] = useState<string>()
  const [error, setError] = useState<string>()
  const [busy, setBusy] = useState(false)
  const { run, dialog } = useConfirmIdentity()

  const attempt = async (work: () => Promise<void>) => {
    setBusy(true)
    setWrong(undefined)
    setError(undefined)
    try {
      await work()
    } catch (e) {
      const err = e as ServiceError
      if (err.errorCode === 'same_address') setSame(true)
      else if (err.errorCode === 'wrong_code') {
        setWrong(err.message)
        setCode('')
      } else setError(err.message)
    }
    setBusy(false)
  }
  const mail = () => attempt(async () => {
    const to = address.trim()
    if (!(await run(() => Identity.giveAddress(to, mine)))) return
    setCode('')
    setSent(to)
  })
  const confirm = (given: string) => attempt(async () => onDone(await Identity.confirmAddress(given)))
  const submit = (e: FormEvent) => {
    e.preventDefault()
    e.stopPropagation()
    if (busy) return
    if (!sent) void mail()
    else if (code.trim()) void confirm(code)
  }
  return (
    <>
      <Dialog open onClose={onCancel} fullWidth maxWidth="xs" aria-labelledby="private-address">
        <form onSubmit={submit} noValidate>
          <DialogTitle id="private-address">{now ? 'Another private address' : 'Your private address'}</DialogTitle>
          <DialogContent>
            <Stack spacing={2}>
              {sent ? (
                <>
                  <Typography>We mailed a code to <strong>{sent}</strong>. It works for 15 minutes.</Typography>
                  <CodeField value={code} onChange={setCode} onFull={(c) => void confirm(c)} error={wrong} disabled={busy} />
                </>
              ) : (
                <>
                  <Typography>
                    {now ? `We tell ${now} that it was changed.` : 'A personal tenant needs an email address that only you read, not one from work: whoever can read your mail could get into your account. We write there about your personal tenant, and by it you get back in. No business you work with is shown it.'}
                  </Typography>
                  <TextField label="Email" type="email" autoFocus required autoComplete="email" value={address} onChange={(e) => { setAddress(e.target.value); setSame(false); setMine(false) }} />
                  {same && (
                    <>
                      <Alert severity="warning">This is the address your account has. If it is from work, your employer can read it, and keep it when you leave. Give another then.</Alert>
                      <FormControlLabel control={<Checkbox checked={mine} onChange={(e) => setMine(e.target.checked)} />} label="It is my own, and nobody else reads it" />
                    </>
                  )}
                </>
              )}
              {error && <Alert severity="error">{error}</Alert>}
              {sent && (
                <Stack direction="row" spacing={2}>
                  <Link component="button" type="button" variant="body2" disabled={busy} onClick={() => void mail()}>Mail another code</Link>
                  <Link component="button" type="button" variant="body2" onClick={() => { setSent(undefined); setError(undefined) }}>Use another address</Link>
                </Stack>
              )}
            </Stack>
          </DialogContent>
          <DialogActions>
            <Button onClick={onCancel}>Cancel</Button>
            <Button type="submit" variant="contained" disabled={busy || (sent ? !code.trim() : !address.trim() || (same && !mine))}>{sent ? 'Confirm' : 'Mail me a code'}</Button>
          </DialogActions>
        </form>
      </Dialog>
      {dialog}
    </>
  )
}

// usePrivateAddress gives run, which does work the server may answer with
// needs_address: then the person gives one, and it is done again. It gives
// undefined when they cancel, and open opens the dialog by itself.
export function usePrivateAddress(): { run: <T>(work: () => Promise<T>) => Promise<T | undefined>; open: (now?: string) => Promise<boolean>; dialog: ReactNode } {
  const [asking, setAsking] = useState<{ now?: string }>()
  const answer = useRef<(yes: boolean) => void>(undefined)
  const open = useCallback(async (now?: string) => {
    const yes = await new Promise<boolean>((resolve) => {
      answer.current = resolve
      setAsking({ now })
    })
    setAsking(undefined)
    return yes
  }, [])
  const run = useCallback(async <T,>(work: () => Promise<T>): Promise<T | undefined> => {
    try {
      return await work()
    } catch (err) {
      if (!(err instanceof ServiceError) || err.errorCode !== 'needs_address') throw err
    }
    return (await open()) ? work() : undefined
  }, [open])
  return { run, open, dialog: asking && <PrivateAddressDialog now={asking.now} onDone={() => answer.current?.(true)} onCancel={() => answer.current?.(false)} /> }
}
