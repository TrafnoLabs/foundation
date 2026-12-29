import { useState } from 'react'
import { FormControl, FormControlLabel, FormHelperText, Switch } from '@mui/material'
import { Tenants, type TenantSummary } from '../../services/Tenants.ts'

// Whether a tenant's members have what a paid seat includes though nobody
// pays (forge 79b-2): a Super Administrator's to say, for one given away.
export default function SponsorSwitch({ tenant, onChange, fail }: { tenant: TenantSummary; onChange: () => void; fail: (err: unknown) => void }) {
  const [busy, setBusy] = useState(false)
  const on = !!tenant.sponsors
  const set = async (to: boolean) => {
    setBusy(true)
    try {
      await Tenants.sponsor(tenant.id, to)
      onChange()
    } catch (err) {
      fail(err)
    }
    setBusy(false)
  }
  return (
    <FormControl sx={{ mb: 2 }}>
      <FormControlLabel control={<Switch checked={on} disabled={busy} onChange={(e) => void set(e.target.checked)} />} label="Its members may have a personal tenant for nothing" />
      <FormHelperText sx={{ mx: 0 }}>For a tenant you give away: as if a seat were paid for each of them. Paid seats include one without this. You are not shown who has one.</FormHelperText>
    </FormControl>
  )
}
