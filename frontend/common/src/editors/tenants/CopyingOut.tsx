import { useEffect, useState } from 'react'
import { FormControlLabel, Stack, Switch, Typography } from '@mui/material'
import { CopyTo, type CopyRule } from '../../services/CopyTo.ts'
import type { TenantSummary } from '../../services/Tenants.ts'

// Whether a business's people may copy things out of it into other tenants of
// theirs (forge 79c-3): its Owner decides, its administrators read it.
export default function CopyingOut({ tenant, fail }: { tenant: TenantSummary; fail: (err: unknown) => void }) {
  const [rule, setRule] = useState<CopyRule>()
  useEffect(() => {
    CopyTo.rule(tenant.id).then(setRule, fail)
  }, [tenant.id, fail])
  if (!rule) return null
  return (
    <Stack component="section" aria-label="Copying things out" data-guide="tenants.copyingOut" sx={{ py: 1 }}>
      <FormControlLabel disabled={!rule.owner} label={`People may copy things from ${tenant.name} into their other tenants`}
        control={<Switch size="small" checked={!rule.forbidden} onChange={(e) => CopyTo.rule(tenant.id, !e.target.checked).then(setRule, fail)} />} />
      <Typography variant="body2" color="text.secondary">{rule.owner ? 'This is about Copy to… and moving a mail account: who may read something can still download it or write it down.' : 'Only the tenant’s Owner changes this.'}</Typography>
    </Stack>
  )
}
