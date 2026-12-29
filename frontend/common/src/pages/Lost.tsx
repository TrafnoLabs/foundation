import { useEffect, useState, type FormEvent } from 'react'
import { Alert, Box, Button, CircularProgress, Paper, Stack, TextField, Typography } from '@mui/material'
import { Identity, type LostResponse, type SessionResponse, type Step } from '../services/Identity.ts'
import SignInStep from '../session/secondStep/SignInStep.tsx'
import { session } from '../session/session.ts'
import { TimeStamp } from '../time/TimeStamp.tsx'

// Where the letters of getting back in lead (forge 88l-6): the first begins
// the wait, those of the wait stop it, and the last lets the person in with
// their password. One more sets a new password (forge 79a-3). The token is after the #, so it reaches no log. Opening a
// link only says what it does, since mail programs open them too.
function Lost() {
  const [token] = useState(() => location.hash.slice(1))
  const [link, setLink] = useState<LostResponse>()
  const [stopped, setStopped] = useState(false)
  const [closed, setClosed] = useState<string>()
  const [error, setError] = useState<string>()
  const [busy, setBusy] = useState(false)
  const [password, setPassword] = useState('')
  const [again, setAgain] = useState('')
  const [set, setSet] = useState(false) // the new password is
  const [step, setStep] = useState<Step>()

  useEffect(() => {
    Identity.lost('look', token).then(setLink, (err: Error) => setClosed(err.message))
  }, [token])

  // The next letter's link pasted into this page
  useEffect(() => {
    const again = () => location.reload()
    addEventListener('hashchange', again)
    return () => removeEventListener('hashchange', again)
  }, [])

  const run = async (work: () => Promise<void>) => {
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
  const letIn = (e: FormEvent) => {
    e.preventDefault()
    void run(async () => {
      const resp = await Identity.returnLost(token, password)
      if (resp.step) setStep(resp.step)
    })
  }

  const setNew = (e: FormEvent) => {
    e.preventDefault()
    if (password !== again) return
    void run(async () => {
      await Identity.newPassword(token, password)
      setSet(true)
    })
  }

  let body
  if (closed) {
    body = (
      <>
        <Typography variant="h5" component="h1">This link does not open</Typography>
        <Alert severity="info">{closed}</Alert>
        <Button variant="contained" href="/login">Go to the sign-in page</Button>
      </>
    )
  } else if (stopped) {
    body = (
      <>
        <Typography variant="h5" component="h1">It is stopped</Typography>
        <Typography>Now sign in and change your password, in Account › Security: whoever asked knows it. Nobody can ask again until you have.</Typography>
        <Button variant="contained" href="/login">Go to the sign-in page</Button>
      </>
    )
  } else if (set) {
    body = (
      <>
        <Typography variant="h5" component="h1">Your password is changed</Typography>
        <Typography>You are signed out everywhere. Sign in with the new one.</Typography>
        <Button variant="contained" href="/login">Go to the sign-in page</Button>
      </>
    )
  } else if (link?.does === 'setsPassword') {
    const differ = again !== '' && again !== password
    body = (
      <Stack component="form" spacing={2} noValidate onSubmit={setNew}>
        <Typography variant="h5" component="h1">Choose a new password</Typography>
        <TextField label="Username" value={link.username ?? ''} disabled autoComplete="username" />
        <TextField label="New password" type="password" required autoFocus autoComplete="new-password" helperText="At least 8 characters" value={password} onChange={(e) => setPassword(e.target.value)} />
        <TextField label="Confirm new password" type="password" required autoComplete="new-password" error={differ} helperText={differ ? 'The passwords differ' : undefined} value={again} onChange={(e) => setAgain(e.target.value)} />
        <Button type="submit" variant="contained" disabled={busy || !password || again !== password}>Change password</Button>
      </Stack>
    )
  } else if (link?.does === 'start') {
    body = (
      <>
        <Typography variant="h5" component="h1">Begin the wait</Typography>
        <Typography>In three days you are mailed a second link, which lets you in with your password to set up a new second step. Until then you are told each day, and can stop it if it was not you.</Typography>
        <Button variant="contained" disabled={busy} onClick={() => void run(async () => setLink(await Identity.lost('start', token)))}>Begin</Button>
      </>
    )
  } else if (link?.does === 'waiting') {
    body = (
      <>
        <Typography variant="h5" component="h1">The wait has begun</Typography>
        <Typography component="div">It ends {link.until && <TimeStamp value={link.until} variant="body1" />}. You are mailed the link that lets you in then.</Typography>
        <Typography variant="body2" color="text.secondary">If you find your phone, your passkey or a recovery code before that, sign in as always.</Typography>
      </>
    )
  } else if (link?.does === 'stop') {
    body = (
      <>
        <Typography variant="h5" component="h1">Stop somebody getting in?</Typography>
        <Typography component="div">Somebody who knows your password says that they lost your second step, and can set up a new one from {link.until && <TimeStamp value={link.until} variant="body1" />}. If it was not you, stop it.</Typography>
        <Button variant="contained" color="error" disabled={busy} onClick={() => void run(async () => { await Identity.lost('stop', token); setStopped(true) })}>It was not me: stop it</Button>
      </>
    )
  } else if (link) {
    body = (
      <Stack component="form" spacing={2} noValidate onSubmit={letIn}>
        <Typography variant="h5" component="h1">You can get back in</Typography>
        <Typography>Give your password. Then you set up a new second step; the old ones, and your recovery codes, stop working.</Typography>
        <TextField label="Password" type="password" required autoFocus autoComplete="current-password" value={password} onChange={(e) => setPassword(e.target.value)} />
        <Button type="submit" variant="contained" disabled={busy || !password}>Go on</Button>
      </Stack>
    )
  }

  return (
    <Box component="main" sx={{ display: 'grid', placeItems: 'center', minHeight: '100vh', p: 2, bgcolor: 'background.default' }}>
      {!body && <CircularProgress aria-label="Loading" />}
      {body && (
        <Paper variant="outlined" sx={{ boxSizing: 'border-box', width: '100%', maxWidth: 480, p: 3 }}>
          {step ? (
            <SignInStep step={step} username="" onSignedIn={signedIn} onBack={() => location.assign('/login')} />
          ) : (
            <Stack spacing={2}>
              {body}
              {error && <Alert severity="error">{error}</Alert>}
            </Stack>
          )}
        </Paper>
      )}
    </Box>
  )
}

export default Lost
