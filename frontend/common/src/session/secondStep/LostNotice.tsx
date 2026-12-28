import { useState } from 'react'
import { Alert, Button, Dialog, DialogActions, DialogContent, DialogTitle, Stack, Typography } from '@mui/material'
import { Identity, ServiceError } from '../../services/Identity.ts'
import { TimeStamp } from '../../time/TimeStamp.tsx'
import { session, useSession } from '../session.ts'

const seenKey = 'axiom.lostSeen'

function useStop() {
  const [busy, setBusy] = useState(false)
  const [error, setError] = useState<string>()
  const stop = async () => {
    setBusy(true)
    setError(undefined)
    try {
      await Identity.lost('stop')
      return true
    } catch (err) {
      // It ended or was stopped elsewhere, which is what was asked
      if (err instanceof ServiceError && err.errorCode === 'lost_ended') return true
      setError((err as Error).message)
      return false
    } finally {
      setBusy(false)
    }
  }
  return { busy, error, stop }
}

const said = (until: string) => (
  <>Somebody who knows your password says that they lost your second step. Unless you stop it, they can set up a new one from <TimeStamp value={until} variant="body2" />.</>
)

// LostNotice asks a person wherever they are signed in whether it is them who
// is getting back in without the second step (forge 88l-6), once for each
// browser tab. Security goes on showing it.
export function LostNotice() {
  const until = useSession().account?.lostUntil
  const [seen, setSeen] = useState(() => sessionStorage.getItem(seenKey))
  const [stopped, setStopped] = useState(false)
  const { busy, error, stop } = useStop()
  if (!stopped && (!until || seen === until)) return null
  const close = () => {
    if (until) sessionStorage.setItem(seenKey, until)
    setSeen(until ?? null)
    setStopped(false)
  }
  return (
    <Dialog open fullWidth maxWidth="sm" aria-labelledby="lost-notice">
      <DialogTitle id="lost-notice">{stopped ? 'It is stopped' : 'Is it you who is getting back in?'}</DialogTitle>
      <DialogContent>
        <Stack spacing={2}>
          {stopped ? (
            <Typography>Now change your password, in Account › Security: whoever asked knows it. Nobody can ask again until you have.</Typography>
          ) : (
            <Typography>{until && said(until)}</Typography>
          )}
          {error && <Alert severity="error">{error}</Alert>}
        </Stack>
      </DialogContent>
      <DialogActions>
        {stopped ? (
          <Button variant="contained" onClick={() => { close(); session.lost(undefined) }}>Done</Button>
        ) : (
          <>
            <Button disabled={busy} onClick={close}>It was me</Button>
            <Button variant="contained" color="error" disabled={busy} onClick={() => void stop().then((ok) => ok && setStopped(true))}>It was not me: stop it</Button>
          </>
        )}
      </DialogActions>
    </Dialog>
  )
}

// LostAlert is the same in Account › Security.
export function LostAlert() {
  const until = useSession().account?.lostUntil
  const [stopped, setStopped] = useState(false)
  const { busy, error, stop } = useStop()
  if (stopped) return <Alert severity="success">It is stopped. Change your password now: whoever asked knows it.</Alert>
  if (!until) return null
  return (
    <Alert severity="warning" action={<Button color="inherit" size="small" sx={{ whiteSpace: 'nowrap' }} disabled={busy} onClick={() => void stop().then((ok) => { if (ok) { setStopped(true); session.lost(undefined) } })}>Stop it</Button>}>
      {said(until)}{error && ` ${error}`}
    </Alert>
  )
}
