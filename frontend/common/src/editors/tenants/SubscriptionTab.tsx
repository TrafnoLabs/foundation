// Administration › Tenants › a tenant › Subscription (forge 88m-1): what it
// subscribes to and for how many, changed in Stripe; and a link for its
// customer to subscribe to something else.

import { useState } from 'react'
import { Alert, Box, Button, CircularProgress, Dialog, DialogActions, DialogContent, DialogTitle, MenuItem, Paper, Stack, TextField, Typography } from '@mui/material'
import { AppCatalog, type AppSales, type AppSubscription } from '../../services/AppCatalog.ts'
import type { TenantSummary } from '../../services/Tenants.ts'
import { stampText } from '../../time/format.ts'
import { useViewerZone } from '../../time/zone.ts'
import DiscountDialog from './DiscountDialog.tsx'
import Standing from './Standing.tsx'
import { changeable, discountable, hasLine, money, offLine, people, subscribersOf } from './subscribers.ts'

// What Stripe was asked for and Billing does not show yet
interface Asked {
  quantity?: number
  ends?: 'yes' | 'no'
  discount?: string
}

const shows = (x: AppSubscription, a: Asked) =>
  (a.quantity === undefined || x.quantity === a.quantity) && (a.ends === undefined || x.paid.ends === (a.ends === 'yes')) && (a.discount !== 'none' || (!x.discount && !x.nextDiscount))

function OneSubscription({ x, sales, onDiscount }: { x: AppSubscription; sales: AppSales; onDiscount: () => void }) {
  const zone = useViewerZone()
  const day = (at: string) => stampText(at, 'date', { zone })
  const next = sales.discounts.find((d) => d.id === x.nextDiscount && d.active)
  const [typed, setTyped] = useState<string>()
  const [asked, setAsked] = useState<Asked>()
  const [busy, setBusy] = useState(false)
  const [ending, setEnding] = useState(false)
  const [failed, setFailed] = useState<string>()
  const waiting = !!asked && !shows(x, asked)
  const may = sales.manages && changeable(x)
  const n = Number(typed)
  const valid = Number.isInteger(n) && n >= 1 && n <= 10000
  const every = x.interval === 'year' ? 'a year' : 'a month'
  const cents = Math.round(Number(x.rate) * 100)
  const full = (q: number) => money(cents * q, sales.currency)
  const change = async (to: Asked) => {
    setFailed(undefined)
    setBusy(true)
    try {
      await AppCatalog.changeSubscription(x.subscription, to)
      setAsked(to)
      setTyped(undefined)
    } catch (err) {
      setFailed((err as Error).message)
    } finally {
      setBusy(false)
    }
  }
  const label = x.extra ? 'Extra people' : 'How many'
  return (
    <Paper variant="outlined" sx={{ p: 2 }} role="group" aria-label={x.item}>
      <Stack spacing={1.5}>
        <Stack direction="row" spacing={1} useFlexGap sx={{ alignItems: 'center', flexWrap: 'wrap' }}>
          <Typography variant="subtitle1" component="h4" sx={{ flex: 1 }}>
            {x.item}
          </Typography>
          <Standing paid={x.paid} status={x.status} zone={zone} />
        </Stack>
        <Typography variant="body2" color="text.secondary">
          {x.rate ? `${full(x.quantity)} ${every}${x.quantity > 1 ? `, ${money(cents, sales.currency)} each` : ''}` : ''}
          {x.status === 'trialing' ? `, on a trial until ${stampText(x.paid.until, 'date', { zone })}` : ''}
          {x.extra ? '' : `. Includes ${x.people ? people(x.people) : 'as many people as there are'}`}
          {x.discount ? `. ${x.discountName}: ${hasLine(x, day)}` : ''}
          {next ? `. ${next.name} begins ${day(next.from)}: ${offLine(next, day)}` : ''}
          {x.next ? `. Changes to ${x.next} on ${stampText(x.paid.until, 'date', { zone })}` : ''}
        </Typography>
        {may && (
          <Stack direction="row" spacing={1} useFlexGap sx={{ alignItems: 'center', flexWrap: 'wrap' }}>
            <TextField
              size="small"
              label={label}
              value={typed ?? String(x.quantity)}
              disabled={busy || waiting}
              error={typed !== undefined && !valid}
              onChange={(e) => setTyped(e.target.value)}
              slotProps={{ htmlInput: { inputMode: 'numeric', 'aria-label': `${label} of ${x.item}` } }}
              sx={{ width: 120 }}
            />
            {typed !== undefined && valid && n !== x.quantity && (
              <Button variant="contained" size="small" disabled={busy} onClick={() => void change({ quantity: n })}>
                Change to {n}
              </Button>
            )}
            <Button size="small" disabled={busy || waiting || !discountable(x)} title={x.interval === 'month' ? undefined : 'Only what is billed monthly takes a discount'} onClick={onDiscount}>
              {x.discount ? 'Another discount…' : 'Discount…'}
            </Button>
            {(x.discount || next) && (
              <Button size="small" disabled={busy || waiting} onClick={() => void change({ discount: 'none' })}>
                End discount
              </Button>
            )}
            {x.paid.ends ? (
              <Button size="small" disabled={busy || waiting} onClick={() => void change({ ends: 'no' })}>
                Keep it after all
              </Button>
            ) : (
              <Button size="small" color="error" disabled={busy || waiting} onClick={() => setEnding(true)}>
                End it…
              </Button>
            )}
          </Stack>
        )}
        {typed !== undefined && valid && n !== x.quantity && x.rate && (
          <Typography variant="body2" color="text.secondary">
            {full(n)} {every} from now on. The difference for the rest of this {x.interval} is on the next bill.
          </Typography>
        )}
        {waiting && (
          <Typography variant="body2" color="text.secondary" role="status">
            Stripe has the change. It shows here as soon as Stripe confirms it.
          </Typography>
        )}
        {failed && (
          <Alert severity="error" onClose={() => setFailed(undefined)}>
            {failed}
          </Alert>
        )}
      </Stack>
      <Dialog open={ending} onClose={() => setEnding(false)}>
        <DialogTitle>End {x.item}?</DialogTitle>
        <DialogContent>
          <Typography variant="body2">
            It goes on until {x.paid.until ? stampText(x.paid.until, 'date', { zone }) : 'the end of what is paid'} and is not billed again. You can keep it after all until then. Nothing is deleted.
          </Typography>
        </DialogContent>
        <DialogActions>
          <Button onClick={() => setEnding(false)}>Cancel</Button>
          <Button
            color="error"
            onClick={() => {
              setEnding(false)
              void change({ ends: 'yes' })
            }}
          >
            End it
          </Button>
        </DialogActions>
      </Dialog>
    </Paper>
  )
}

// A link where the tenant's customer subscribes to something else
function AddLink({ tenant, sales }: { tenant: TenantSummary; sales: AppSales }) {
  const [item, setItem] = useState('')
  const [quantity, setQuantity] = useState('1')
  const [link, setLink] = useState<{ url: string; discount: string }>()
  const [copied, setCopied] = useState(false)
  const [busy, setBusy] = useState(false)
  const [failed, setFailed] = useState<string>()
  const n = Number(quantity)
  const choose = (to: () => void) => {
    to()
    setLink(undefined)
    setCopied(false)
  }
  const make = async () => {
    setBusy(true)
    setFailed(undefined)
    try {
      setLink(await AppCatalog.subscribeLink(tenant.id, item, n))
    } catch (err) {
      setFailed((err as Error).message)
    } finally {
      setBusy(false)
    }
  }
  return (
    <Stack spacing={1}>
      <Typography variant="subtitle1" component="h3">
        Add something
      </Typography>
      <Typography variant="body2" color="text.secondary">
        Makes a page where {tenant.name} pays for something else by card. Send the link to them; what they buy opens here by itself.
      </Typography>
      <Stack direction="row" spacing={1} useFlexGap sx={{ flexWrap: 'wrap' }}>
        <TextField select size="small" label="What" value={item} onChange={(e) => choose(() => setItem(e.target.value))} sx={{ minWidth: 260 }}>
          {sales.items
            .filter((i) => i.app)
            .map((i) => (
              <MenuItem key={i.item} value={i.item}>
                {i.name}, {i.price}
              </MenuItem>
            ))}
        </TextField>
        <TextField size="small" label="How many" value={quantity} onChange={(e) => choose(() => setQuantity(e.target.value))} slotProps={{ htmlInput: { inputMode: 'numeric' } }} sx={{ width: 110 }} />
        <Button variant="outlined" disabled={busy || !item || !Number.isInteger(n) || n < 1 || n > 10000} onClick={() => void make()}>
          Make link
        </Button>
      </Stack>
      {link && (
        <Stack direction="row" spacing={1} sx={{ alignItems: 'center' }}>
          <TextField size="small" label="Link to pay" value={link.url} helperText={link.discount || undefined} slotProps={{ htmlInput: { readOnly: true } }} sx={{ flex: 1, maxWidth: 560 }} onFocus={(e) => e.target.select()} />
          <Button onClick={() => navigator.clipboard?.writeText(link.url).then(() => setCopied(true), () => setFailed('It could not be copied: select the link and copy it.'))}>{copied ? 'Copied' : 'Copy'}</Button>
        </Stack>
      )}
      {failed && (
        <Alert severity="error" onClose={() => setFailed(undefined)}>
          {failed}
        </Alert>
      )}
    </Stack>
  )
}

function SubscriptionTab({ tenant, sales, error }: { tenant: TenantSummary; sales?: AppSales; error?: string }) {
  const [giving, setGiving] = useState<AppSubscription[]>()
  const [said, setSaid] = useState<string>()
  if (error) return <Alert severity="error">{error}</Alert>
  if (!sales) return <CircularProgress size={24} aria-label="Loading" />
  const who = subscribersOf(sales, () => tenant.name).find((s) => s.tenantId === tenant.id)
  return (
    <Stack spacing={2} sx={{ maxWidth: 820 }}>
      {said && (
        <Alert severity="success" onClose={() => setSaid(undefined)}>
          {said}
        </Alert>
      )}
      {!who ? (
        <Typography variant="body2" color="text.secondary">
          {tenant.name} subscribes to nothing. Make its first link in Billing, for its customer, and then choose the subscription's tenant in Administration › Application catalog › Subscriptions.
        </Typography>
      ) : (
        <>
          <Typography variant="body2" color="text.secondary">
            Paid by {who.customer}, {money(who.monthly, sales.currency)} a month now.
            {who.named.map((n) => ` ${n.name}: ${n.named}${n.limit ? ` of ${n.limit}` : ''} people named.`).join('')}
          </Typography>
          {!sales.manages && <Alert severity="info">To change subscriptions here, press Update on Billing in the tenant that sells them, under Applications.</Alert>}
          {who.subscriptions.map((x) => (
            <OneSubscription key={x.subscription} x={x} sales={sales} onDiscount={() => setGiving([x])} />
          ))}
          <Box sx={{ pt: 1 }}>
            <AddLink tenant={tenant} sales={sales} />
          </Box>
        </>
      )}
      {giving && (
        <DiscountDialog
          items={sales.items}
          discounts={sales.discounts}
          to={giving}
          toName={tenant.name}
          onClose={() => setGiving(undefined)}
          onDone={(text) => {
            setGiving(undefined)
            setSaid(text)
          }}
        />
      )}
    </Stack>
  )
}

export default SubscriptionTab
