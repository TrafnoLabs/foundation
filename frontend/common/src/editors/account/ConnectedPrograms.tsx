import { useEffect, useState } from 'react'
import { Alert, Button, FormControlLabel, Link, List, ListItem, ListItemText, Stack, Switch, Typography } from '@mui/material'
import { Programs, type ListProgramsResponse } from '../../services/Programs.ts'
import { useSession } from '../../session/session.ts'
import { useConfirmIdentity } from '../../session/secondStep/ConfirmIdentity.tsx'
import { searchesIn } from './searchesIn.ts'
import { ProgramSearchSettings } from './ProgramSearchSettings.tsx'
import { ProgramWorkBoard } from './ProgramWorkBoard.tsx'
import { ProgramNotesPlace } from './ProgramNotesPlace.tsx'
import { TimeStamp } from '../../time/TimeStamp.tsx'

// The programs, such as Claude, the user let work in Axiom as them (forge
// 077e-1), each with Disconnect. Nothing is shown while there are none and
// none can be connected.
function ConnectedPrograms() {
  const { account } = useSession()
  const [state, setState] = useState<ListProgramsResponse>()
  const [error, setError] = useState<string>()
  const { run, dialog } = useConfirmIdentity('let it do more')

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

  const change = async (work: () => Promise<unknown>) => {
    setError(undefined)
    try {
      await run(work)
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
        Programs you let work in Axiom as you. What they read is sent to whoever makes them, but for what is closed to AI.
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
        {state?.programs.map((p) => {
          const where = searchesIn(state.tenants, p.tenantId)
          return (
            <ListItem
              key={p.id}
              disableGutters
              sx={{ flexDirection: 'column', alignItems: 'stretch', '& .MuiListItemSecondaryAction-root': { top: 24 } }}
              secondaryAction={
                <Button size="small" onClick={() => void change(() => Programs.disconnect(p.id))} aria-label={`Disconnect ${p.name}`}>Disconnect</Button>
              }
            >
              <ListItemText
                sx={{ pr: 10 }}
                primary={p.name}
                secondary={
                  <>
                    {p.changes ? 'Looks and changes' : 'Only looks'}, starts in {tenant(p.tenantId)}, connected <TimeStamp value={p.connectedAt} variant="inherit" />
                    {p.lastUsedAt && <>, last used <TimeStamp value={p.lastUsedAt} variant="inherit" /></>}
                    {!p.withinTenant && account?.user.superAdmin && <>. It uses your Super Administrator role too</>}
                  </>
                }
              />
              <FormControlLabel
                sx={{ alignSelf: 'flex-start' }}
                control={
                  <Switch
                    size="small"
                    checked={p.knowledge}
                    disabled={!where.any && !p.knowledge}
                    onChange={(_, on) => void change(() => Programs.update({ id: p.id, knowledge: on }))}
                  />
                }
                label={<Typography variant="body2">Search my Libraries and Chronicles</Typography>}
              />
              <Typography variant="caption" color="text.secondary">{where.text}</Typography>
              {p.knowledge && where.any && (
                <ProgramSearchSettings program={p} onChanged={(search) => setState((now) => now && { ...now, programs: now.programs.map((o) => (o.id === p.id ? { ...o, search } : o)) })} />
              )}
              <ProgramWorkBoard program={p} keep={(work) => void change(() => Programs.work({ id: p.id, work }))} />
              <ProgramNotesPlace program={p} keep={(place) => void change(async () => Programs.notes({ id: p.id, notes: place && (await place()) }))} />
            </ListItem>
          )
        })}
        {state?.programs.length === 0 && (
          <ListItem disableGutters>
            <ListItemText secondary="None is connected." />
          </ListItem>
        )}
      </List>
      {error && <Alert severity="error">{error}</Alert>}
      {dialog}
    </Stack>
  )
}

export default ConnectedPrograms
