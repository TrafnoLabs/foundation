import { useState, type FormEvent } from 'react'
import { Alert, Button, CircularProgress, Link, Stack, TextField, Typography } from '@mui/material'
import { Identity, ServiceError, type SessionResponse, type Step, type StepMethod } from '../../services/Identity.ts'
import AddressStep from './AddressStep.tsx'
import CodeField from './CodeField.tsx'
import LoseStep from './LoseStep.tsx'
import { getPasskey, usePasskeys } from './passkeys.ts'
import RecoveryCodes from './RecoveryCodes.tsx'
import SetUpApp from './SetUpApp.tsx'
import { tooLong } from './code.ts'

type OwnMethod = Exclude<StepMethod, 'address'>

const asks: Record<OwnMethod, string> = {
  passkey: 'Use your passkey or security key.',
  app: 'Enter the code from your authenticator app.',
  recovery: 'Enter one of the recovery codes you kept. It works once.',
}
const instead: Record<OwnMethod, string> = {
  passkey: 'Use your passkey instead',
  app: 'Use your authenticator app instead',
  recovery: 'Use a recovery code instead',
}

// The second page of signing in (forge 88l-3), after the password: a passkey,
// a code from the authenticator app or a recovery code, or setting up the method an
// account or the tenant asks for. onBack goes to the password, with why.
export default function SignInStep(props: StepProps) {
  // The code mailed to the private address may leave a method to set up
  const [next, setNext] = useState<Step>()
  const step = next ?? props.step
  if (step.methods.includes('address')) {
    return <AddressStep step={step} onBack={props.onBack} onDone={(resp) => (resp.step ? setNext(resp.step) : props.onSignedIn(resp))} />
  }
  return <SecondStep key={step.id} {...props} step={step} />
}

interface StepProps {
  step: Step
  username: string
  onSignedIn: (resp: SessionResponse) => void
  onBack: (why?: string) => void
  onElsewhere?: (tenantId: string) => void // opens another tenant, which does not ask
}

function SecondStep({ step, username, onSignedIn, onBack, onElsewhere }: StepProps) {
  const passkeys = usePasskeys()
  const [chosen, setChosen] = useState<OwnMethod>()
  const [code, setCode] = useState('')
  const [wrong, setWrong] = useState<string>()
  const [error, setError] = useState<string>()
  const [lost, setLost] = useState(false)
  const [busy, setBusy] = useState(false)
  const [made, setMade] = useState<SessionResponse>() // signed in, with recovery codes to keep first

  // A passkey that this page cannot use is left out
  const methods = step.methods.filter((m): m is OwnMethod => m !== 'address' && (m !== 'passkey' || !!passkeys))
  const method = chosen ?? (['passkey', 'app', 'recovery'] as const).find((m) => methods.includes(m)) ?? 'recovery'
  const recovery = method === 'recovery'

  const ended = (err: ServiceError) => {
    if (err.errorCode !== 'step_ended') return false
    onBack(tooLong)
    return true
  }
  const submit = async (given: string) => {
    if (busy || (method !== 'passkey' && !given.trim())) return
    setBusy(true)
    setWrong(undefined)
    setError(undefined)
    try {
      onSignedIn(await Identity.giveStep({ id: step.id, method, ...(method === 'passkey' ? await getPasskey('step', step.id) : { code: given }) }))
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
        <Typography color="text.secondary">{step.forTenant ? 'The tenant you are opening asks for a second step besides your password.' : 'Your account needs a second step besides your password before it opens.'}</Typography>
        <SetUpApp
          begin={() => Identity.setUpStep(step.id)}
          confirm={async (factorId, name, given) => {
            const resp = await Identity.giveStep({ id: step.id, factorId, name, code: given })
            if (resp.codes?.length) setMade(resp)
            else onSignedIn(resp)
          }}
          onError={ended}
        />
        {onElsewhere && step.elsewhere?.map((t) => (
          <Link key={t.id} component="button" type="button" variant="body2" onClick={() => onElsewhere(t.id)}>Open {t.name} instead</Link>
        ))}
        <Link component="button" type="button" variant="body2" onClick={() => onBack()}>Back to the password</Link>
      </Stack>
    )
  }
  if (lost) return <LoseStep stepId={step.id} onEnded={ended} onBack={() => setLost(false)} />
  if (passkeys === undefined && step.methods.includes('passkey')) return <CircularProgress size={28} aria-label="Loading" />
  const other = (to: OwnMethod) => {
    setChosen(to)
    setCode('')
    setWrong(undefined)
    setError(undefined)
  }
  return (
    <Stack component="form" spacing={2} noValidate onSubmit={(e: FormEvent) => { e.preventDefault(); void submit(code) }}>
      <Typography variant="h5" component="h1">Two-factor sign-in</Typography>
      <Typography color="text.secondary">{asks[method]}</Typography>
      {step.methods.includes('passkey') && !passkeys && <Alert severity="info">Your passkey cannot be used in this browser or at this address.</Alert>}
      {method === 'passkey' ? null : recovery ? (
        <TextField key="recovery" label="Recovery code" required autoFocus autoComplete="off" value={code} error={!!wrong} helperText={wrong} onChange={(e) => setCode(e.target.value)}
          slotProps={{ htmlInput: { autoCapitalize: 'none', spellCheck: false }, formHelperText: { role: wrong ? 'alert' : undefined } }} />
      ) : (
        <CodeField key="app" value={code} onChange={setCode} onFull={(c) => void submit(c)} error={wrong} disabled={busy} />
      )}
      {error && <Alert severity="error">{error}</Alert>}
      <Button type="submit" variant="contained" disabled={busy || (method !== 'passkey' && !code.trim())}>{method === 'passkey' ? 'Use your passkey' : 'Sign in'}</Button>
      {methods.filter((m) => m !== method).map((m) => (
        <Link key={m} component="button" type="button" variant="body2" disabled={busy} onClick={() => other(m)}>{instead[m]}</Link>
      ))}
      <Link component="button" type="button" variant="body2" disabled={busy} onClick={() => setLost(true)}>I have lost all of these</Link>
      <Link component="button" type="button" variant="body2" onClick={() => onBack()}>Back to the password</Link>
    </Stack>
  )
}
