import { useEffect, useState } from 'react'
import { Alert, Button, Checkbox, Dialog, DialogActions, DialogContent, DialogTitle, FormControlLabel, Stack, Typography, useMediaQuery, type Theme } from '@mui/material'
import MarkdownText from '../../components/markdown/MarkdownText.tsx'
import { live } from '../../live/LiveConnection.ts'
import { Identity, ServiceError, type Agreement } from '../../services/Identity.ts'
import { session, useSession } from '../session.ts'

// AgreementGate asks whoever is signed in to accept the license agreement
// before they go on (forge 88n): when they sign in, or over the page they
// have open once an upgrade brought a new one.
export function AgreementGate() {
  const agreement = useSession().account?.agreement
  // A new version begins unticked
  return agreement ? <Ask key={agreement.hash} agreement={agreement} /> : null
}

function Ask({ agreement }: { agreement: Agreement }) {
  const compact = useMediaQuery((t: Theme) => t.breakpoints.down('sm'))
  const [read, setRead] = useState(false)
  const [busy, setBusy] = useState(false)
  const [error, setError] = useState<string>()

  // It may have been accepted in another tab meanwhile
  useEffect(() => {
    const look = () => { if (document.visibilityState === 'visible') void session.look().then(() => live.probe()) }
    document.addEventListener('visibilitychange', look)
    return () => document.removeEventListener('visibilitychange', look)
  }, [])

  const accept = async () => {
    setBusy(true)
    setError(undefined)
    try {
      await Identity.acceptAgreement(agreement)
      session.agreed()
      live.probe() // the server refused the connection until now
    } catch (err) {
      setError((err as Error).message)
      setBusy(false)
      if (err instanceof ServiceError && err.errorCode === 'agreement_changed') void session.look()
    }
  }

  return (
    <Dialog open fullWidth maxWidth="md" fullScreen={compact} aria-labelledby="agreement-title">
      <DialogTitle id="agreement-title">{agreement.title}</DialogTitle>
      <DialogContent dividers tabIndex={0}>
        <MarkdownText text={agreement.text} />
      </DialogContent>
      <Stack spacing={1} sx={{ px: 3, pt: 1.5 }}>
        <FormControlLabel control={<Checkbox checked={read} disabled={busy} onChange={(e) => setRead(e.target.checked)} />} label="I have read this and I agree to it" />
        <Typography variant="body2" color="text.secondary">Axiom opens once you have agreed. If you would rather decide later, sign out: nothing of yours is changed or removed.</Typography>
        {error && <Alert severity="error">{error}</Alert>}
      </Stack>
      <DialogActions sx={{ px: 3, py: 2 }}>
        <Button disabled={busy} onClick={() => void session.logout()}>Sign out</Button>
        <Button variant="contained" disabled={!read || busy} onClick={() => void accept()}>Agree and continue</Button>
      </DialogActions>
    </Dialog>
  )
}
