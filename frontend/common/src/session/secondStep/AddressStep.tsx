import { useCallback, useEffect, useRef, useState, type FormEvent } from 'react'
import { Alert, Button, Link, Stack, Typography } from '@mui/material'
import { Identity, type ServiceError, type SessionResponse, type Step } from '../../services/Identity.ts'
import { tooLong } from './code.ts'
import CodeField from './CodeField.tsx'

// A code mailed to the private address (forge 79a-3): signing in asks for
// one after somebody else gave the account a new password or took its second
// step away, so that they cannot open its person's own tenant with it.
export default function AddressStep({ step, onDone, onBack }: { step: Step; onDone: (resp: SessionResponse) => void; onBack: (why?: string) => void }) {
  const [address, setAddress] = useState<string>()
  const [code, setCode] = useState('')
  const [wrong, setWrong] = useState<string>()
  const [error, setError] = useState<string>()
  const [busy, setBusy] = useState(false)
  const failed = useCallback((err: ServiceError) => {
    if (err.errorCode === 'step_ended') onBack(tooLong)
    else setError(err.message)
  }, [onBack])

  const mail = useCallback(() => {
    setError(undefined)
    setCode('')
    Identity.mailStep(step.id).then((r) => setAddress(r.address), failed)
  }, [step.id, failed])
  const mailed = useRef(false)
  useEffect(() => {
    if (mailed.current) return
    mailed.current = true
    mail()
  }, [mail])

  const submit = async (given: string) => {
    if (busy || !given.trim()) return
    setBusy(true)
    setWrong(undefined)
    setError(undefined)
    try {
      onDone(await Identity.giveStep({ id: step.id, method: 'address', code: given }))
    } catch (e) {
      const err = e as ServiceError
      if (err.errorCode === 'wrong_code') {
        setWrong('That is not the code we mailed last.')
        setCode('')
      } else failed(err)
      setBusy(false)
    }
  }
  return (
    <Stack component="form" spacing={2} noValidate onSubmit={(e: FormEvent) => { e.preventDefault(); void submit(code) }}>
      <Typography variant="h5" component="h1">Confirm that it is you</Typography>
      <Typography color="text.secondary">
        Your password or your second step was changed for you, and you have a personal tenant. {address ? <>We mailed a code to your private address, <strong>{address}</strong>.</> : 'We mail a code to your private address.'}
      </Typography>
      <CodeField value={code} onChange={setCode} onFull={(c) => void submit(c)} error={wrong} disabled={busy} />
      {error && <Alert severity="error">{error}</Alert>}
      <Button type="submit" variant="contained" disabled={busy || !code.trim()}>Go on</Button>
      <Link component="button" type="button" variant="body2" disabled={busy} onClick={mail}>Mail another code</Link>
      <Link component="button" type="button" variant="body2" onClick={() => onBack()}>Back to the password</Link>
    </Stack>
  )
}
