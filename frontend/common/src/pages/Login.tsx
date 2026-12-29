import { useEffect, useState, type FormEvent } from 'react'
import { useSearchParams } from 'react-router'
import { Alert, Box, Button, CircularProgress, Divider, Link, Paper, Stack, TextField, Typography } from '@mui/material'
import { Identity, ServiceError, type SessionResponse, type StatusResponse, type Step } from '../services/Identity.ts'
import { getPasskey, usePasskeys } from '../session/secondStep/passkeys.ts'
import SignInStep from '../session/secondStep/SignInStep.tsx'
import { session } from '../session/session.ts'

// Where to go after signing in: a path on this site only
function safeNext(next: string | null): string {
  return next && next.startsWith('/') && !next.startsWith('//') ? next : '/workbench'
}

// Mails a link to a new password to the account's private address (forge
// 79a-3). What it says is the same for every username.
function ForgotPassword({ username: typed, onBack }: { username: string; onBack: () => void }) {
  const [username, setUsername] = useState(typed)
  const [sent, setSent] = useState(false)
  const [error, setError] = useState<string>()
  const [busy, setBusy] = useState(false)
  const submit = async (e: FormEvent) => {
    e.preventDefault()
    setBusy(true)
    setError(undefined)
    try {
      await Identity.forgotPassword(username.trim())
      setSent(true)
    } catch (err) {
      setError((err as Error).message)
    }
    setBusy(false)
  }
  return (
    <Stack component="form" spacing={2} onSubmit={submit} noValidate>
      <Typography variant="h5" component="h1">A new password</Typography>
      {sent ? (
        <Alert severity="info">If {username.trim()} has a private address, a link is on its way there. It works for an hour. If nothing comes, ask whoever looks after your account for a new password.</Alert>
      ) : (
        <>
          <Typography color="text.secondary">Give your username. If you gave Axiom a private address, we mail a link there.</Typography>
          <TextField label="Username" required autoFocus autoComplete="username" value={username} onChange={(e) => setUsername(e.target.value)} />
          {error && <Alert severity="error">{error}</Alert>}
          <Button type="submit" variant="contained" disabled={busy || !username.trim()}>Mail me a link</Button>
        </>
      )}
      <Link component="button" type="button" variant="body2" onClick={onBack}>Back to signing in</Link>
    </Stack>
  )
}

// Signs in, or (on /setup, or while there are no accounts) sets up the first
// tenant and administrator, ending single-user mode. Success loads the next
// page afresh, so every view starts with the new session.
function Login({ setup = false }: { setup?: boolean }) {
  const [params] = useSearchParams()
  const next = safeNext(params.get('next'))
  const [status, setStatus] = useState<StatusResponse>()
  const [error, setError] = useState<string>()
  const [busy, setBusy] = useState(false)
  const passkeys = usePasskeys()
  const [step, setStep] = useState<Step>()
  const [forgot, setForgot] = useState(false)
  const [deleted, setDeleted] = useState(false) // the account is, and can come back (forge 88k-9)
  const [form, setForm] = useState({ tenantName: '', username: '', displayName: '', email: '', password: '', confirm: '' })
  const field = (name: keyof typeof form) => ({
    value: form[name],
    onChange: (e: { target: { value: string } }) => setForm((f) => ({ ...f, [name]: e.target.value })),
  })

  useEffect(() => {
    Identity.status()
      .then(setStatus)
      .catch((err: Error) => setError(err.message))
  }, [])

  const settingUp = status?.singleUser ?? setup
  const mismatch = settingUp && form.confirm !== '' && form.confirm !== form.password

  const signedIn = (resp: SessionResponse) => {
    session.started(resp)
    location.assign(next)
  }

  const submit = async (e?: FormEvent) => {
    e?.preventDefault()
    if (mismatch) return
    setBusy(true)
    setError(undefined)
    setDeleted(false)
    try {
      const resp = settingUp
        ? await Identity.setup({ tenantName: form.tenantName, username: form.username, displayName: form.displayName, email: form.email, password: form.password })
        : await Identity.login({ username: form.username, password: form.password })
      if (!resp.step) return signedIn(resp)
      setStep(resp.step)
      setBusy(false)
    } catch (err) {
      setDeleted(err instanceof ServiceError && err.errorCode === 'account_closing')
      setError((err as Error).message)
      setBusy(false)
    }
  }

  const comeBack = async () => {
    setBusy(true)
    try {
      await Identity.comeBack(form.username, form.password)
    } catch (err) {
      setDeleted(false)
      setError((err as Error).message)
      setBusy(false)
      return
    }
    await submit()
  }

  // The tenant asks for a second step, and the person goes to another
  const elsewhere = async (tenantId: string) => {
    try {
      const resp = await Identity.login({ username: form.username, password: form.password, tenantId })
      if (resp.step) setStep(resp.step)
      else signedIn(resp)
    } catch (err) {
      setStep(undefined)
      setError((err as Error).message)
    }
  }

  const withPasskey = async () => {
    setBusy(true)
    setError(undefined)
    try {
      signedIn(await Identity.passkeySignIn(await getPasskey('sign-in')))
    } catch (err) {
      setError((err as Error).message)
      setBusy(false)
    }
  }

  if (!status && !error) {
    return (
      <Box sx={{ display: 'grid', placeItems: 'center', height: '100vh' }}>
        <CircularProgress aria-label="Loading" />
      </Box>
    )
  }

  if (forgot) {
    return (
      <Box component="main" sx={{ display: 'grid', placeItems: 'center', minHeight: '100vh', p: 2, bgcolor: 'background.default' }}>
        <Paper variant="outlined" sx={{ boxSizing: 'border-box', width: '100%', maxWidth: 400, p: 3 }}>
          <ForgotPassword username={form.username} onBack={() => setForgot(false)} />
        </Paper>
      </Box>
    )
  }

  if (step) {
    return (
      <Box component="main" sx={{ display: 'grid', placeItems: 'center', minHeight: '100vh', p: 2, bgcolor: 'background.default' }}>
        <Paper variant="outlined" sx={{ boxSizing: 'border-box', width: '100%', maxWidth: step.setUp ? 480 : 400, p: 3 }}>
          <SignInStep
            key={step.id}
            step={step}
            username={form.username}
            onSignedIn={signedIn}
            onElsewhere={(id) => void elsewhere(id)}
            onBack={(why) => {
              setStep(undefined)
              setForm((f) => ({ ...f, password: '' }))
              setError(why)
            }}
          />
        </Paper>
      </Box>
    )
  }

  return (
    <Box component="main" sx={{ display: 'grid', placeItems: 'center', minHeight: '100vh', p: 2, bgcolor: 'background.default' }}>
      <Paper variant="outlined" sx={{ boxSizing: 'border-box', width: '100%', maxWidth: 400, p: 3 }}>
        <Stack component="form" spacing={2} onSubmit={submit} noValidate>
          <Typography variant="h5" component="h1">
            {settingUp ? 'Set up accounts' : 'Sign in'}
          </Typography>
          {settingUp && (
            <Typography variant="body2" color="text.secondary">
              Foundation runs without sign-in until accounts exist. This makes the first tenant and its administrator; everything made
              so far becomes theirs, and from then on everyone signs in.
            </Typography>
          )}
          {settingUp && <TextField label="Tenant name" required autoFocus {...field('tenantName')} />}
          <TextField label="Username" required autoFocus={!settingUp} autoComplete="username" {...field('username')} />
          {settingUp && <TextField label="Display name" {...field('displayName')} />}
          {settingUp && <TextField label="Email" type="email" autoComplete="email" {...field('email')} />}
          <TextField
            label="Password"
            type="password"
            required
            autoComplete={settingUp ? 'new-password' : 'current-password'}
            helperText={settingUp ? 'At least 8 characters' : undefined}
            {...field('password')}
          />
          {settingUp && (
            <TextField
              label="Confirm password"
              type="password"
              required
              autoComplete="new-password"
              error={mismatch}
              helperText={mismatch ? 'The passwords differ' : undefined}
              {...field('confirm')}
            />
          )}
          {error && <Alert severity={deleted ? 'info' : 'error'}>{error}</Alert>}
          {deleted && <Button variant="contained" disabled={busy} onClick={() => void comeBack()}>Bring my account back</Button>}
          <Button type="submit" variant={deleted ? 'outlined' : 'contained'} disabled={busy || mismatch}>
            {settingUp ? 'Set up and sign in' : 'Sign in'}
          </Button>
          {!settingUp && (
            <Link component="button" type="button" variant="body2" onClick={() => { setError(undefined); setForgot(true) }} sx={{ alignSelf: 'center' }}>Forgot your password?</Link>
          )}
          {!settingUp && passkeys && (
            <>
              <Divider>or</Divider>
              <Button variant="outlined" disabled={busy} onClick={() => void withPasskey()}>Use a passkey</Button>
            </>
          )}
          {status?.singleUser && (
            <Link href={next} variant="body2" sx={{ textAlign: 'center' }}>
              Continue without accounts
            </Link>
          )}
        </Stack>
      </Paper>
    </Box>
  )
}

export default Login
