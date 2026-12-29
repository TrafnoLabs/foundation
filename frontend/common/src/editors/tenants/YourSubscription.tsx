// What a workspace subscribes to, for who may pay it (forge 88k-4c): each
// subscription with its price and next bill, and changing, canceling or
// keeping it. A free trial has its own notice, so it is not told twice.

import { useState } from 'react'
import { Alert, Button, Dialog, DialogActions, DialogContent, DialogTitle, Paper, Stack, Typography } from '@mui/material'
import { AppCatalog, type AppStanding, type Subscribed } from '../../services/AppCatalog.ts'
import { stampText } from '../../time/format.ts'
import { useViewerZone } from '../../time/zone.ts'
import { ChangeButton } from './ChangeSubscription.tsx'
import { PayButton } from './PayButton.tsx'
import ReasonFields from './ReasonFields.tsx'
import { noReason } from './reason.ts'
import { hasLine, names, sentence } from './subscriptionText.ts'

function CancelDialog({ tenant, x, beside, onClose }: { tenant: string; x: Subscribed; beside: Subscribed[]; onClose: () => void }) {
  const zone = useViewerZone()
  const [why, setWhy] = useState(noReason)
  const [busy, setBusy] = useState(false)
  const [failed, setFailed] = useState<string>()
  const run = async () => {
    setBusy(true)
    setFailed(undefined)
    try {
      await AppCatalog.endSubscription(tenant, x.subscription, false, why.reason, why.text)
      onClose()
    } catch (err) {
      setFailed((err as Error).message)
      setBusy(false)
    }
  }
  return (
    <Dialog open onClose={busy ? undefined : onClose} fullWidth maxWidth="xs" aria-labelledby="end-title">
      <DialogTitle id="end-title">Cancel {x.name}?</DialogTitle>
      <DialogContent>
        <Stack spacing={2}>
          <Typography variant="body2">
            It is paid until {x.until ? stampText(x.until, 'date', { zone }) : 'the end of its period'}, and everything works until then. Nothing more is charged. After that, what was made with it can be read and exported, but not changed. You can subscribe again whenever you like.
          </Typography>
          {beside.length > 0 && <Typography variant="body2">{names(beside.map((b) => b.name))}, charged beside it, {beside.length === 1 ? 'is' : 'are'} canceled with it.</Typography>}
          <ReasonFields why={why} onChange={setWhy} />
          {failed && <Alert severity="error">{sentence(failed)}</Alert>}
        </Stack>
      </DialogContent>
      <DialogActions>
        <Button onClick={onClose} disabled={busy}>
          Keep it
        </Button>
        <Button variant="contained" onClick={() => void run()} disabled={busy}>
          Cancel {x.name}
        </Button>
      </DialogActions>
    </Dialog>
  )
}

function YourSubscription({ standing, tenant }: { standing: AppStanding; tenant: string }) {
  const zone = useViewerZone()
  const [canceling, setCanceling] = useState<string>()
  const [busy, setBusy] = useState(false)
  const [failed, setFailed] = useState<string>()
  const paid = standing.has.filter((x) => !x.trial)
  if (!standing.mayPay || !paid.length) return null
  const run = async (op: () => Promise<unknown>) => {
    setBusy(true)
    setFailed(undefined)
    try {
      await op()
    } catch (err) {
      setFailed((err as Error).message)
    } finally {
      setBusy(false)
    }
  }
  const asked = paid.find((x) => x.subscription === canceling)
  // The last bundle takes along what is charged beside it
  const last = !standing.has.some((x) => x.bundle && !x.ends && x.subscription !== canceling)
  return (
    <Paper variant="outlined" component="section" aria-labelledby="your-subscription" sx={{ p: 1.5 }}>
      <Typography id="your-subscription" variant="subtitle1" component="h3">
        Subscription
      </Typography>
      <Stack spacing={1}>
        {paid.map((x) => (
          <Stack key={x.subscription} direction="row" sx={{ flexWrap: 'wrap', alignItems: 'center', columnGap: 1 }}>
            <Typography variant="body2" color={x.unpaid ? 'error' : undefined} sx={{ flex: '1 1 260px', minWidth: 0 }}>
              {hasLine(x, standing.currency, zone)}
            </Typography>
            <Stack direction="row" sx={{ flexWrap: 'wrap', gap: 0.5 }}>
              {x.next && (
                <Button color="inherit" size="small" disabled={busy} onClick={() => void run(() => AppCatalog.changeBundle(tenant, x.subscription, x.item))}>
                  Keep {x.name}
                </Button>
              )}
              {x.change && <ChangeButton tenant={tenant} from={x} />}
              {x.bundle && <PayButton tenant={tenant} subscription={x.subscription} onError={setFailed} label="Change card" />}
              {x.end && x.ends && (
                <Button color="inherit" size="small" disabled={busy} onClick={() => void run(() => AppCatalog.endSubscription(tenant, x.subscription, true))}>
                  Keep it after all
                </Button>
              )}
              {x.end && !x.ends && (
                <Button color="inherit" size="small" onClick={() => setCanceling(x.subscription)}>
                  Cancel…
                </Button>
              )}
            </Stack>
          </Stack>
        ))}
        {failed && (
          <Alert severity="error" onClose={() => setFailed(undefined)}>
            {sentence(failed)}
          </Alert>
        )}
      </Stack>
      {asked && <CancelDialog tenant={tenant} x={asked} beside={last ? paid.filter((x) => !x.bundle && !x.ends) : []} onClose={() => setCanceling(undefined)} />}
    </Paper>
  )
}

export default YourSubscription
