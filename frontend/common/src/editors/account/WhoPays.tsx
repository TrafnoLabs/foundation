import { useState } from 'react'
import { Alert, Box, Button, Stack, Typography } from '@mui/material'
import { AppCatalog, type PersonalItem, type PersonalPlan, type PersonalPlans } from '../../services/AppCatalog.ts'
import { stampText } from '../../time/format.ts'
import { useViewerZone } from '../../time/zone.ts'
import type { Confirm } from './MyTenants.tsx'
import { pay } from './pay.ts'
import { answered, cost, leaving, mayPay, standing } from './payText.ts'
import { listed } from './personal.ts'

// A button for each way to pay, with its price
export function PayButtons({ items, currency, people, onPay }: { items: PersonalItem[]; currency: string; people: number; onPay: (item: string) => Promise<unknown> }) {
  const [busy, setBusy] = useState(false)
  return (
    <Stack direction="row" spacing={1} sx={{ flexWrap: 'wrap', rowGap: 1 }}>
      {items.map((it, i) => (
        <Button
          key={it.item} size="small" variant={i ? 'outlined' : 'contained'} disabled={busy}
          onClick={() => {
            setBusy(true)
            void onPay(it.item).finally(() => setBusy(false))
          }}
        >
          Pay {cost(it, people, currency)}
        </Button>
      ))}
    </Stack>
  )
}

// Who pays in a personal tenant: each for themselves, or one for everybody
// who says yes (forge 79b-3)
export function WhoPays({ name, plan, plans, others, act, confirm }: {
  name: string
  plan: PersonalPlan
  plans: PersonalPlans
  others: string[]
  act: (done: string | undefined, op: () => Promise<unknown>) => Promise<boolean>
  confirm: (c: Confirm) => void
}) {
  const zone = useViewerZone()
  const day = (at: string) => stampText(at, 'date', { zone })
  const { subscription: sub, payer } = plan
  if (!plans.items.length && !sub && !payer && !plan.offers) return null // nothing is sold here
  const set = (what: Parameters<typeof AppCatalog.setPersonalBill>[1], from?: string) => () => AppCatalog.setPersonalBill(plan.tenantId, what, from)
  const active = !!sub && !sub.unpaid
  const own = active && !sub.ends
  const paidUntil = sub?.until ? day(sub.until) : 'the end of what you paid for'

  const everybody = () => confirm({
    title: `Pay for everybody in ${name}?`,
    action: `Offer it to ${listed(others)}`,
    body: `${listed(others)} ${others.length > 1 ? 'are' : 'is'} asked first. Whoever says yes is on your bill, and you pay for as many people as that is. Nobody whom somebody else pays for costs you anything. You can go back to paying for yourself whenever you like.`,
    run: set('all'),
  })
  const stop = () => confirm({
    title: `Stop paying for ${name}?`,
    action: 'Stop paying',
    color: 'error',
    body: `It is paid until ${paidUntil}, and nothing changes before then. You can change your mind until that day.${plan.people.some((p) => p.billed) ? ' Those you pay for are told now, so that they can pay for themselves after it.' : ''}`,
    run: set('stop'),
  })

  return (
    <Box sx={{ mt: 1 }} role="group" aria-label={`Who pays for ${name}`}>
      <Typography variant="subtitle2" component="h3">Who pays</Typography>
      <Typography variant="body2" color={sub?.unpaid || plan.held ? 'error' : 'text.secondary'}>{standing(plan, plans.currency, day)}</Typography>
      {plan.goes && <Alert severity="warning" sx={{ mt: 1 }}>{leaving(plan, day)}</Alert>}
      {payer && !plan.answer && !payer.ends && (
        <Alert severity="info" icon={false} sx={{ mt: 1 }}>
          {payer.name} offers to pay for you too.{own && ` Your own subscription then ends on ${paidUntil}, and you are on their bill from that day.`}
          <Stack direction="row" spacing={1} sx={{ mt: 1 }}>
            <Button size="small" variant="contained" onClick={() => void act(undefined, set('yes', payer.userId))}>Yes, thank you</Button>
            <Button size="small" onClick={() => void act(undefined, set('no', payer.userId))}>No</Button>
          </Stack>
        </Alert>
      )}
      {plan.offers && plan.people.map((p) => <Typography key={p.userId} variant="body2" color="text.secondary">{p.name}: {answered(p, active)}</Typography>)}
      {mayPay(plan) && <Box sx={{ mt: 1 }}><PayButtons items={plans.items} currency={plans.currency} people={plan.pays} onPay={(item) => act(undefined, () => pay(plan.tenantId, item))} /></Box>}
      <Stack direction="row" spacing={1} sx={{ mt: 0.5, ml: -0.5, flexWrap: 'wrap' }}>
        {sub?.unpaid && <Button size="small" variant="contained" onClick={() => void act(undefined, () => pay(plan.tenantId, plans.items[0]?.item ?? ''))}>Pay the bill</Button>}
        {!payer && !plan.offers && others.length > 0 && (own || !sub) && <Button size="small" onClick={everybody}>Pay for everybody…</Button>}
        {plan.offers && <Button size="small" onClick={() => void act(undefined, set('mine'))}>Pay for myself only</Button>}
        {payer && plan.answer === 'yes' && <Button size="small" onClick={() => void act(undefined, set('no', payer.userId))}>Pay for myself instead</Button>}
        {payer && plan.answer === 'no' && !payer.ends && <Button size="small" onClick={() => void act(undefined, set('yes', payer.userId))}>Let {payer.name} pay</Button>}
        {active && sub.ends && !sub.unneeded && plan.answer !== 'yes' && <Button size="small" onClick={() => void act('It goes on.', set('keep'))}>Keep it</Button>}
        {own && <Button size="small" color="error" onClick={stop}>Stop…</Button>}
      </Stack>
    </Box>
  )
}
