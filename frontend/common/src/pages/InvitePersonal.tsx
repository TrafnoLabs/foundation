import { useState, type FormEvent, type ReactNode } from 'react'
import { Alert, Box, Button, Checkbox, Divider, FormControlLabel, Link, Paper, Stack, TextField, Typography } from '@mui/material'
import { listed } from '../editors/account/personal.ts'
import type { SessionResponse, Step } from '../services/Identity.ts'
import { Invitations, type LookResponse } from '../services/Invitations.ts'
import { useConfirmIdentity } from '../session/secondStep/ConfirmIdentity.tsx'
import SignInStep from '../session/secondStep/SignInStep.tsx'
import { session } from '../session/session.ts'
import { forgetInvite, keepInvite, nameFrom } from './invite.ts'

// A link into somebody's personal tenant (forge 79a-3): who is signed in
// joins as themselves, once they show that it is them, and somebody new makes
// an account. The address the link went to becomes their private one.
export default function InvitePersonal({ token, look }: { token: string; look: LookResponse }) {
  const from = look.invitedBy || 'Somebody'
  const [error, setError] = useState<string>()
  const [busy, setBusy] = useState(false)
  const [step, setStep] = useState<Step>()
  const [mine, setMine] = useState(false)
  const [declining, setDeclining] = useState(false)
  const [declined, setDeclined] = useState(false)
  const [form, setForm] = useState({ username: nameFrom(look.email), displayName: '', password: '', confirm: '' })
  const { run, dialog } = useConfirmIdentity()
  const field = (name: keyof typeof form) => ({
    value: form[name],
    onChange: (e: { target: { value: string } }) => setForm((f) => ({ ...f, [name]: e.target.value })),
  })
  const mismatch = form.confirm !== '' && form.confirm !== form.password
  const complete = !!form.username.trim() && !!form.displayName.trim() && !!form.password && form.confirm === form.password
  const mustSay = !!look.me && !look.myAddress && !!look.sameAddress

  const attempt = async (work: () => Promise<void>) => {
    setBusy(true)
    setError(undefined)
    try {
      await work()
    } catch (err) {
      setError((err as Error).message)
    }
    setBusy(false)
  }
  const signedIn = (resp: SessionResponse) => {
    session.started(resp)
    location.replace('/workbench')
  }
  const join = () => attempt(async () => {
    const resp = await run(() => Invitations.accept({ token, asMe: true, mine }))
    if (!resp?.joined) return
    forgetInvite()
    history.replaceState(null, '', '/workbench') // what the switch loads
    try {
      await session.switchTenant(resp.joined)
    } catch {
      location.reload() // it asks for more: they are in it, and open it from there
    }
  })
  const begin = (e: FormEvent) => {
    e.preventDefault()
    if (!complete) return
    void attempt(async () => {
      const resp = await Invitations.accept({ token, username: form.username, displayName: form.displayName, password: form.password })
      forgetInvite()
      if (resp.step) setStep(resp.step)
      else signedIn(resp)
    })
  }
  const decline = () => attempt(async () => {
    await Invitations.accept({ token, no: true })
    forgetInvite()
    setDeclined(true)
  })
  const signIn = () => {
    keepInvite(token)
    location.assign('/login?next=/invite')
  }

  const title = <Typography variant="h5" component="h1">{from} asks you into their personal tenant</Typography>
  let body: ReactNode
  if (step) {
    body = <SignInStep step={step} username={form.username} onSignedIn={signedIn} onBack={() => location.assign('/login')} />
  } else if (declined) {
    body = (
      <>
        <Typography variant="h5" component="h1">You said no</Typography>
        <Typography>Nothing was made for you, and the link no longer works. You can close this page.</Typography>
      </>
    )
  } else if (declining) {
    body = (
      <>
        <Typography variant="h5" component="h1">Say no to {from}?</Typography>
        <Typography>They see that you said no, and cannot ask this address again for 30 days.</Typography>
        <Button variant="contained" disabled={busy} onClick={() => void decline()}>Say no</Button>
        <Link component="button" type="button" variant="body2" onClick={() => setDeclining(false)}>Back</Link>
      </>
    )
  } else {
    const what = (
      <Typography color="text.secondary">
        <strong>{look.tenantName}</strong> is theirs, not a business’s: at most three people are in it, and nobody else opens it.
        {look.people?.length ? ` ${listed(look.people)} ${look.people.length > 1 ? 'are' : 'is'} in it too.` : ''} What you make there is seen by the others. You can leave whenever you like.
      </Typography>
    )
    body = look.me ? (
      <>
        {title}
        {what}
        {!look.myAddress && <Typography variant="body2">{look.email} becomes your private address: we write there about it, and no business you work with is shown it.</Typography>}
        {mustSay && (
          <>
            <Alert severity="warning">This is the address your account has. If it is from work, ask {from} to send the link to an address of your own.</Alert>
            <FormControlLabel control={<Checkbox checked={mine} onChange={(e) => setMine(e.target.checked)} />} label="It is my own, and nobody else reads it" />
          </>
        )}
        <Button variant="contained" disabled={busy || (mustSay && !mine)} onClick={() => void join()}>Join as {look.me}</Button>
        <Link component="button" type="button" variant="body2" onClick={signIn}>Join with another account</Link>
        <Link component="button" type="button" variant="body2" onClick={() => setDeclining(true)}>No, thanks</Link>
      </>
    ) : (
      <Stack component="form" spacing={2} onSubmit={begin} noValidate>
        {title}
        {what}
        <Button variant="outlined" onClick={signIn}>I have an account: sign in first</Button>
        <Divider>or make one</Divider>
        <TextField label="Username" required autoComplete="username" helperText="Letters, digits, dots and dashes" {...field('username')} />
        <TextField label="Your name" required autoComplete="name" {...field('displayName')} />
        <TextField label="Password" type="password" required autoComplete="new-password" helperText="At least 8 characters" {...field('password')} />
        <TextField label="Confirm password" type="password" required autoComplete="new-password" error={mismatch} helperText={mismatch ? 'The passwords differ' : undefined} {...field('confirm')} />
        <Typography variant="body2" color="text.secondary">{look.email} becomes your private address. Only you are shown it.</Typography>
        <Button type="submit" variant="contained" disabled={busy || !complete}>Make my account and join</Button>
        <Link component="button" type="button" variant="body2" onClick={() => setDeclining(true)}>No, thanks</Link>
      </Stack>
    )
  }
  return (
    <Box component="main" sx={{ display: 'grid', placeItems: 'center', flexShrink: 0, boxSizing: 'border-box', minHeight: '100vh', p: 2, bgcolor: 'background.default' }}>
      <Paper variant="outlined" sx={{ boxSizing: 'border-box', width: '100%', maxWidth: 440, p: 3 }}>
        <Stack spacing={2}>
          {body}
          {error && <Alert severity="error">{error}</Alert>}
        </Stack>
      </Paper>
      {dialog}
    </Box>
  )
}
