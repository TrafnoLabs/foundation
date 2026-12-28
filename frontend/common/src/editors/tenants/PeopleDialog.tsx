// Who may use an application that is only for the people a tenant names,
// such as App Builder (forge 88j-5): its members, each on or off, up to as
// many as the tenant's subscriptions include.

import { useEffect, useState } from 'react'
import { Alert, Button, CircularProgress, Dialog, DialogActions, DialogContent, DialogTitle, List, ListItem, ListItemText, Stack, Switch, Typography } from '@mui/material'
import ListSearchBox from '../../search/ListSearchBox.tsx'
import { useListSearch } from '../../search/useListSearch.ts'
import { AppCatalog, type AppSeats, type TenantApp } from '../../services/AppCatalog.ts'
import { Tenants, type Member, type TenantSummary } from '../../services/Tenants.ts'

function PeopleDialog({ app, seats, tenant, onClose }: { app: TenantApp; seats: AppSeats; tenant: TenantSummary; onClose: () => void }) {
  const [members, setMembers] = useState<Member[]>()
  const [failed, setFailed] = useState<string>()
  const [busy, setBusy] = useState<string>()
  useEffect(() => {
    let current = true
    Tenants.members(tenant.id)
      .then((r) => current && setMembers(r.users.filter((m) => !m.guest && !m.helpingUntil)))
      .catch((err: unknown) => current && setFailed((err as Error).message))
    return () => {
      current = false
    }
  }, [tenant.id])
  const named = new Map(seats.users.map((u) => [u.userId, u.covered]))
  const full = seats.limit > 0 && seats.users.length >= seats.limit
  const { shown, box } = useListSearch(members ?? [], (m) => ({ id: m.id, title: m.displayName || m.username, keywords: m.username, text: m.email ?? '' }))

  const set = async (userId: string, given: boolean) => {
    setBusy(userId)
    setFailed(undefined)
    try {
      await AppCatalog.setSeat(app.app, tenant.id, userId, given)
    } catch (err) {
      setFailed((err as Error).message)
    } finally {
      setBusy(undefined)
    }
  }

  return (
    <Dialog open onClose={onClose} fullWidth maxWidth="xs">
      <DialogTitle>Who uses {app.name}</DialogTitle>
      <DialogContent>
        <Stack spacing={1}>
          <Typography variant="body2">
            {seats.limit ? `${seats.users.length} of the ${seats.limit} people your subscription includes.` : 'As many people as you like.'} Everyone else uses what they make.
          </Typography>
          {full && <Alert severity="info">To name somebody else, add a person to the subscription or take somebody off first.</Alert>}
          {failed && (
            <Alert severity="error" onClose={() => setFailed(undefined)}>
              {failed}
            </Alert>
          )}
          {!members && !failed && <CircularProgress size={24} aria-label="Loading" />}
          {members && members.length > 8 && <ListSearchBox {...box} label="Search people" />}
          <List disablePadding aria-label={`People who may use ${app.name}`}>
            {shown.map((m) => {
              const on = named.has(m.id)
              const name = m.displayName || m.username
              return (
                <ListItem
                  key={m.id}
                  disableGutters
                  secondaryAction={
                    <Switch
                      edge="end"
                      checked={on}
                      disabled={!!busy || (!on && full)}
                      onChange={(e) => void set(m.id, e.target.checked)}
                      slotProps={{ input: { 'aria-label': `${name} may use ${app.name}` } }}
                    />
                  }
                >
                  <ListItemText primary={name} secondary={on && !named.get(m.id) ? 'More than the subscription includes: cannot use it' : m.roles.join(', ')} />
                </ListItem>
              )
            })}
          </List>
        </Stack>
      </DialogContent>
      <DialogActions>
        <Button onClick={onClose}>Done</Button>
      </DialogActions>
    </Dialog>
  )
}

export default PeopleDialog
