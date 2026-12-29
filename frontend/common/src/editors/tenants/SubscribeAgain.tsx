// Subscribing again to what ended (forge 88k-4b): a bundle and the plan
// charged beside it come back together, on the card their customer gave,
// after one press that says what is charged.

import { useCallback, useEffect, useState } from 'react'
import { Alert, Button, CircularProgress, Dialog, DialogActions, DialogContent, DialogTitle, Stack, Typography } from '@mui/material'
import { AppCatalog, type AppAgain, type StoppedSubscription } from '../../services/AppCatalog.ts'
import { ServiceError } from '../../services/http/client.ts'
import { PayButton } from './PayButton.tsx'
import { chargeLines, trialPrice } from './subscriptionText.ts'

function SubscribeAgain({ tenant, stopped, onClose }: { tenant: string; stopped: StoppedSubscription; onClose: () => void }) {
  const { subscription, paid } = stopped
  const [offer, setOffer] = useState<AppAgain>()
  const [failed, setFailed] = useState<string>()
  const [busy, setBusy] = useState(false)
  const read = useCallback(() => {
    AppCatalog.again(tenant, subscription).then(setOffer, (err: unknown) => {
      // subscribed to by somebody else meanwhile
      if (err instanceof ServiceError && err.errorCode === 'subscribed_already') onClose()
      else setFailed((err as Error).message)
    })
  }, [tenant, subscription, onClose])
  useEffect(() => {
    read()
    // back from the page where a card is given
    window.addEventListener('focus', read)
    return () => window.removeEventListener('focus', read)
  }, [read])
  const pay = async () => {
    if (!offer) return
    setBusy(true)
    setFailed(undefined)
    try {
      await AppCatalog.startAgain(tenant, subscription, offer.total)
      onClose()
    } catch (err) {
      setFailed((err as Error).message)
      read() // the price, or what is left of it to pay, may be another
    } finally {
      setBusy(false)
    }
  }
  const lines = offer ? chargeLines(offer) : []
  const [price, period] = offer ? trialPrice(offer).split(' a ') : ['']
  const card = offer?.card
  return (
    <Dialog open onClose={busy ? undefined : onClose} fullWidth maxWidth="xs" aria-labelledby="again-title">
      <DialogTitle id="again-title">{paid.trial ? `Subscribe to ${paid.with}?` : `Subscribe to ${paid.with} again?`}</DialogTitle>
      <DialogContent>
        <Stack spacing={1}>
          {!offer && !failed && <CircularProgress size={20} aria-label="Reading the price" />}
          {offer && (
            <>
              <Typography variant="body2">Everything opens again as you left it.</Typography>
              {lines.length > 1 && lines.map((l) => <Typography key={l} variant="body2">{l}</Typography>)}
              <Typography variant="body2">
                {card
                  ? `Your card${card.last4 ? ` ending in ${card.last4}` : ''} is charged ${price} today, and then ${period ? `every ${period}` : 'at the end of each period'} until you cancel.`
                  : `It costs ${trialPrice(offer)}, from today until you cancel. There is no card to charge: add one first, then come back here.`}
              </Typography>
            </>
          )}
          {failed && <Alert severity="error">{failed}</Alert>}
        </Stack>
      </DialogContent>
      <DialogActions sx={{ flexWrap: 'wrap', rowGap: 0.5 }}>
        <Button onClick={onClose} disabled={busy}>
          Not now
        </Button>
        {offer && <PayButton tenant={tenant} subscription={subscription} onError={setFailed} label={card ? 'Change card' : 'Add a card'} card />}
        {card && (
          <Button variant="contained" onClick={() => void pay()} disabled={busy}>
            Pay {price} now
          </Button>
        )}
      </DialogActions>
    </Dialog>
  )
}

// What a subscription that is not paid can be brought back with: paying
// what is open on it, or, once it is over, subscribing again
export function StoppedButton({ tenant, stopped, onError }: { tenant: string; stopped: StoppedSubscription; onError: (message: string) => void }) {
  const [open, setOpen] = useState(false)
  const close = useCallback(() => setOpen(false), [])
  if (!stopped.ended) return <PayButton tenant={tenant} subscription={stopped.subscription} onError={onError} label={stopped.paid.trial ? 'Subscribe' : undefined} />
  return (
    <>
      <Button color="inherit" size="small" onClick={() => setOpen(true)} sx={{ whiteSpace: 'nowrap' }}>
        {stopped.paid.trial ? 'Subscribe' : 'Subscribe again'}
      </Button>
      {open && <SubscribeAgain tenant={tenant} stopped={stopped} onClose={close} />}
    </>
  )
}
