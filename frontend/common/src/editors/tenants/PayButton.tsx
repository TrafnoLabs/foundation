import { useState } from 'react'
import { Button } from '@mui/material'
import { AppCatalog } from '../../services/AppCatalog.ts'

// Opens the payment provider's page where the subscription is paid, or its
// card changed
export function PayButton({ tenant, subscription, onError, label = 'Pay now', card }: { tenant: string; subscription: string; onError: (message: string) => void; label?: string; card?: boolean }) {
  const [busy, setBusy] = useState(false)
  const pay = async () => {
    // Opened in the click, so no popup blocker takes it for an ad
    const tab = window.open('', '_blank')
    setBusy(true)
    try {
      const { url } = await AppCatalog.payLink(tenant, subscription, card)
      if (tab) {
        tab.opener = null
        tab.location.href = url
      } else window.location.assign(url)
    } catch (err) {
      tab?.close()
      onError((err as Error).message)
    } finally {
      setBusy(false)
    }
  }
  return (
    <Button color="inherit" size="small" disabled={busy} onClick={() => void pay()} sx={{ whiteSpace: 'nowrap' }}>
      {label}
    </Button>
  )
}
