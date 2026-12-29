import { useState } from 'react'
import {
  Alert,
  Button,
  Checkbox,
  Dialog,
  DialogActions,
  DialogContent,
  DialogTitle,
  FormControlLabel,
  ListItemText,
  MenuItem,
  Select,
  Stack,
  TextField,
} from '@mui/material'
import type { TenantSummary } from '../../services/Tenants.ts'
import { useSession } from '../../session/session.ts'
import { Users, type UserSummary } from '../../services/Users.ts'

interface Draft {
  username: string
  displayName: string
  email: string
  password: string
  superAdmin: boolean
  disabled: boolean
  tenantIds: string[]
}

const empty: Draft = { username: '', displayName: '', email: '', password: '', superAdmin: false, disabled: false, tenantIds: [] }

// Creates a user, or edits one: their profile, flags and a new password.
// Tenants are chosen when creating, with tenantIds
// ticked at first; afterwards the Tenant editor does it.
export default function UserDialog({
  user,
  tenants,
  tenantIds = [],
  self,
  onClose,
  onSaved,
}: {
  user?: UserSummary
  tenants: TenantSummary[]
  tenantIds?: string[]
  self: boolean
  onClose: () => void
  onSaved: () => void
}) {
  const [draft, setDraft] = useState<Draft>(
    user ? { ...empty, username: user.username, displayName: user.displayName, email: user.email ?? '', superAdmin: user.superAdmin, disabled: !!user.disabled, tenantIds: user.tenantIds } : { ...empty, tenantIds },
  )
  const [error, setError] = useState<string>()
  const { account: me } = useSession()
  const set = (patch: Partial<Draft>) => setDraft((d) => ({ ...d, ...patch }))
  const valid = user ? true : draft.username.trim() !== '' && draft.password !== '' && draft.tenantIds.length > 0

  const save = async () => {
    try {
      if (user) {
        await Users.update({
          userId: user.id,
          displayName: draft.displayName,
          email: draft.email,
          superAdmin: draft.superAdmin,
          disabled: draft.disabled,
          password: draft.password || undefined,
        })
      } else {
        await Users.create({ ...draft })
      }
      onSaved()
    } catch (err) {
      setError((err as Error).message)
    }
  }

  return (
    <Dialog open onClose={onClose} fullWidth maxWidth="xs">
      <DialogTitle>{user ? `Edit ${user.username}` : 'New user'}</DialogTitle>
      <DialogContent>
        <Stack spacing={2} sx={{ pt: 1 }}>
          <TextField label="Username" value={draft.username} disabled={!!user} autoFocus={!user} onChange={(e) => set({ username: e.target.value })} />
          <TextField label="Display name" value={draft.displayName} onChange={(e) => set({ displayName: e.target.value })} />
          <TextField label="Email" type="email" value={draft.email} onChange={(e) => set({ email: e.target.value })} />
          <TextField
            label={user ? 'New password' : 'Password'}
            type="password"
            autoComplete="new-password"
            helperText={user ? 'Leave empty to keep it. A new one signs them out.' : 'At least 8 characters; they can change it on their Account page'}
            value={draft.password}
            onChange={(e) => set({ password: e.target.value })}
          />
          {!user && (
            <Select
              multiple
              displayEmpty
              value={draft.tenantIds}
              onChange={(e) => set({ tenantIds: typeof e.target.value === 'string' ? e.target.value.split(',') : e.target.value })}
              renderValue={(ids) => (ids.length ? ids.map((id) => tenants.find((t) => t.id === id)?.name ?? id).join(', ') : 'Tenants…')}
              inputProps={{ 'aria-label': 'Tenants' }}
            >
              {tenants.map((t) => (
                <MenuItem key={t.id} value={t.id}>
                  <Checkbox checked={draft.tenantIds.includes(t.id)} size="small" />
                  <ListItemText primary={t.name} />
                </MenuItem>
              ))}
            </Select>
          )}
          <FormControlLabel
            control={<Checkbox checked={draft.superAdmin} disabled={self} onChange={(e) => set({ superAdmin: e.target.checked })} />}
            label="Super Administrator: everything, everywhere"
          />
          {user && (
            <FormControlLabel
              control={<Checkbox checked={draft.disabled} disabled={self} onChange={(e) => set({ disabled: e.target.checked })} />}
              label="Disabled: cannot sign in"
            />
          )}
          {user?.secondStep && !self && me?.user.superAdmin && <ResetSecondStep user={user} onReset={onSaved} />}
          {user && !self && <AskToLeave user={user} onAsked={onSaved} />}
          {error && <Alert severity="error">{error}</Alert>}
        </Stack>
      </DialogContent>
      <DialogActions>
        <Button onClick={onClose}>Cancel</Button>
        <Button onClick={() => void save()} disabled={!valid}>
          {user ? 'Save' : 'Create'}
        </Button>
      </DialogActions>
    </Dialog>
  )
}

// For somebody who lost their phone and their recovery codes (forge 88l-3).
// The username is typed, since whoever asks may not be who they say.
function ResetSecondStep({ user, onReset }: { user: UserSummary; onReset: () => void }) {
  const [asking, setAsking] = useState(false)
  const [typed, setTyped] = useState('')
  const [error, setError] = useState<string>()
  const reset = () => Users.resetFactors(user.id).then(onReset, (err: Error) => setError(err.message))
  if (!asking) return <Button color="error" sx={{ alignSelf: 'flex-start' }} onClick={() => setAsking(true)}>Reset two-factor sign-in…</Button>
  return (
    <Stack spacing={1}>
      <Alert severity="warning">
        Be sure that it is {user.displayName || user.username} who asked. Their authenticator apps and recovery codes stop working, they are signed out everywhere, and their next sign-in with their password sets up a new one.
      </Alert>
      <TextField label={`Type ${user.username} to reset it`} value={typed} autoFocus autoComplete="off" onChange={(e) => setTyped(e.target.value)} />
      {error && <Alert severity="error">{error}</Alert>}
      <Button color="error" variant="outlined" sx={{ alignSelf: 'flex-start' }} disabled={typed.trim() !== user.username} onClick={() => void reset()}>Reset two-factor sign-in</Button>
    </Stack>
  )
}

// For somebody who wrote in to have their account deleted and cannot sign in
// (forge 88k-9): only they can say yes, by the link mailed to them.
function AskToLeave({ user, onAsked }: { user: UserSummary; onAsked: () => void }) {
  const [asking, setAsking] = useState(false)
  const [error, setError] = useState<string>()
  const ask = () => Users.askToLeave(user.id).then(onAsked, (err: Error) => setError(err.message))
  if (!asking) return <Button color="error" sx={{ alignSelf: 'flex-start' }} onClick={() => setAsking(true)}>Ask to delete…</Button>
  return (
    <Stack spacing={1}>
      <Alert severity="info">
        For somebody who wants their account deleted and cannot sign in. {user.displayName || user.username} is mailed a link that says what goes and what stays, and nothing happens until they say so there.
      </Alert>
      {error && <Alert severity="error">{error}</Alert>}
      <Button color="error" variant="outlined" sx={{ alignSelf: 'flex-start' }} onClick={() => void ask()}>Mail them the link</Button>
    </Stack>
  )
}
