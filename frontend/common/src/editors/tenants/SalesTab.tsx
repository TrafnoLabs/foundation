// Administration › Application catalog › Subscriptions (forge 88j-2): the
// tenant whose Billing sells the applications, what each of its
// subscription items pays for, and whom each subscription is for. Billing
// says who paid; nothing here is typed by hand but these three.

import { useEffect, useState } from 'react'
import { Alert, Autocomplete, Checkbox, CircularProgress, FormControlLabel, MenuItem, Stack, Switch, Table, TableBody, TableCell, TableHead, TableRow, TextField, Typography } from '@mui/material'
import { useQuery } from '../../live/useQuery.ts'
import ListSearchBox from '../../search/ListSearchBox.tsx'
import { useListSearch } from '../../search/useListSearch.ts'
import { AppCatalog, bundlesFirst, type AppOffer, type AppSales, type SaleItem, type SaleTerms } from '../../services/AppCatalog.ts'
import { useAICreditShop } from '../../services/AICredits.ts'
import { Invitations, type InvitePreset } from '../../services/Invitations.ts'
import { saveSetting } from '../../settings/save.ts'
import type { TenantSummary } from '../../services/Tenants.ts'
import { useViewerZone } from '../../time/zone.ts'
import Standing from './Standing.tsx'

// Choosing a tenant, or none
function TenantField({ label, tenants, value, onChange }: { label: string; tenants: TenantSummary[]; value: string; onChange: (id: string) => void }) {
  return (
    <Autocomplete
      size="small"
      options={tenants}
      getOptionLabel={(t) => t.name}
      isOptionEqualToValue={(x, y) => x.id === y.id}
      value={tenants.find((t) => t.id === value) ?? null}
      onChange={(_, t) => onChange(t?.id ?? '')}
      renderInput={(params) => <TextField {...params} label={label} />}
    />
  )
}

// How many people an item includes of what only named people may use, or
// that it adds people, one for each it is taken for (forge 88j-5)
function PeopleField({ item, onChange }: { item: SaleItem; onChange: (to: Partial<SaleTerms>) => void }) {
  const [typed, setTyped] = useState<string>()
  const save = () => {
    const n = Math.max(0, Math.floor(Number(typed)))
    if (typed !== undefined && Number.isFinite(n) && n !== item.seats) onChange({ seats: n })
    setTyped(undefined)
  }
  return (
    <Stack direction="row" spacing={1} sx={{ alignItems: 'center', mt: 1, flexWrap: 'wrap' }}>
      <TextField
        size="small"
        label="People included"
        placeholder={item.members ? '1' : 'No limit'}
        disabled={item.extra}
        value={typed ?? (item.seats || '')}
        onChange={(e) => setTyped(e.target.value)}
        onBlur={save}
        onKeyDown={(e) => e.key === 'Enter' && save()}
        slotProps={{ htmlInput: { inputMode: 'numeric', 'aria-label': `People ${item.name} includes` }, inputLabel: { shrink: true } }}
        sx={{ width: 130 }}
      />
      {item.app && <FormControlLabel control={<Checkbox size="small" checked={item.extra} onChange={(e) => onChange({ extra: e.target.checked })} />} label="Only adds people, one each" />}
    </Stack>
  )
}

// Whether tenants buy AI credits by card, with a button in Account › AI
// (forge 250b-4), and what keeps them from it
function CreditSales({ run }: { run: (op: Promise<unknown>) => void }) {
  const { data: shop } = useAICreditShop()
  if (!shop?.metered) return null
  return (
    <Stack spacing={1}>
      <FormControlLabel
        control={<Switch checked={shop.sell} onChange={(e) => run(saveSetting('ai.creditSales', { sell: e.target.checked }, 'app'))} />}
        label="Sell AI credits by card"
      />
      <Typography variant="body2" color="text.secondary">
        Owners and administrators of a tenant can then buy packs of 1,000 credits for $10 in Account, AI. Each sale goes into the books of the tenant above. Tenants without a limit are offered nothing.
      </Typography>
      {shop.sell && shop.problem && <Alert severity="warning">Not sold yet. {shop.problem}</Alert>}
    </Stack>
  )
}

// What the public sign-up page does with an item (forge 88k-2)
function SignUpFields({ item, presets, onChange }: { item: SaleItem; presets: InvitePreset[]; onChange: (to: Partial<SaleTerms>) => void }) {
  if (item.extra) return null
  const box = (label: string, checked: boolean, to: (on: boolean) => Partial<SaleTerms>) => (
    <FormControlLabel control={<Checkbox size="small" checked={checked} onChange={(e) => onChange(to(e.target.checked))} slotProps={{ input: { 'aria-label': `${label}: ${item.name}` } }} />} label={label} />
  )
  return (
    <Stack direction="row" sx={{ alignItems: 'center', mt: 1, flexWrap: 'wrap', columnGap: 1, rowGap: 1 }}>
      {(!item.app || item.plan) && !item.members && box("Each person's own plan", item.plan, (plan) => ({ plan, signUp: plan && item.signUp }))}
      {(item.app || item.plan) && box('On the sign-up page', item.signUp, (signUp) => ({ signUp, trial: signUp && item.trial }))}
      {item.signUp && !item.plan && box('With a free trial', item.trial, (trial) => ({ trial }))}
      {item.signUp && presets.length > 0 && (
        <TextField
          select
          size="small"
          label="Workspace starts as"
          value={presets.some((p) => p.id === item.preset) ? item.preset : ''}
          onChange={(e) => onChange({ preset: e.target.value })}
          slotProps={{ select: { displayEmpty: true }, inputLabel: { shrink: true } }}
          sx={{ minWidth: 200 }}
        >
          <MenuItem value="">Only what it pays for</MenuItem>
          {presets.map((p) => <MenuItem key={p.id} value={p.id}>{p.title}</MenuItem>)}
        </TextField>
      )}
    </Stack>
  )
}

function SalesTab({ tenants }: { tenants: TenantSummary[] }) {
  const { data, error, loading } = useQuery<AppSales>('apps.sales')
  const { data: offers } = useQuery<{ apps: AppOffer[] }>('apps.offers')
  const [failed, setFailed] = useState<string>()
  const [presets, setPresets] = useState<InvitePreset[]>([])
  const zone = useViewerZone()
  // Only who may invite people can read them; without, a workspace has what was bought
  useEffect(() => { Invitations.options().then((o) => setPresets(o.presets), () => undefined) }, [])
  const apps = [...(offers?.apps ?? [])].sort(bundlesFirst)
  const nameOf = (app: string) => apps.find((a) => a.app === app)?.name ?? app
  const run = (op: Promise<unknown>) => {
    setFailed(undefined)
    op.catch((err: unknown) => setFailed((err as Error).message))
  }
  const change = (it: SaleItem, to: Partial<SaleTerms> & { app?: string }) => run(AppCatalog.setSale(it.item, to.app ?? it.app, { ...it, ...to }))
  const { shown, box } = useListSearch(data?.subscriptions ?? [], (x) => ({
    id: x.subscription,
    title: x.customer,
    keywords: x.subscription,
    text: `${nameOf(x.app)} ${tenants.find((t) => t.id === x.tenantId)?.name ?? ''}`,
  }))

  return (
    <Stack spacing={2}>
      <Typography variant="body2" color="text.secondary">
        Applications sold by subscription. Choose the tenant whose Billing sells them and what each item pays for; a paid subscription then opens its applications for its tenant, and one that is not paid stops them two weeks later, for reading and exporting only.
      </Typography>
      {(failed || error || data?.problem) && (
        <Alert severity={failed || error ? 'error' : 'warning'} onClose={failed ? () => setFailed(undefined) : undefined}>
          {failed ?? error?.message ?? data?.problem}
        </Alert>
      )}
      {loading && <CircularProgress size={24} aria-label="Loading" />}
      {data && (
        <Stack sx={{ maxWidth: 420 }}>
          <TenantField label="Sold by" tenants={tenants} value={data.seller} onChange={(id) => run(AppCatalog.setSeller(id))} />
        </Stack>
      )}
      <CreditSales run={run} />
      {data?.seller && (
        <>
          <Typography variant="subtitle1" component="h2">
            What is sold
          </Typography>
          {data.items.length === 0 ? (
            <Typography variant="body2" color="text.secondary">
              Its Billing has no item that is billed every month or year yet.
            </Typography>
          ) : (
            <Table size="small" aria-label="Subscription items and what they pay for">
              <TableHead>
                <TableRow>
                  <TableCell>Item in Billing</TableCell>
                  <TableCell>Price</TableCell>
                  <TableCell sx={{ width: '40%' }}>Pays for</TableCell>
                </TableRow>
              </TableHead>
              <TableBody>
                {data.items.map((it) => (
                  <TableRow key={it.item}>
                    <TableCell>{it.name || it.item}</TableCell>
                    <TableCell>{it.price}</TableCell>
                    <TableCell>
                      <Autocomplete
                        size="small"
                        options={apps}
                        getOptionLabel={(a) => a.name}
                        groupBy={(a) => (a.kind === 'bundle' ? 'Bundles' : 'Applications')}
                        isOptionEqualToValue={(x, y) => x.app === y.app}
                        value={apps.find((a) => a.app === it.app) ?? null}
                        onChange={(_, a) => change(it, { app: a?.app ?? '' })}
                        renderInput={(params) => <TextField {...params} label={`What ${it.name} pays for`} placeholder="Nothing" />}
                      />
                      {(it.members || apps.find((a) => a.app === it.app)?.named) && <PeopleField item={it} onChange={(to) => change(it, to)} />}
                      {!it.plan && (
                        <FormControlLabel
                          control={<Checkbox size="small" checked={it.members} onChange={(e) => change(it, { members: e.target.checked })} slotProps={{ input: { 'aria-label': `${it.name} pays for seats` } }} />}
                          label="Its people are the tenant’s members: each takes a seat"
                        />
                      )}
                      {!it.ended && <SignUpFields item={it} presets={presets} onChange={(to) => change(it, to)} />}
                    </TableCell>
                  </TableRow>
                ))}
              </TableBody>
            </Table>
          )}
          <Typography variant="subtitle1" component="h2">
            Subscriptions
          </Typography>
          <ListSearchBox {...box} label="Search subscriptions" sx={{ maxWidth: 420 }} />
          {data.subscriptions.length === 0 ? (
            <Typography variant="body2" color="text.secondary">
              Nobody has subscribed to one of these yet.
            </Typography>
          ) : (
            <Table size="small" aria-label="Subscriptions and the tenants they are for">
              <TableHead>
                <TableRow>
                  <TableCell>Customer</TableCell>
                  <TableCell>Pays for</TableCell>
                  <TableCell>Standing</TableCell>
                  <TableCell sx={{ width: '35%' }}>Tenant</TableCell>
                </TableRow>
              </TableHead>
              <TableBody>
                {shown.map((x) => (
                  <TableRow key={x.subscription}>
                    <TableCell title={x.subscription}>{x.customer || x.subscription}</TableCell>
                    <TableCell>{x.app ? nameOf(x.app) : x.item}</TableCell>
                    <TableCell>
                      <Standing paid={x.paid} status={x.status} zone={zone} />
                    </TableCell>
                    <TableCell>
                      <TenantField label={x.tenantId ? 'Tenant' : 'Choose its tenant'} tenants={tenants} value={x.tenantId} onChange={(id) => run(AppCatalog.joinSubscription(x.subscription, id))} />
                    </TableCell>
                  </TableRow>
                ))}
              </TableBody>
            </Table>
          )}
        </>
      )}
    </Stack>
  )
}

export default SalesTab
