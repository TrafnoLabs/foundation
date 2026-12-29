import { useCallback, useEffect, useState } from 'react'
import { Button, List, ListItem, ListItemText, Stack, Typography } from '@mui/material'
import SupportIcon from '@mui/icons-material/SupportAgent'
import { Tenants, type HelpingResponse, type TenantSummary } from '../../services/Tenants.ts'
import type { UserSummary } from '../../services/Users.ts'
import { useCan } from '../../session/permissions.ts'
import { useSession } from '../../session/session.ts'
import { TimeStamp } from '../../time/TimeStamp.tsx'
import HelpDialog from './HelpDialog.tsx'

// Somebody else's personal tenant, for whoever looks after the server: it
// stays closed to them, and they may only ask to help in it (forge 79a-2).
function SomebodysOwn({ tenant, users, fail }: { tenant: TenantSummary; users: UserSummary[]; fail: (err: unknown) => void }) {
  const can = useCan()
  const me = useSession().account?.user.id
  const mayAsk = can('tenant.help', 'app')
  const [state, setState] = useState<HelpingResponse>()
  const [asking, setAsking] = useState(false)
  const load = useCallback(() => {
    if (mayAsk) Tenants.helping(tenant.id).then(setState, fail)
  }, [tenant.id, mayAsk, fail])
  useEffect(load, [load])
  const helps = state?.helps ?? []
  const nameOf = (id: string) => users.find((u) => u.id === id)?.displayName ?? 'Somebody'
  return (
    <Stack spacing={1} sx={{ alignItems: 'flex-start', maxWidth: 560 }}>
      <Typography variant="subtitle1" component="h3">{tenant.name}</Typography>
      <Typography variant="body2" color="text.secondary">
        This is somebody’s own tenant. Who is in it and what is in it are theirs alone: looking after this server does not open it. Its applications, storage and use are counted, never shown.
      </Typography>
      {helps.length > 0 && (
        <List dense disablePadding sx={{ width: '100%' }}>
          {helps.map((h) => (
            <ListItem key={h.userId} disableGutters>
              <ListItemText primary={`${nameOf(h.userId)} helps in it`} secondary={<TimeStamp value={h.until} variant="body2" prefix="until " />} />
              {h.userId === me && <Button size="small" onClick={() => Tenants.endHelp(tenant.id, h.userId).then(load, fail)}>End now</Button>}
            </ListItem>
          ))}
        </List>
      )}
      {state?.askedUntil && (
        <Typography variant="body2">
          They have been asked to let somebody help and have not answered. <TimeStamp value={state.askedUntil} variant="body2" prefix="The question ends " />
        </Typography>
      )}
      {mayAsk && state && !state.askedUntil && (
        <Button size="small" startIcon={<SupportIcon />} onClick={() => setAsking(true)}>Ask to help…</Button>
      )}
      {asking && <HelpDialog tenant={tenant} users={users} onClose={() => setAsking(false)} onStarted={load} />}
    </Stack>
  )
}

export default SomebodysOwn
