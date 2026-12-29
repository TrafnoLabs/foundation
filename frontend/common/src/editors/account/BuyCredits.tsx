// Buying AI credits by card (forge 250b-4), in Account's AI tab: how many
// packs, what that comes to, and Stripe's form on a page of its own. The
// credits come when Stripe says they are paid, never because this page says so.

import { useState } from 'react'
import { Alert, Box, Button, FormControl, InputLabel, MenuItem, Select, Stack, Typography } from '@mui/material'
import { AICredits, type AICreditShop } from '../../services/AICredits.ts'

const some = [1, 2, 3, 5, 10, 20]

export default function BuyCredits({ offer }: { offer: NonNullable<AICreditShop['offer']> }) {
  const [packs, setPacks] = useState(1)
  const [busy, setBusy] = useState(false)
  const [notice, setNotice] = useState<{ severity: 'info' | 'error'; text: string }>()
  const credits = (n: number) => `${(n * offer.credits).toLocaleString()} credits`
  const buy = async () => {
    // Opened in the click, so no popup blocker takes it for an ad
    const tab = window.open('', '_blank')
    setBusy(true)
    setNotice(undefined)
    try {
      const url = await AICredits.buy(packs)
      if (tab) {
        tab.opener = null
        tab.location.href = url
        setNotice({ severity: 'info', text: 'Pay on the page that opened. The credits are added here as soon as the payment is through.' })
      } else window.location.assign(url)
    } catch (err) {
      tab?.close()
      setNotice({ severity: 'error', text: (err as Error).message })
    } finally {
      setBusy(false)
    }
  }
  return (
    <Stack spacing={1.5}>
      <Typography variant="subtitle2" component="h3">Buy credits</Typography>
      <Box sx={{ display: 'flex', flexWrap: 'wrap', gap: 1.5, alignItems: 'center' }}>
        <FormControl size="small" sx={{ minWidth: 220 }}>
          <InputLabel id="credit-packs">How many</InputLabel>
          <Select labelId="credit-packs" label="How many" value={packs} onChange={(e) => setPacks(Number(e.target.value))}>
            {some.filter((n) => n <= offer.most).map((n) => <MenuItem key={n} value={n}>{credits(n)} for ${n * offer.dollars}</MenuItem>)}
          </Select>
        </FormControl>
        <Button variant="contained" disabled={busy} onClick={() => void buy()}>Buy credits</Button>
      </Box>
      <Typography variant="body2" color="text.secondary">Paid once, by card. Nothing renews by itself, and bought credits do not expire.</Typography>
      {notice && <Alert severity={notice.severity} onClose={() => setNotice(undefined)}>{notice.text}</Alert>}
    </Stack>
  )
}
