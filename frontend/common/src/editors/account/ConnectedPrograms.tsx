import { useEffect, useState } from 'react'
import { Alert, Button, Link, List, ListItem, ListItemText, Stack, Typography } from '@mui/material'
import { Programs, type ConnectedProgram, type ListProgramsResponse } from '../../services/Programs.ts'
import { useSession } from '../../session/session.ts'
import { TimeStamp } from '../../time/TimeStamp.tsx'

// The programs, such as Claude, the user let work in Axiom as them (forge
// 077e-1), each with Disconnect. Nothing is shown while there are none and
// none can be connected.
function ConnectedPrograms() {
  const { account } = useSession()
  const [state, setState] = useState<ListProgramsResponse>()
  const [error, setError] = useState<string>()

  useEffect(() => {
    let gone = false
    const read = () =>
      Programs.list().then(
        (r) => !gone && setState(r),
        (err: Error) => !gone && setError(err.message),
      )
    void read()
    // A program is connected in another window
    window.addEventListener('focus', read)
    return () => {
      gone = true
      window.removeEventListener('focus', read)
    }
  }, [])

  const disconnect = async (p: ConnectedProgram) => {
    setError(undefined)
    try {
      await Programs.disconnect(p.id)
      setState(await Programs.list())
    } catch (err) {
      setError((err as Error).message)
    }
  }

  if (!error && (!state || (state.programs.length === 0 && !state.enabled))) return null
  const tenant = (id: string) => account?.tenants.find((t) => t.id === id)?.name ?? 'another tenant'
  return (
    <Stack spacing={1} sx={{ maxWidth: 520 }}>
      <Typography variant="h6" component="h2">Connected programs</Typography>
      <Typography variant="body2" color="text.secondary">
        Programs you let work in Axiom as you, with your roles.
        {state?.address && (
          <>
            {' '}To connect Claude, add a custom connector with the address <strong>{state.address}</strong> at{' '}
            <Link href="https://claude.ai/customize/connectors" target="_blank" rel="noopener noreferrer">claude.ai</Link>.
          </>
        )}
      </Typography>
      {state && state.programs.length > 0 && !state.enabled && (
        <Alert severity="info">Programs are turned off here, so none of these works until an administrator turns them on.</Alert>
      )}
      <List dense disablePadding>
        {state?.programs.map((p) => (
          <ListItem key={p.id} disableGutters secondaryAction={<Button size="small" onClick={() => void disconnect(p)} aria-label={`Disconnect ${p.name}`}>Disconnect</Button>}>
            <ListItemText
              sx={{ pr: 6 }}
              primary={p.name}
              secondary={
                <>
                  {p.changes ? 'Looks and changes' : 'Only looks'}, starts in {tenant(p.tenantId)}, connected <TimeStamp value={p.connectedAt} variant="inherit" />
                  {p.lastUsedAt && <>, last used <TimeStamp value={p.lastUsedAt} variant="inherit" /></>}
                </>
              }
            />
          </ListItem>
        ))}
        {state?.programs.length === 0 && (
          <ListItem disableGutters>
            <ListItemText secondary="None is connected." />
          </ListItem>
        )}
      </List>
      {error && <Alert severity="error">{error}</Alert>}
    </Stack>
  )
}

export default ConnectedPrograms
