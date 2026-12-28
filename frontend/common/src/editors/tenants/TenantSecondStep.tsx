import { useEffect, useState } from 'react'
import { Alert, Button, Dialog, DialogActions, DialogContent, DialogTitle, FormControl, InputLabel, MenuItem, Select, Stack, Typography } from '@mui/material'
import { Tenants, type Member, type SecondFactorResponse, type TenantAsks, type TenantSummary } from '../../services/Tenants.ts'
import { withSecondStep } from '../../session/secondStep/needed.ts'
import { TimeStamp } from '../../time/TimeStamp.tsx'

const whom: Record<TenantAsks, string> = { '': 'Nobody has to', administrators: 'Its administrators', members: 'Everybody who signs in here' }
const widening: TenantAsks[] = ['', 'administrators', 'members']

// Who needs two-factor sign-in in a tenant (forge 88l-6): its Owner decides,
// and sees who has none; its administrators read it.
export default function TenantSecondStep({ tenant, members, fail }: { tenant: TenantSummary; members: Member[]; fail: (err: unknown) => void }) {
  const [data, setData] = useState<SecondFactorResponse>()
  const [asking, setAsking] = useState<TenantAsks>()
  useEffect(() => {
    Tenants.secondFactor(tenant.id).then(setData, fail)
  }, [tenant.id, members, fail])
  if (!data) return null

  const set = (to: TenantAsks) => {
    setAsking(undefined)
    withSecondStep(() => Tenants.secondFactor(tenant.id, to), `You ask the people of ${tenant.name} for two-factor sign-in, so set it up for yourself first.`).then(setData, fail)
  }
  // Without a name where the list has not caught up
  const without = (data.without ?? []).flatMap((id) => members.find((m) => m.id === id)?.displayName ?? [])
  return (
    <Stack spacing={1} component="section" aria-label="Two-factor sign-in" data-guide="tenants.secondStep" sx={{ py: 1 }}>
      <Stack direction="row" spacing={2} sx={{ alignItems: 'center', flexWrap: 'wrap', rowGap: 1 }}>
        <FormControl size="small" sx={{ minWidth: 260 }}>
          <InputLabel shrink id="tenant-second-step">Who needs two-factor sign-in</InputLabel>
          <Select
            displayEmpty
            notched
            labelId="tenant-second-step"
            label="Who needs two-factor sign-in"
            value={data.for}
            disabled={!data.owner}
            onChange={(e) => {
              const to = e.target.value as TenantAsks
              if (widening.indexOf(to) > widening.indexOf(data.for)) setAsking(to)
              else set(to)
            }}
          >
            {widening.map((w) => <MenuItem key={w} value={w}>{whom[w]}</MenuItem>)}
          </Select>
        </FormControl>
        {data.from && <Typography variant="body2" color="text.secondary" component="div">{Date.parse(data.from) > Date.now() ? 'Opening this tenant asks for it from' : 'Opening this tenant asks for it since'} <TimeStamp value={data.from} variant="body2" /></Typography>}
      </Stack>
      {!data.owner && <Typography variant="body2" color="text.secondary">Only the tenant’s Owner changes this.</Typography>}
      {data.owner && without.length > 0 && <Typography variant="body2" color="text.secondary">Without it now: {new Intl.ListFormat('en').format(without)}.</Typography>}
      {asking !== undefined && (
        <Dialog open fullWidth maxWidth="xs" onClose={() => setAsking(undefined)} aria-labelledby="tenant-asks">
          <DialogTitle id="tenant-asks">Ask for two-factor sign-in?</DialogTitle>
          <DialogContent>
            <Stack spacing={2}>
              <Typography>{asking === 'members' ? `Everybody who signs in to ${tenant.name}` : `The administrators of ${tenant.name}`} will need it. Those without it are told today and have two weeks. After that they set it up before {tenant.name} opens; their other tenants are not affected.</Typography>
              <Alert severity="info">Guests in your spaces are not asked: they sign in with a code by mail.</Alert>
            </Stack>
          </DialogContent>
          <DialogActions>
            <Button onClick={() => setAsking(undefined)}>Cancel</Button>
            <Button variant="contained" onClick={() => set(asking)}>Ask for it</Button>
          </DialogActions>
        </Dialog>
      )}
    </Stack>
  )
}
