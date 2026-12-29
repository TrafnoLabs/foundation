// The line above an application whose subscription is not paid (forge
// 88j-3): what still works, until when, and, for who may, where to pay.

import { useState } from 'react'
import { Alert } from '@mui/material'
import { useQuery } from '../../live/useQuery.ts'
import type { AppStanding } from '../../services/AppCatalog.ts'
import { useSession } from '../../session/session.ts'
import { useViewerZone } from '../../time/zone.ts'
import { StoppedButton } from './SubscribeAgain.tsx'
import { goesLine, stoppedLine } from './subscriptionText.ts'

function StandingNotice({ app }: { app: string }) {
  const tenant = useSession().account?.tenantId ?? '1'
  const { data } = useQuery<AppStanding>('apps.standing', {})
  const zone = useViewerZone()
  const [failed, setFailed] = useState<string>()
  const stopped = data?.stopped.find((x) => x.apps.includes(app))
  if (data?.left.includes(app)) {
    return (
      <Alert severity="info" sx={{ borderRadius: 0 }}>
        This application is not in what this workspace subscribes to now. What was made here can be read and exported, but not changed. {data.mayPay ? 'You can' : 'An owner of this workspace can'} change the subscription in Administration › Tenants › Applications.
      </Alert>
    )
  }
  if (!data || !stopped) return null
  return (
    <Alert severity={stopped.paid.standing === 'stopped' ? 'error' : 'warning'} sx={{ borderRadius: 0 }} action={data.mayPay && <StoppedButton tenant={tenant} stopped={stopped} onError={setFailed} />}>
      {failed ?? `${stoppedLine(stopped.paid, zone, stopped.ended)}${stopped.paid.trial ? goesLine(data.goes) : ''}${data.mayPay ? '' : ' An owner of this workspace can do that.'}`}
    </Alert>
  )
}

export default StandingNotice
