// Changing a workspace's bundle, or paying it by the year (forge 88k-4c):
// what it can change to, what choosing one does, and one press that does
// just that. What is charged is read from Stripe, never worked out here.

import { useCallback, useEffect, useState } from 'react'
import { Alert, Box, Button, CircularProgress, Dialog, DialogActions, DialogContent, DialogTitle, FormControlLabel, Radio, RadioGroup, Stack, Typography } from '@mui/material'
import { AppCatalog, type AppBundle, type BundleChange, type Subscribed } from '../../services/AppCatalog.ts'
import { log } from '../../logging/index.ts'
import { stampText } from '../../time/format.ts'
import { useViewerZone } from '../../time/zone.ts'
import { PayButton } from './PayButton.tsx'
import { buttonPrice, changeLines, sentence } from './subscriptionText.ts'

function ChangeDialog({ tenant, from, onClose }: { tenant: string; from: Subscribed; onClose: () => void }) {
  const zone = useViewerZone()
  const { subscription } = from
  const [bundles, setBundles] = useState<AppBundle[]>()
  const [currency, setCurrency] = useState('usd')
  const [item, setItem] = useState('')
  const [change, setChange] = useState<BundleChange & { item: string }>()
  const [reading, setReading] = useState(0) // counts up to read it again
  const [failed, setFailed] = useState<string>()
  const [charged, setCharged] = useState<string>() // the card that failure was with
  const [busy, setBusy] = useState(false)
  useEffect(() => {
    let gone = false
    AppCatalog.changes(tenant, subscription).then(
      (r) => {
        if (gone) return
        setCurrency(r.currency)
        setBundles(r.bundles)
      },
      (err: unknown) => !gone && setFailed((err as Error).message),
    )
    return () => {
      gone = true
    }
  }, [tenant, subscription])
  useEffect(() => {
    if (!item) return
    let gone = false // another was chosen meanwhile
    AppCatalog.previewChange(tenant, subscription, item).then(
      (r) => !gone && setChange({ ...r, item }),
      (err: unknown) => {
        if (gone) return
        setChange(undefined)
        setFailed((err as Error).message)
      },
    )
    return () => {
      gone = true
    }
  }, [tenant, subscription, item, reading])
  const again = useCallback(() => setReading((n) => n + 1), [])
  useEffect(() => {
    // back from the page where a card is given
    window.addEventListener('focus', again)
    return () => window.removeEventListener('focus', again)
  }, [again])
  const choose = (to: string) => {
    setFailed(undefined)
    setCharged(undefined)
    setChange(undefined)
    setItem(to)
  }
  const run = async () => {
    if (!change) return
    setBusy(true)
    setFailed(undefined)
    setCharged(undefined)
    try {
      await AppCatalog.changeBundle(tenant, subscription, change.item, change)
      const to = bundles?.find((b) => b.item === change.item)
      if (change.now && to && to.app !== from.app) {
        // What was paid for is put in the menu; where that fails, or it is
        // there already, the list of applications has Install
        await AppCatalog.install(to.app, tenant).catch((err: unknown) => log.fromError(err).info('the new bundle is not installed'))
      }
      onClose()
    } catch (err) {
      setFailed((err as Error).message)
      setCharged(change.card?.last4)
      again() // what it costs may be another
    } finally {
      setBusy(false)
    }
  }
  const pays = !!change && change.now && !change.trial
  const press = !change ? 'Change' : pays && Number(change.today) > 0 ? `Pay ${buttonPrice(change.today, change.currency)} and change` : change.now ? 'Change now' : `Change on ${stampText(change.at, 'date', { zone })}`
  return (
    <Dialog open onClose={busy ? undefined : onClose} fullWidth maxWidth="sm" aria-labelledby="change-title">
      <DialogTitle id="change-title">Change from {from.name}</DialogTitle>
      <DialogContent>
        <Stack spacing={1.5}>
          {!bundles && !failed && <CircularProgress size={20} aria-label="Reading what there is" />}
          {bundles?.length === 0 && <Typography variant="body2">There is nothing else to change to now.</Typography>}
          {!!bundles?.length && (
            <RadioGroup aria-label="Change to" value={item} onChange={(e) => choose(e.target.value)}>
              {bundles.map((b) => (
                <FormControlLabel
                  key={b.item}
                  value={b.item}
                  disabled={busy}
                  control={<Radio size="small" />}
                  sx={{ alignItems: 'flex-start', py: 0.5 }}
                  label={
                    <Box sx={{ pt: 0.75 }}>
                      <Typography variant="body2">
                        {b.name}, {buttonPrice(b.amount, currency)} a {b.interval}
                      </Typography>
                      <Typography variant="body2" color="text.secondary">
                        {b.app === from.app ? 'What you have now' : b.holds.join(', ')}
                        {b.app === from.app && (b.interval === 'year' ? ', paid once a year' : ', paid each month')}
                      </Typography>
                    </Box>
                  }
                />
              ))}
            </RadioGroup>
          )}
          {item && !change && !failed && <CircularProgress size={20} aria-label="Reading the price" />}
          <Box aria-live="polite" sx={{ '& > * + *': { mt: 1 } }}>
            {change && changeLines(change, zone).map((l) => <Typography key={l} variant="body2">{l}</Typography>)}
            {busy && <Typography variant="body2">{change?.now ? 'Changing it and opening its applications. This may take a minute.' : 'Changing it.'}</Typography>}
            {pays && !change.card && <Typography variant="body2">There is no card to charge: add one first, then come back here.</Typography>}
          </Box>
          {failed && (!charged || !change || charged === change.card?.last4) && <Alert severity="error">{sentence(failed)}</Alert>}
        </Stack>
      </DialogContent>
      <DialogActions sx={{ flexWrap: 'wrap', rowGap: 0.5 }}>
        <Button onClick={onClose} disabled={busy}>
          Not now
        </Button>
        {pays && <PayButton tenant={tenant} subscription={subscription} onError={setFailed} label={change.card ? 'Change card' : 'Add a card'} />}
        <Button variant="contained" onClick={() => void run()} disabled={busy || !change || (pays && !change.card)}>
          {press}
        </Button>
      </DialogActions>
    </Dialog>
  )
}

export function ChangeButton({ tenant, from }: { tenant: string; from: Subscribed }) {
  const [open, setOpen] = useState(false)
  const close = useCallback(() => setOpen(false), [])
  return (
    <>
      <Button color="inherit" size="small" onClick={() => setOpen(true)}>
        Change…
      </Button>
      {open && <ChangeDialog tenant={tenant} from={from} onClose={close} />}
    </>
  )
}
