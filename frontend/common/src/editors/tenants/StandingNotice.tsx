// The line above an application whose subscription is not paid (forge
// 88j-3): what still works, until when, and, for who may, where to pay.

import { useState } from 'react'
import { Alert } from '@mui/material'
import { useQuery } from '../../live/useQuery.ts'
import type { AppStanding } from '../../services/AppCatalog.ts'
import { useSession } from '../../session/session.ts'
import { useViewerZone } from '../../time/zone.ts'
import { PayButton } from './PayButton.tsx'
import { stoppedLine } from './subscriptionText.ts'

function StandingNotice({ app }: { app: string }) {
  const tenant = useSession().account?.tenantId ?? '1'
  const { data } = useQuery<AppStanding>('apps.standing', {})
  const zone = useViewerZone()
  const [failed, setFailed] = useState<string>()
  const stopped = data?.stopped.find((x) => x.apps.includes(app))
  if (!data || !stopped) return null
  return (
    <Alert severity={stopped.paid.standing === 'stopped' ? 'error' : 'warning'} sx={{ borderRadius: 0 }} action={data.mayPay && <PayButton tenant={tenant} subscription={stopped.subscription} onError={setFailed} label={stopped.paid.trial ? 'Subscribe' : undefined} />}>
      {failed ?? `${stoppedLine(stopped.paid, zone)}${data.mayPay ? '' : ' An owner of this workspace can do that.'}`}
    </Alert>
  )
}

export default StandingNotice
