import { createElement, useCallback, useEffect, useState } from 'react'
import { Alert, Autocomplete, Chip, CircularProgress, MenuItem, Stack, Tab, Table, TableBody, TableCell, TableHead, TableRow, Tabs, TextField, Tooltip, Typography } from '@mui/material'
import { useQuery } from '../../live/useQuery.ts'
import { AppCatalog, bundlesFirst, type AppOffer, type Audience } from '../../services/AppCatalog.ts'
import { Tenants, type TenantSummary } from '../../services/Tenants.ts'
import { iconComponent } from '../../ui/renderers/mui/iconMap.ts'
import ListSearchBox from '../../search/ListSearchBox.tsx'
import { useListSearch } from '../../search/useListSearch.ts'
import SalesTab from './SalesTab.tsx'

// Administration › Application catalog (forge 88b): which tenants each
// application is offered to. None by default; withdrawing an offer
// uninstalls nothing. Live, as every list of the catalog.
function Offers({ tenants }: { tenants: TenantSummary[] }) {
  const { data, error, loading } = useQuery<{ apps: AppOffer[] }>('apps.offers')
  const [failed, setFailed] = useState<string>()
  // Selected with no tenant yet is kept here until one is chosen
  const [choosing, setChoosing] = useState<string[]>([])
  const fail = useCallback((err: unknown) => setFailed((err as Error).message), [])
  const offer = (app: string, audience: Audience, to: string[] = []) => {
    setFailed(undefined)
    AppCatalog.setOffer(app, audience, to).catch(fail)
  }
  const { shown: apps, box } = useListSearch([...(data?.apps ?? [])].sort(bundlesFirst), (a) => ({ id: a.app, title: a.name, keywords: a.app, text: a.description }))

  return (
    <Stack spacing={1}>
      <Typography variant="body2" color="text.secondary">
        Tenants can install only the applications offered to them. Withdrawing an offer leaves the application where it is installed. Offering a bundle also offers the applications in it.
      </Typography>
      <ListSearchBox {...box} label="Search applications" sx={{ maxWidth: 420 }} />
      {(failed || error) && (
        <Alert severity="error" onClose={failed ? () => setFailed(undefined) : undefined}>
          {failed ?? error?.message}
        </Alert>
      )}
      {loading && <CircularProgress size={24} aria-label="Loading" />}
      <Table size="small" aria-label="Applications and who they are offered to">
        <TableHead>
          <TableRow>
            <TableCell>Application</TableCell>
            <TableCell sx={{ width: 200 }}>Offered to</TableCell>
            <TableCell sx={{ width: '40%' }}>Tenants</TableCell>
          </TableRow>
        </TableHead>
        <TableBody>
          {apps.map((a) => {
            const audience: Audience = choosing.includes(a.app) ? 'selected' : a.audience
            return (
              <TableRow key={a.app}>
                <TableCell>
                  <Stack direction="row" spacing={1} sx={{ alignItems: 'center' }}>
                    {createElement(iconComponent(a.icon), { fontSize: 'small' })}
                    <span title={a.description}>{a.name}</span>
                    {a.kind === 'bundle' && <Chip size="small" variant="outlined" label="Bundle" />}
                    {a.paying.length > 0 && (
                      <Tooltip title={`Has it by paying for it: ${a.paying.map((id) => tenants.find((t) => t.id === id)?.name ?? id).join(', ')}`}>
                        <Chip size="small" color="success" variant="outlined" label={a.paying.length === 1 ? '1 tenant pays' : `${a.paying.length} tenants pay`} />
                      </Tooltip>
                    )}
                    {a.kind === 'demo' && <Chip size="small" variant="outlined" label="Demo" />}
                  </Stack>
                </TableCell>
                <TableCell>
                  <TextField
                    select
                    size="small"
                    fullWidth
                    value={audience}
                    slotProps={{ htmlInput: { 'aria-label': `Who ${a.name} is offered to` } }}
                    onChange={(e) => {
                      const next = e.target.value as Audience
                      setChoosing((c) => (next === 'selected' ? [...c, a.app] : c.filter((id) => id !== a.app)))
                      if (next !== 'selected') offer(a.app, next)
                    }}
                  >
                    <MenuItem value="none">No tenants</MenuItem>
                    <MenuItem value="all">All tenants</MenuItem>
                    <MenuItem value="selected">Selected tenants</MenuItem>
                  </TextField>
                </TableCell>
                <TableCell>
                  {audience === 'selected' && (
                    <Autocomplete
                      multiple
                      size="small"
                      options={tenants}
                      getOptionLabel={(t) => t.name}
                      isOptionEqualToValue={(x, y) => x.id === y.id}
                      value={tenants.filter((t) => a.tenants.includes(t.id))}
                      onChange={(_, to) => {
                        setChoosing((c) => c.filter((id) => id !== a.app))
                        offer(a.app, 'selected', to.map((t) => t.id))
                      }}
                      renderInput={(params) => <TextField {...params} label={`Tenants offered ${a.name}`} />}
                    />
                  )}
                </TableCell>
              </TableRow>
            )
          })}
        </TableBody>
      </Table>
    </Stack>
  )
}

// Administration › Application catalog: who each application is offered to,
// and which are sold by subscription (forge 88j-2)
function AppCatalogEditor() {
  const [tab, setTab] = useState<'offers' | 'sales'>('offers')
  const [tenants, setTenants] = useState<TenantSummary[]>([])
  const [failed, setFailed] = useState<string>()
  useEffect(() => {
    Tenants.list().then(
      (r) => setTenants(r.tenants),
      (err: unknown) => setFailed((err as Error).message),
    )
  }, [])
  return (
    <Stack spacing={1} sx={{ height: '100%', boxSizing: 'border-box', minHeight: 0, p: 2, overflow: 'auto' }}>
      <Tabs value={tab} onChange={(_, v: typeof tab) => setTab(v)}>
        <Tab value="offers" label="Offers" />
        <Tab value="sales" label="Subscriptions" />
      </Tabs>
      {failed && (
        <Alert severity="error" onClose={() => setFailed(undefined)}>
          {failed}
        </Alert>
      )}
      {tab === 'offers' ? <Offers tenants={tenants} /> : <SalesTab tenants={tenants} />}
    </Stack>
  )
}

export default AppCatalogEditor
