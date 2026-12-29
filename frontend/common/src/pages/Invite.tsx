import { useEffect, useState, type FormEvent } from 'react'
import { Alert, Box, Button, CircularProgress, Link, Paper, Stack, TextField, Typography } from '@mui/material'
import { Invitations, ServiceError, type LookResponse } from '../services/Invitations.ts'
import type { SessionResponse, Step } from '../services/Identity.ts'
import SignInStep from '../session/secondStep/SignInStep.tsx'
import { session } from '../session/session.ts'
import InvitePersonal from './InvitePersonal.tsx'
import { forgetInvite, inviteToken, nameFrom } from './invite.ts'

// Where an invitation's link leads (forge 88g): the person chooses how they
// sign in, or gives the password of the account they have, and is in the
// tenant made for them. One into somebody's personal tenant is
// InvitePersonal's. The token is after the #, so it reaches no log.
function Invite() {
  const [token] = useState(inviteToken)
  const [look, setLook] = useState<LookResponse>()
  const [closed, setClosed] = useState<ServiceError>()
  const [error, setError] = useState<string>()
  const [busy, setBusy] = useState(false)
  const [step, setStep] = useState<Step>()
  const [form, setForm] = useState({ username: '', displayName: '', password: '', confirm: '' })
  const field = (name: keyof typeof form) => ({
    value: form[name],
    onChange: (e: { target: { value: string } }) => setForm((f) => ({ ...f, [name]: e.target.value })),
  })

  // A link copied before the tenant is ready waits here until it is
  useEffect(() => {
    let timer: ReturnType<typeof setTimeout> | undefined
    let gone = false
    // Who is signed in here is part of what a personal one shows
    const read = (first: boolean) =>
      (first && token.startsWith('p.') ? session.load() : Promise.resolve()).then(() => Invitations.look(token)).then(
        (r) => {
          if (gone) return
          setLook(r)
          if (first) setForm((f) => ({ ...f, displayName: r.name ?? '', username: nameFrom(r.email) }))
          if (!r.ready) timer = setTimeout(() => void read(false), 3000)
        },
        (err: ServiceError) => {
          forgetInvite()
          if (!gone) setClosed(err)
        },
      )
    void read(true)
    return () => {
      gone = true
      clearTimeout(timer)
    }
  }, [token])

  const known = look?.username
  const mismatch = !known && form.confirm !== '' && form.confirm !== form.password
  const complete = form.password !== '' && (known || (form.username.trim() !== '' && form.confirm === form.password))

  const signedIn = (resp: SessionResponse) => {
    session.started(resp)
    location.replace('/workbench')
  }

  const submit = async (e: FormEvent) => {
    e.preventDefault()
    if (!complete) return
    setBusy(true)
    setError(undefined)
    try {
      const resp = await Invitations.accept({ token, password: form.password, ...(known ? {} : { username: form.username, displayName: form.displayName }) })
      if (!resp.step) return signedIn(resp)
      setStep(resp.step)
      setBusy(false)
    } catch (err) {
      setError((err as Error).message)
      setBusy(false)
    }
  }

  if (look?.personal && !closed) return <InvitePersonal token={token} look={look} />

  return (
    <Box component="main" sx={{ display: 'grid', placeItems: 'center', flexShrink: 0, boxSizing: 'border-box', minHeight: '100vh', p: 2, bgcolor: 'background.default' }}>
      {!look && !closed && <CircularProgress aria-label="Loading" />}
      {closed && (
        <Paper variant="outlined" sx={{ boxSizing: 'border-box', width: '100%', maxWidth: 440, p: 3 }}>
          <Stack spacing={2}>
            <Typography variant="h5" component="h1">This link does not open</Typography>
            <Alert severity="info">{closed.message}</Alert>
            {closed.errorCode === 'invitation_accepted' && <Button variant="contained" href="/login">Sign in</Button>}
          </Stack>
        </Paper>
      )}
      {step && (
        <Paper variant="outlined" sx={{ boxSizing: 'border-box', width: '100%', maxWidth: 440, p: 3 }}>
          <SignInStep
            step={step}
            username={known ?? form.username}
            onSignedIn={signedIn}
            onBack={(why) => {
              setStep(undefined)
              setForm((f) => ({ ...f, password: '' }))
              setError(why)
            }}
          />
        </Paper>
      )}
      {look && !closed && !step && (
        <Paper variant="outlined" sx={{ boxSizing: 'border-box', width: '100%', maxWidth: 440, p: 3 }}>
          <Stack component="form" spacing={2} onSubmit={submit} noValidate>
            <Typography variant="h5" component="h1">{look.name ? `Welcome, ${look.name}` : 'Welcome'}</Typography>
            <Typography color="text.secondary">
              {look.signUp ? 'This is your workspace' : look.invitedBy ? `${look.invitedBy} invited you to Axiom and made you a workspace of your own` : 'You are invited to Axiom. There is a workspace of your own for you'},{' '}
              <strong>{look.tenantName}</strong>.{' '}
              {known ? 'You have an account here already: sign in to add it.' : 'Choose how you will sign in.'}
            </Typography>
            <TextField
              label="Username"
              required
              autoComplete="username"
              helperText={known ? undefined : 'Letters, digits, dots and dashes'}
              {...(known ? { value: known, disabled: true } : field('username'))}
            />
            {!known && <TextField label="Your name" autoComplete="name" {...field('displayName')} />}
            <TextField label="Password" type="password" required autoFocus autoComplete={known ? 'current-password' : 'new-password'} helperText={known ? undefined : 'At least 8 characters'} {...field('password')} />
            {!known && (
              <TextField label="Confirm password" type="password" required autoComplete="new-password" error={mismatch} helperText={mismatch ? 'The passwords differ' : undefined} {...field('confirm')} />
            )}
            {!look.ready && <Alert severity="info">Your workspace is still being set up. This takes a minute or so; you can fill this in meanwhile.</Alert>}
            {error && <Alert severity="error">{error}</Alert>}
            <Button type="submit" variant="contained" disabled={busy || !complete || !look.ready}>{known ? 'Sign in and open it' : 'Open my workspace'}</Button>
            {look.ready && look.firstStep && <Typography variant="body2" color="text.secondary">{look.firstStep}</Typography>}
            {known && <Link href="/login" variant="body2" sx={{ textAlign: 'center' }}>Sign in without adding it</Link>}
          </Stack>
        </Paper>
      )}
    </Box>
  )
}

export default Invite
