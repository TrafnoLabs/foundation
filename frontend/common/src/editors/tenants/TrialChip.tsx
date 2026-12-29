// The last week of a free trial, at the foot of the main menu (forge
// 88k-4a), for who may pay: it opens Applications, where it is canceled or
// goes on.

import { useEffect, useState } from 'react'
import HourglassBottomIcon from '@mui/icons-material/HourglassBottom'
import { useQuery } from '../../live/useQuery.ts'
import type { AppStanding } from '../../services/AppCatalog.ts'
import { useSession } from '../../session/session.ts'
import { MenuButton } from '../../workbench/MenuButton.tsx'
import type { SideBarItemProps } from '../../workbench/points.ts'
import { showApplications } from './showApplications.ts'
import { trialSoon } from './subscriptionText.ts'
import { TenantsObject } from './TenantsObject.ts'

export default function TrialChip({ registry, collapsed }: SideBarItemProps) {
  const tenant = useSession().account?.tenantId
  const { data } = useQuery<AppStanding>(tenant ? 'apps.standing' : undefined, {})
  const [now, setNow] = useState(() => Date.now())
  const trial = data?.mayPay ? data.trial : undefined
  useEffect(() => {
    if (!trial) return
    const id = window.setInterval(() => setNow(Date.now()), 600_000)
    return () => window.clearInterval(id)
  }, [trial])
  const label = trialSoon(trial, now)
  if (!label || !tenant) return null
  return (
    <MenuButton
      name={label}
      label={label}
      tooltip={trial?.ends ? `${label}. It is canceled` : label}
      collapsed={collapsed}
      onClick={() => {
        showApplications(tenant)
        registry.edit(new TenantsObject())
      }}
    >
      <HourglassBottomIcon />
    </MenuButton>
  )
}
