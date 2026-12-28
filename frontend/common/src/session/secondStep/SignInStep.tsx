import { useState, type FormEvent } from 'react'
import { Alert, Button, Link, Stack, TextField, Typography } from '@mui/material'
import { Identity, ServiceError, type SessionResponse, type Step } from '../../services/Identity.ts'
import CodeField from './CodeField.tsx'
import RecoveryCodes from './RecoveryCodes.tsx'
import SetUpApp from './SetUpApp.tsx'

// The second page of signing in (forge 88l-3), after the password: a code
// from the authenticator app or a recovery code, or setting up the method an
// account must have. onBack goes to the password, with why.
export default function SignInStep({ step, username, onSignedIn, onBack }: {
  step: Step
  username: string
  onSignedIn: (resp: SessionResponse) => void
  onBack: (why?: string) => void
}) {
  const [recovery, setRecovery] = useState(!step.methods.includes('app'))
  const [code, setCode] = useState('')
  const [wrong, setWrong] = useState<string>()
  const [error, setError] = useState<string>()
  const [busy, setBusy] = useState(false)
  const [made, setMade] = useState<SessionResponse>() // signed in, with recovery codes to keep first

  const ended = (err: ServiceError) => {
    if (err.errorCode !== 'step_ended') return false
    onBack('That took too long, or too many codes were wrong. Give your password again.')
    return true
  }
  const submit = async (given: string) => {
    if (busy || !given.trim()) return
    setBusy(true)
    setWrong(undefined)
    setError(undefined)
    try {
      onSignedIn(await Identity.giveStep({ id: step.id, method: recovery ? 'recovery' : 'app', code: given }))
    } catch (e) {
      const err = e as ServiceError
      if (err.errorCode === 'wrong_code') {
        setWrong(recovery ? 'That recovery code is not right, or was used before.' : 'That code is not right. Give the one your app shows now.')
        setCode('')
      } else if (!ended(err)) setError(err.message)
      setBusy(false)
    }
  }

  if (made) {
    return (
      <Stack spacing={2}>
        <Typography variant="h5" component="h1">Keep your recovery codes</Typography>
        <RecoveryCodes codes={made.codes ?? []} username={username} onDone={() => onSignedIn(made)} />
      </Stack>
    )
  }
  if (step.setUp) {
    return (
      <Stack spacing={2}>
        <Typography variant="h5" component="h1">Set up two-factor sign-in</Typography>
        <Typography color="text.secondary">Your account needs a second step besides your password before it opens.</Typography>
        <SetUpApp
          begin={() => Identity.setUpStep(step.id)}
          confirm={async (factorId, name, given) => {
            const resp = await Identity.giveStep({ id: step.id, factorId, name, code: given })
            if (resp.codes?.length) setMade(resp)
            else onSignedIn(resp)
          }}
          onError={ended}
        />
        <Link component="button" type="button" variant="body2" onClick={() => onBack()}>Back to the password</Link>
      </Stack>
    )
  }
  const other = (to: boolean) => {
    setRecovery(to)
    setCode('')
    setWrong(undefined)
    setError(undefined)
  }
  return (
    <Stack component="form" spacing={2} noValidate onSubmit={(e: FormEvent) => { e.preventDefault(); void submit(code) }}>
      <Typography variant="h5" component="h1">Two-factor sign-in</Typography>
      <Typography color="text.secondary">{recovery ? 'Enter one of the recovery codes you kept. It works once.' : 'Enter the code from your authenticator app.'}</Typography>
      {recovery ? (
        <TextField key="recovery" label="Recovery code" required autoFocus autoComplete="off" value={code} error={!!wrong} helperText={wrong} onChange={(e) => setCode(e.target.value)}
          slotProps={{ htmlInput: { autoCapitalize: 'none', spellCheck: false }, formHelperText: { role: wrong ? 'alert' : undefined } }} />
      ) : (
        <CodeField key="app" value={code} onChange={setCode} onFull={(c) => void submit(c)} error={wrong} disabled={busy} />
      )}
      {error && <Alert severity="error">{error}</Alert>}
      <Button type="submit" variant="contained" disabled={busy || !code.trim()}>Sign in</Button>
      {recovery
        ? step.methods.includes('app') && <Link component="button" type="button" variant="body2" onClick={() => other(false)}>Use your authenticator app instead</Link>
        : step.methods.includes('recovery') && <Link component="button" type="button" variant="body2" onClick={() => other(true)}>Use a recovery code instead</Link>}
      <Link component="button" type="button" variant="body2" onClick={() => onBack()}>Back to the password</Link>
    </Stack>
  )
}
