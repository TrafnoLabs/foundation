import { useEffect, useState } from 'react'
import { Alert, Box, Button, CircularProgress, Paper, Stack, Typography } from '@mui/material'
import { Identity, type LeavingResponse } from '../services/Identity.ts'
import { Settle } from '../session/Settle.tsx'
import { settled } from '../session/leaving.ts'
import { TimeStamp } from '../time/TimeStamp.tsx'

// Where the letters about a deleted account lead (forge 88k-9): one deletes
// it, for somebody who could not sign in, the other brings it back. The
// token is after the #, so it reaches no log, and opening a link only says
// what it does. Whoever deleted theirs in Account comes here too, with
// ?until= and no token.
function Leaving() {
  const [token] = useState(() => location.hash.slice(1))
  const [until, setUntil] = useState(() => (token ? undefined : (new URLSearchParams(location.search).get('until') ?? undefined)))
  const [link, setLink] = useState<LeavingResponse>()
  const [chosen, setChosen] = useState<string[]>([])
  const [back, setBack] = useState(false)
  const [ended, setEnded] = useState<string>()
  const [error, setError] = useState<string>()
  const [busy, setBusy] = useState(false)

  useEffect(() => {
    if (token) Identity.leavingLink(token, 'look').then(setLink, (err: Error) => setEnded(err.message))
  }, [token])

  // Another letter's link pasted into this page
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

  let body
  if (until !== undefined) {
    body = (
      <>
        <Typography variant="h5" component="h1">Your account is deleted</Typography>
        <Typography component="div">Nobody can sign in to it, and nothing runs as you. {until && <>What is yours is removed for good on <TimeStamp value={until} format="dateTime" variant="body1" color="text.primary" />.</>}</Typography>
        <Typography>If you change your mind before that, open the link we mailed you, or sign in with your password.</Typography>
      </>
    )
  } else if (back) {
    body = (
      <>
        <Typography variant="h5" component="h1">Your account is back</Typography>
        {link?.guest ? (
          <Typography>Everything is as it was. Sign in to your spaces as you always do.</Typography>
        ) : (
          <>
            <Typography>Everything is as it was. If it was not you who deleted it, change your password now, in Account › Security.</Typography>
            <Button variant="contained" href="/login">Sign in</Button>
          </>
        )}
      </>
    )
  } else if (ended || !token) {
    body = (
      <>
        <Typography variant="h5" component="h1">This link does not open</Typography>
        <Alert severity="info">{ended ?? 'Open the link in the letter we mailed you.'}</Alert>
        <Button variant="contained" href="/login">Go to the sign-in page</Button>
      </>
    )
  } else if (link?.does === 'undo') {
    body = (
      <>
        <Typography variant="h5" component="h1">Bring your account back?</Typography>
        <Typography component="div">The account {link.name} was deleted. What is in it is still there until <TimeStamp value={link.until} format="dateTime" variant="body1" color="text.primary" />.</Typography>
        <Button variant="contained" disabled={busy} onClick={() => void run(async () => { await Identity.leavingLink(token, 'undo'); setBack(true) })}>Bring it back</Button>
      </>
    )
  } else if (link) {
    body = (
      <>
        <Typography variant="h5" component="h1">Delete the account {link.name}?</Typography>
        <Settle look={link} chosen={chosen} onChange={setChosen} disabled={busy} />
        <Button color="error" variant="contained" disabled={busy || !settled(link, chosen)} onClick={() => void run(async () => setUntil((await Identity.leavingLink(token, 'confirm', chosen)).until ?? ''))}>Delete my account</Button>
        <Typography variant="body2" color="text.secondary">If you did not ask for this, close this page: nothing happens.</Typography>
      </>
    )
  }

  return (
    <Box component="main" sx={{ display: 'grid', placeItems: 'center', minHeight: '100vh', p: 2, bgcolor: 'background.default' }}>
      {!body && <CircularProgress aria-label="Loading" />}
      {body && (
        <Paper variant="outlined" sx={{ boxSizing: 'border-box', width: '100%', maxWidth: 520, p: 3 }}>
          <Stack spacing={2}>
            {body}
            {error && <Alert severity="error">{error}</Alert>}
          </Stack>
        </Paper>
      )}
    </Box>
  )
}

export default Leaving
