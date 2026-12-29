import { useState } from 'react'
import { Alert, Button, Dialog, DialogActions, DialogContent, DialogTitle, Stack, Typography } from '@mui/material'
import { AppCatalog, type AppTrial } from '../../services/AppCatalog.ts'
import { useViewerZone } from '../../time/zone.ts'
import { chargeLines, limitsLine, trialLine, trialPrice } from './subscriptionText.ts'

// A tenant's free trial (forge 88k-5b): until when, what it will cost, what
// it limits, and, for who may pay, Start now, which charges the card today.
export function TrialNotice({ trial, tenant, mayPay }: { trial: AppTrial; tenant: string; mayPay: boolean }) {
  const zone = useViewerZone()
  const [asking, setAsking] = useState(false)
  const [busy, setBusy] = useState(false)
  const [error, setError] = useState<string>()
  const start = async () => {
    setBusy(true)
    setError(undefined)
    try {
      await AppCatalog.startNow(tenant)
      setAsking(false)
    } catch (err) {
      setError((err as Error).message)
    } finally {
      setBusy(false)
    }
  }
  const lines = chargeLines(trial)
  const [price, period] = trialPrice(trial).split(' a ')
  const every = period ? `every ${period}` : 'at the end of each period'
  return (
    <>
      <Alert
        severity="info"
        action={
          mayPay && (
            <Button color="inherit" size="small" sx={{ whiteSpace: 'nowrap' }} onClick={() => setAsking(true)}>
              Start now
            </Button>
          )
        }
      >
        {trialLine(trial, zone)}
        {trial.limits && (
          <Typography variant="body2" color="text.secondary">
            {limitsLine(trial)}
          </Typography>
        )}
      </Alert>
      <Dialog open={asking} onClose={busy ? undefined : () => setAsking(false)} fullWidth maxWidth="xs" aria-labelledby="start-now-title">
        <DialogTitle id="start-now-title">End the free trial and pay now?</DialogTitle>
        <DialogContent>
          <Stack spacing={1}>
            <Typography variant="body2">
              The card is charged {price} today, and then {every} until the subscription is canceled. The trial's limits are gone once it is paid.
            </Typography>
            {lines.length > 1 && lines.map((l) => <Typography key={l} variant="body2">{l}</Typography>)}
            {error && <Alert severity="error">{error}</Alert>}
          </Stack>
        </DialogContent>
        <DialogActions>
          <Button onClick={() => setAsking(false)} disabled={busy}>
            Cancel
          </Button>
          <Button variant="contained" onClick={() => void start()} disabled={busy}>
            Pay {price} now
          </Button>
        </DialogActions>
      </Dialog>
    </>
  )
}
