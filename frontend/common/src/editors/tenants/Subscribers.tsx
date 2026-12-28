// Administration › Tenants › Subscribers (forge 88m-1): every tenant that
// subscribes, to what, for how many people more and what it brings a month,
// with the discounts given to them (forge 88m-2). Billing and Stripe say
// all of it; what is changed here is changed there.

import { useState } from 'react'
import { Alert, Box, Button, Checkbox, Chip, CircularProgress, Dialog, DialogActions, DialogContent, DialogTitle, Link, Stack, Table, TableBody, TableCell, TableHead, TableRow, Typography } from '@mui/material'
import ListSearchBox from '../../search/ListSearchBox.tsx'
import { useListSearch } from '../../search/useListSearch.ts'
import { AppCatalog, type AppDiscount, type AppSales, type AppSubscription } from '../../services/AppCatalog.ts'
import type { TenantSummary } from '../../services/Tenants.ts'
import { stampText } from '../../time/format.ts'
import { useViewerZone } from '../../time/zone.ts'
import DiscountDialog from './DiscountDialog.tsx'
import Standing from './Standing.tsx'
import { changeable, current, discountable, money, offLine, soldOf, subscribersOf, unitsLine, type Subscriber } from './subscribers.ts'

function Figure({ label, value }: { label: string; value: string | number }) {
  return (
    <Box sx={{ minWidth: 120 }}>
      <Typography variant="h5" component="p">
        {value}
      </Typography>
      <Typography variant="body2" color="text.secondary">
        {label}
      </Typography>
    </Box>
  )
}

// The discount a subscription has now
function Off({ x, zone }: { x: AppSubscription; zone?: string }) {
  if (!x.discount) return null
  return <Chip size="small" color="info" variant="outlined" title={x.discountName} label={`${x.discountOff === 100 ? 'Free' : `${x.discountOff}% off`} until ${stampText(x.discountUntil, 'date', { zone })}`} />
}

function offeredLine(d: AppDiscount, zone?: string): string {
  if (!d.offered) return 'Only whom you give it to'
  const from = d.from && new Date(d.from) > new Date() ? ` from ${stampText(d.from, 'date', { zone })}` : ''
  // it ends with the day before
  const last = d.until ? new Date(new Date(d.until).getTime() - 1).toISOString() : ''
  if (last && new Date(last) < new Date()) return `New subscribers, until ${stampText(last, 'date', { zone })} (over)`
  return `New subscribers${from}${last ? ` until ${stampText(last, 'date', { zone })}` : ''}`
}

function Subscribers({ sales, error, tenants, onOpen }: { sales?: AppSales; error?: string; tenants: TenantSummary[]; onOpen: (tenantId: string) => void }) {
  const zone = useViewerZone()
  const [picked, setPicked] = useState<string[]>([])
  const [giving, setGiving] = useState<{ to: AppSubscription[]; name?: string }>()
  const [stopping, setStopping] = useState<AppDiscount>()
  const [said, setSaid] = useState<string>()
  const [failed, setFailed] = useState<string>()
  const all = sales ? subscribersOf(sales, (id) => tenants.find((t) => t.id === id)?.name) : []
  const { shown, needed, box } = useListSearch(all, (s) => ({ id: s.key, title: s.name, keywords: s.customer, text: s.subscriptions.map((x) => `${x.item} ${x.status} ${x.discountName}`).join(' ') }))
  if (error) return <Alert severity="error">{error}</Alert>
  if (!sales) return <CircularProgress size={24} aria-label="Loading" />

  const now = all.filter((s) => s.subscriptions.some(current))
  const mayTake = (s: Subscriber) => s.subscriptions.some((x) => discountable(x))
  const chosen = all.filter((s) => picked.includes(s.key) && mayTake(s))
  const sold = soldOf(sales.subscriptions)
  const itemName = (id: string) => sales.items.find((i) => i.item === id)?.name ?? id
  const takers = shown.filter(mayTake)
  const everyone = takers.length > 0 && takers.every((s) => picked.includes(s.key))

  return (
    <Stack spacing={3}>
      {(sales.problem || !sales.seller) && <Alert severity="info">{sales.problem ?? 'Nobody sells applications yet. Choose the tenant whose Billing does in Administration › Application catalog › Subscriptions.'}</Alert>}
      {sales.seller && !sales.problem && !sales.manages && (
        <Alert severity="info">To change subscriptions and give discounts here, press Update on Billing in {tenants.find((t) => t.id === sales.seller)?.name ?? 'the tenant that sells them'} › Applications.</Alert>
      )}
      {failed && (
        <Alert severity="error" onClose={() => setFailed(undefined)}>
          {failed}
        </Alert>
      )}
      {said && (
        <Alert severity="success" onClose={() => setSaid(undefined)}>
          {said}
        </Alert>
      )}
      <Stack direction="row" spacing={4} useFlexGap sx={{ flexWrap: 'wrap' }}>
        <Figure label={now.length === 1 ? 'Subscriber' : 'Subscribers'} value={now.length} />
        <Figure label="On a trial" value={now.filter((s) => s.trying && !s.paying).length} />
        <Figure label="Extra people" value={now.reduce((n, s) => n + s.extraPeople, 0)} />
        <Figure label="A month" value={money(all.reduce((n, s) => n + s.monthly, 0), sales.currency)} />
      </Stack>
      {sold.length > 0 && (
        <Table size="small" aria-label="What they subscribe to" sx={{ maxWidth: 760 }}>
          <TableHead>
            <TableRow>
              <TableCell>What they subscribe to</TableCell>
              <TableCell align="right">Subscribers</TableCell>
              <TableCell align="right" sx={{ whiteSpace: 'nowrap' }}>Extra people</TableCell>
              <TableCell align="right" sx={{ whiteSpace: 'nowrap' }}>A month</TableCell>
            </TableRow>
          </TableHead>
          <TableBody>
            {sold.map((s) => (
              <TableRow key={s.itemId}>
                <TableCell>
                  {s.name}
                  {s.interval === 'year' && !/year/i.test(s.name) ? ', yearly' : ''}
                </TableCell>
                <TableCell align="right">{s.subscribers}</TableCell>
                <TableCell align="right">{s.extra ? s.units : ''}</TableCell>
                <TableCell align="right">{money(s.monthly, sales.currency)}</TableCell>
              </TableRow>
            ))}
          </TableBody>
        </Table>
      )}
      <Stack spacing={1}>
        <Stack direction="row" spacing={2} sx={{ alignItems: 'center' }}>
          <Typography variant="subtitle1" component="h3" sx={{ flex: 1 }}>
            Tenants that subscribe
          </Typography>
          <Button variant="outlined" size="small" disabled={!sales.manages || chosen.length === 0} onClick={() => setGiving({ to: chosen.flatMap((s) => s.subscriptions.filter(changeable)), name: chosen.length === 1 ? chosen[0].name : `${chosen.length} tenants` })}>
            {chosen.length ? `Give ${chosen.length} a discount…` : 'Give a discount…'}
          </Button>
        </Stack>
        {needed && <ListSearchBox {...box} label="Search subscribers" sx={{ maxWidth: 420 }} />}
        {all.length === 0 ? (
          <Typography variant="body2" color="text.secondary">
            Nobody has subscribed yet.
          </Typography>
        ) : (
          <Table size="small" aria-label="Tenants that subscribe">
            <TableHead>
              <TableRow>
                <TableCell padding="checkbox">
                  <Checkbox
                    size="small"
                    checked={everyone}
                    indeterminate={!everyone && takers.some((s) => picked.includes(s.key))}
                    disabled={!sales.manages || takers.length === 0}
                    onChange={() => setPicked(everyone ? picked.filter((k) => !takers.some((s) => s.key === k)) : [...new Set([...picked, ...takers.map((s) => s.key)])])}
                    slotProps={{ input: { 'aria-label': 'Choose all that can have a discount' } }}
                  />
                </TableCell>
                <TableCell>Tenant</TableCell>
                <TableCell>Subscribes to</TableCell>
                <TableCell align="right" sx={{ whiteSpace: 'nowrap' }}>Extra people</TableCell>
                <TableCell align="right" sx={{ whiteSpace: 'nowrap' }}>A month</TableCell>
              </TableRow>
            </TableHead>
            <TableBody>
              {shown.map((s) => (
                <TableRow key={s.key} sx={{ verticalAlign: 'top' }}>
                  <TableCell padding="checkbox">
                    <Checkbox
                      size="small"
                      checked={picked.includes(s.key)}
                      disabled={!sales.manages || !mayTake(s)}
                      title={mayTake(s) ? undefined : 'Nothing it subscribes to is billed monthly now'}
                      onChange={(e) => setPicked(e.target.checked ? [...picked, s.key] : picked.filter((k) => k !== s.key))}
                      slotProps={{ input: { 'aria-label': `Choose ${s.name}` } }}
                    />
                  </TableCell>
                  <TableCell>
                    {s.tenantId ? (
                      <Link component="button" onClick={() => onOpen(s.tenantId)} sx={{ textAlign: 'left' }}>
                        {s.name}
                      </Link>
                    ) : (
                      s.name
                    )}
                    <Typography variant="body2" color="text.secondary">
                      {s.tenantId ? (s.customer !== s.name ? s.customer : '') : 'No tenant yet: choose it in the Application catalog'}
                    </Typography>
                  </TableCell>
                  <TableCell>
                    <Stack spacing={0.5}>
                      {s.subscriptions.map((x) => (
                        <Stack key={x.subscription} direction="row" spacing={1} useFlexGap sx={{ alignItems: 'center', flexWrap: 'wrap' }}>
                          <span>
                            {unitsLine(x)}
                            {x.extra ? `, ${x.item}` : ''}
                          </span>
                          {x.status === 'trialing' ? <Chip size="small" variant="outlined" label={`Trial until ${stampText(x.paid.until, 'date', { zone })}`} /> : <Standing paid={x.paid} status={x.status} zone={zone} />}
                          <Off x={x} zone={zone} />
                        </Stack>
                      ))}
                      {s.named.map((n) => (
                        <Typography key={n.app} variant="body2" color="text.secondary">
                          {n.name}: {n.limit ? `${n.named} of ${n.limit} people named` : `${n.named} people named`}
                        </Typography>
                      ))}
                    </Stack>
                  </TableCell>
                  <TableCell align="right">{s.extraPeople || ''}</TableCell>
                  <TableCell align="right">{money(s.monthly, sales.currency)}</TableCell>
                </TableRow>
              ))}
            </TableBody>
          </Table>
        )}
      </Stack>
      <Stack spacing={1}>
        <Stack direction="row" spacing={2} sx={{ alignItems: 'center' }}>
          <Typography variant="subtitle1" component="h3" sx={{ flex: 1 }}>
            Discounts
          </Typography>
          <Button variant="outlined" size="small" disabled={!sales.manages} onClick={() => setGiving({ to: [] })}>
            New discount…
          </Button>
        </Stack>
        {sales.discounts.length === 0 ? (
          <Typography variant="body2" color="text.secondary">
            None yet. A discount takes a percentage off monthly bills for some months, such as half price in the holidays or a free first month.
          </Typography>
        ) : (
          <Table size="small" aria-label="Discounts">
            <TableHead>
              <TableRow>
                <TableCell>Name</TableCell>
                <TableCell>Takes off</TableCell>
                <TableCell>For</TableCell>
                <TableCell>Who gets it</TableCell>
                <TableCell align="right">Have it now</TableCell>
                <TableCell />
              </TableRow>
            </TableHead>
            <TableBody>
              {[...sales.discounts].sort((a, b) => Number(b.active) - Number(a.active)).map((d) => (
                <TableRow key={d.id}>
                  <TableCell>{d.name}</TableCell>
                  <TableCell>{offLine(d)}</TableCell>
                  <TableCell>{d.items.length ? d.items.map(itemName).join(', ') : 'Everything billed monthly'}</TableCell>
                  <TableCell>{d.active ? offeredLine(d, zone) : 'Stopped'}</TableCell>
                  <TableCell align="right">{sales.subscriptions.filter((x) => x.discount === d.id && changeable(x)).length}</TableCell>
                  <TableCell align="right">
                    {d.active && (
                      <Button size="small" aria-label={`Stop ${d.name}`} onClick={() => setStopping(d)}>
                        Stop…
                      </Button>
                    )}
                  </TableCell>
                </TableRow>
              ))}
            </TableBody>
          </Table>
        )}
      </Stack>
      {giving && (
        <DiscountDialog
          items={sales.items}
          discounts={sales.discounts}
          to={giving.to}
          toName={giving.name}
          onClose={() => setGiving(undefined)}
          onDone={(text) => {
            setGiving(undefined)
            setPicked([])
            setSaid(text)
          }}
        />
      )}
      <Dialog open={!!stopping} onClose={() => setStopping(undefined)}>
        <DialogTitle>Stop {stopping?.name}?</DialogTitle>
        <DialogContent>
          <Typography variant="body2">Nobody is given it any more. Whoever has it keeps it until it ends. It cannot be started again, but you can make another like it.</Typography>
        </DialogContent>
        <DialogActions>
          <Button onClick={() => setStopping(undefined)}>Cancel</Button>
          <Button
            variant="contained"
            onClick={() => {
              const d = stopping
              setStopping(undefined)
              setFailed(undefined)
              if (d) AppCatalog.stopDiscount(d.id).catch((err: unknown) => setFailed((err as Error).message))
            }}
          >
            Stop
          </Button>
        </DialogActions>
      </Dialog>
    </Stack>
  )
}

export default Subscribers
