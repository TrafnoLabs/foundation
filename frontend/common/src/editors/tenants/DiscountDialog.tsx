// Making a discount, giving one to subscriptions, or both (forge 88m-2): a
// percentage off, or free, for some months. Money is taken off by Stripe,
// from the next bill on.

import { useState } from 'react'
import { Alert, Autocomplete, Button, Checkbox, Dialog, DialogActions, DialogContent, DialogTitle, FormControlLabel, MenuItem, Stack, TextField, Typography } from '@mui/material'
import { AppCatalog, type AppDiscount, type AppSubscription, type SaleItem } from '../../services/AppCatalog.ts'
import { dayBound, discountable, offLine } from './subscribers.ts'

const another = 'new'

interface Props {
  items: SaleItem[]
  discounts: AppDiscount[]
  // The subscriptions to give it to; none only makes one
  to: AppSubscription[]
  toName?: string // whose they are, such as "3 tenants"
  onClose: () => void
  onDone: (said: string) => void
}

function DiscountDialog({ items, discounts, to, toName, onClose, onDone }: Props) {
  const giving = to.length > 0
  const usable = giving ? discounts.filter((d) => d.active) : []
  const [which, setWhich] = useState(usable[0]?.id ?? another)
  const [name, setName] = useState('')
  const [percent, setPercent] = useState('50')
  const [months, setMonths] = useState('1')
  const [forItems, setForItems] = useState<SaleItem[]>([])
  const [offered, setOffered] = useState(!giving)
  const [from, setFrom] = useState('')
  const [until, setUntil] = useState('')
  const [busy, setBusy] = useState<string>()
  const [failed, setFailed] = useState<string[]>([])
  // One made whose giving failed for some: trying again gives that one
  const [made, setMade] = useState<string>()

  const making = which === another && !made
  const monthly = items.filter((i) => i.interval === 'month')
  const off = Number(percent)
  const long = Number(months)
  const chosen = making ? { items: forItems.map((i) => i.item) } : discounts.find((d) => d.id === (made ?? which))
  const takers = to.filter((x) => discountable(x, chosen))
  const replaced = takers.filter((x) => x.discount && x.discount !== (made ?? which)).length
  const whole = (n: number, max: number) => Number.isInteger(n) && n >= 1 && n <= max
  const problem = making
    ? !name.trim() || name.trim().length > 40
      ? 'Give it a name of at most 40 characters.'
      : !whole(off, 100)
        ? 'Take off 1 to 100 percent.'
        : !whole(long, 36)
          ? 'It runs for 1 to 36 months.'
          : offered && from && until && until < from
            ? 'It stops being offered before it begins.'
            : undefined
    : undefined

  const save = async () => {
    setFailed([])
    let id = made ?? which
    try {
      if (making) {
        setBusy('Making it…')
        const items = forItems.map((i) => i.item)
        id = (await AppCatalog.saveDiscount({ name: name.trim(), percent: off, months: long, items, offered, ...(offered && from ? { from: dayBound(from) } : {}), ...(offered && until ? { until: dayBound(until, true) } : {}) })).id
        setMade(id)
      }
    } catch (err) {
      setFailed([(err as Error).message])
      setBusy(undefined)
      return
    }
    const not: string[] = []
    let n = 0
    for (const x of takers) {
      setBusy(`Giving it, ${++n} of ${takers.length}…`)
      try {
        await AppCatalog.changeSubscription(x.subscription, { discount: id })
      } catch (err) {
        not.push(`${x.customer}, ${x.item}: ${(err as Error).message}`)
      }
    }
    setBusy(undefined)
    if (not.length) {
      setFailed(not)
      return
    }
    onDone(giving ? `The discount was given to ${takers.length === 1 ? '1 subscription' : `${takers.length} subscriptions`}. It shows here as soon as Stripe confirms it.` : 'The discount was made.')
  }

  const left = to.length - takers.length
  return (
    <Dialog open onClose={busy ? undefined : onClose} fullWidth maxWidth="sm">
      <DialogTitle>{giving ? `Give ${toName ?? 'them'} a discount` : 'New discount'}</DialogTitle>
      <DialogContent>
        <Stack spacing={2} sx={{ pt: 1 }}>
          {giving && usable.length > 0 && (
            <TextField select size="small" label="Discount" value={which} disabled={!!made || !!busy} onChange={(e) => setWhich(e.target.value)}>
              {usable.map((d) => (
                <MenuItem key={d.id} value={d.id}>
                  {d.name}: {offLine(d)}
                </MenuItem>
              ))}
              <MenuItem value={another}>A new one…</MenuItem>
            </TextField>
          )}
          {which === another && (
            <>
              <TextField autoFocus size="small" label="Name" helperText="Customers see it on their bill" placeholder="Holidays" value={name} disabled={!!made} onChange={(e) => setName(e.target.value)} />
              <Stack direction="row" spacing={2}>
                <TextField size="small" label="Percent off" helperText={off === 100 ? 'Free' : 'For the first month free, 100'} value={percent} disabled={!!made} onChange={(e) => setPercent(e.target.value)} slotProps={{ htmlInput: { inputMode: 'numeric' } }} sx={{ flex: 1 }} />
                <TextField size="small" label="For how many months" helperText="Then the whole price again" value={months} disabled={!!made} onChange={(e) => setMonths(e.target.value)} slotProps={{ htmlInput: { inputMode: 'numeric' } }} sx={{ flex: 1 }} />
              </Stack>
              <Autocomplete
                multiple
                size="small"
                options={monthly}
                disabled={!!made}
                getOptionLabel={(i) => i.name}
                isOptionEqualToValue={(a, b) => a.item === b.item}
                value={forItems}
                onChange={(_, v) => setForItems(v)}
                renderInput={(params) => <TextField {...params} label="What it is for" placeholder={forItems.length ? '' : 'Everything billed monthly'} slotProps={{ ...params.slotProps, inputLabel: { ...params.slotProps.inputLabel, shrink: true } }} />}
              />
              <FormControlLabel control={<Checkbox checked={offered} disabled={!!made} onChange={(e) => setOffered(e.target.checked)} />} label="Give it to everyone who subscribes to it for the first time" />
              {offered && (
                <Stack direction="row" spacing={2}>
                  <TextField size="small" type="date" label="From" helperText="Empty: from now" value={from} disabled={!!made} onChange={(e) => setFrom(e.target.value)} slotProps={{ inputLabel: { shrink: true } }} sx={{ flex: 1 }} />
                  <TextField size="small" type="date" label="Last day" helperText="Empty: until you stop it" value={until} disabled={!!made} onChange={(e) => setUntil(e.target.value)} slotProps={{ inputLabel: { shrink: true } }} sx={{ flex: 1 }} />
                </Stack>
              )}
            </>
          )}
          <Typography variant="body2" color="text.secondary">
            {giving
              ? `${takers.length === 1 ? '1 subscription gets' : `${takers.length} subscriptions get`} it from the next bill on.${replaced ? ` It takes the place of the discount ${replaced === 1 ? '1 of them has' : `${replaced} of them have`} now.` : ''}${left ? ` ${left === 1 ? '1 is' : `${left} are`} left out: a discount is only for what is billed monthly${chosen?.items.length ? ' and what it was made for' : ''}.` : ''}`
              : 'What it takes off cannot be changed later. You can stop it at any time; whoever has it by then keeps it until it ends.'}
          </Typography>
          {failed.length > 0 && (
            <Alert severity="error">
              {made && 'The discount was made. '}
              {failed.map((f) => (
                <div key={f}>{f}</div>
              ))}
            </Alert>
          )}
        </Stack>
      </DialogContent>
      <DialogActions>
        {busy && (
          <Typography variant="body2" color="text.secondary" sx={{ mr: 'auto', pl: 2 }}>
            {busy}
          </Typography>
        )}
        <Button onClick={onClose} disabled={!!busy}>
          {made ? 'Close' : 'Cancel'}
        </Button>
        <Button variant="contained" title={problem} disabled={!!busy || !!problem || (giving && takers.length === 0)} onClick={() => void save()}>
          {failed.length ? 'Try again' : giving ? 'Give discount' : 'Make discount'}
        </Button>
      </DialogActions>
    </Dialog>
  )
}

export default DiscountDialog
