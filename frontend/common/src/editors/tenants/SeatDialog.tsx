// Adding a seat to a tenant's subscription, its price said first, and with
// it the person who was waiting for one (forge 79b-1).

import { useEffect, useState } from 'react'
import { Alert, Button, CircularProgress, Dialog, DialogActions, DialogContent, DialogTitle, Typography } from '@mui/material'
import { AppCatalog, type SeatPrice } from '../../services/AppCatalog.ts'
import { stampText } from '../../time/format.ts'
import { useViewerZone } from '../../time/zone.ts'
import { PayButton } from './PayButton.tsx'
import { priceLine } from './seatText.ts'

function SeatDialog({ tenantId, person, onClose, onAdded }: { tenantId: string; person?: string; onClose: () => void; onAdded: () => Promise<unknown> }) {
  const [price, setPrice] = useState<SeatPrice>()
  const [failed, setFailed] = useState<string>()
  const [busy, setBusy] = useState(false)
  const zone = useViewerZone()
  useEffect(() => {
    AppCatalog.seatPrice(tenantId).then(setPrice, (err: unknown) => setFailed((err as Error).message))
  }, [tenantId])
  const add = async () => {
    if (!price) return
    // Opened in the click, so no popup blocker takes it for an ad
    const tab = price.link ? window.open('', '_blank') : null
    setBusy(true)
    setFailed(undefined)
    try {
      const { url } = await AppCatalog.addSeat(tenantId, price.seats)
      if (url) {
        if (tab) {
          tab.opener = null
          tab.location.href = url
        } else window.location.assign(url)
      } else {
        tab?.close()
        await onAdded()
      }
      onClose()
    } catch (err) {
      tab?.close()
      setFailed((err as Error).message)
      // The price or the number may be another by now
      AppCatalog.seatPrice(tenantId).then(setPrice, () => undefined)
    } finally {
      setBusy(false)
    }
  }
  return (
    <Dialog open onClose={onClose} maxWidth="xs" fullWidth>
      <DialogTitle>{person ? `Add a seat for ${person}` : 'Add a seat'}</DialogTitle>
      <DialogContent>
        {!price && !failed && <CircularProgress size={20} />}
        {price && <Typography variant="body2">{price.can ? priceLine(price, (at) => stampText(at, 'date', { zone })) : price.limited ? `${price.why}.` : 'This tenant takes as many people as it likes: nobody needs a seat.'}</Typography>}
        {price?.link && person && (
          <Typography variant="body2" color="text.secondary" sx={{ mt: 1 }}>
            Add {person} once it is paid.
          </Typography>
        )}
        {failed && <Alert severity="error" sx={{ mt: 1 }}>{failed}</Alert>}
      </DialogContent>
      <DialogActions>
        <Button onClick={onClose}>{price?.can === false ? 'Close' : 'Cancel'}</Button>
        {price?.unpaid && <PayButton tenant={tenantId} subscription={price.unpaid} onError={setFailed} />}
        {price?.can !== false && (
          <Button variant="contained" disabled={!price || busy} onClick={() => void add()}>
            {price?.link ? 'Go to pay' : 'Add the seat'}
          </Button>
        )}
      </DialogActions>
    </Dialog>
  )
}

export default SeatDialog
