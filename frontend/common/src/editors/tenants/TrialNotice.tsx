import { useState } from 'react'
import { Alert, Button, Dialog, DialogActions, DialogContent, DialogTitle, Stack, Typography } from '@mui/material'
import { AppCatalog, type AppTrial, type Subscribed } from '../../services/AppCatalog.ts'
import { stampText } from '../../time/format.ts'
import { useViewerZone } from '../../time/zone.ts'
import { ChangeButton } from './ChangeSubscription.tsx'
import { PayButton } from './PayButton.tsx'
import ReasonFields from './ReasonFields.tsx'
import { noReason } from './reason.ts'
import { chargeLines, limitsLine, trialLine, trialPrice } from './subscriptionText.ts'

// A tenant's free trial (forge 88k-5b, 88k-4a): until when, what it will
// cost, what it limits, and, for who may pay, Start now, which charges the
// card today, Change card, Change (forge 88k-4c), and Cancel, which can be taken back until its end.
export function TrialNotice({ trial, tenant, mayPay, bundle }: { trial: AppTrial; tenant: string; mayPay: boolean; bundle?: Subscribed }) {
  const zone = useViewerZone()
  const [asking, setAsking] = useState<'start' | 'cancel'>()
  const [busy, setBusy] = useState(false)
  const [error, setError] = useState<string>()
  const [why, setWhy] = useState(noReason)
  const ask = (what: 'start' | 'cancel') => {
    setError(undefined)
    setAsking(what)
  }
  const run = async (op: () => Promise<unknown>) => {
    setBusy(true)
    setError(undefined)
    try {
      await op()
      setAsking(undefined)
    } catch (err) {
      setError((err as Error).message)
    } finally {
      setBusy(false)
    }
  }
  const close = busy ? undefined : () => setAsking(undefined)
  const until = stampText(trial.until, 'date', { zone })
  const lines = chargeLines(trial)
  const [price, period] = trialPrice(trial).split(' a ')
  const every = period ? `every ${period}` : 'at the end of each period'
  return (
    <>
      <Alert severity="info" slotProps={{ message: { sx: { minWidth: 0, flexGrow: 1 } } }}>
        {trialLine(trial, zone)}
        {trial.limits && (
          <Typography variant="body2" color="text.secondary">
            {limitsLine(trial)}
          </Typography>
        )}
        {error && !asking && (
          <Typography variant="body2" color="error" role="alert">
            {error}
          </Typography>
        )}
        {mayPay && (
          <Stack direction="row" sx={{ flexWrap: 'wrap', gap: 0.5, mt: 0.5, ml: -0.5 }}>
            <Button color="inherit" size="small" onClick={() => ask('start')}>
              Start now
            </Button>
            <PayButton tenant={tenant} subscription={trial.subscription} onError={setError} label="Change card" />
            {bundle?.change && <ChangeButton tenant={tenant} from={bundle} />}
            {(trial.ends || trial.stops.length > 0) && (
              <Button color="inherit" size="small" disabled={busy} onClick={() => void run(() => AppCatalog.cancelTrial(tenant, true))}>
                Keep it after all
              </Button>
            )}
            {!trial.ends && (
              <Button color="inherit" size="small" onClick={() => ask('cancel')}>
                Cancel…
              </Button>
            )}
          </Stack>
        )}
      </Alert>
      <Dialog open={asking === 'start'} onClose={close} fullWidth maxWidth="xs" aria-labelledby="start-now-title">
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
          <Button onClick={close} disabled={busy}>
            Cancel
          </Button>
          <Button variant="contained" onClick={() => void run(() => AppCatalog.startNow(tenant))} disabled={busy}>
            Pay {price} now
          </Button>
        </DialogActions>
      </Dialog>
      <Dialog open={asking === 'cancel'} onClose={close} fullWidth maxWidth="xs" aria-labelledby="cancel-trial-title">
        <DialogTitle id="cancel-trial-title">Cancel the free trial?</DialogTitle>
        <DialogContent>
          <Stack spacing={2}>
            <Typography variant="body2">
              Nothing is charged, and everything can still be used until {until}. After that, what was made here can be read and exported, but not changed.
            </Typography>
            <ReasonFields why={why} onChange={setWhy} />
            {error && <Alert severity="error">{error}</Alert>}
          </Stack>
        </DialogContent>
        <DialogActions>
          <Button onClick={close} disabled={busy}>
            Go on with the trial
          </Button>
          <Button variant="contained" onClick={() => void run(() => AppCatalog.cancelTrial(tenant, false, why.reason, why.text))} disabled={busy}>
            Cancel the trial
          </Button>
        </DialogActions>
      </Dialog>
    </>
  )
}
