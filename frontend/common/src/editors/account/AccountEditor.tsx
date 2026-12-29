import { useCallback, useEffect, useState, type FormEvent, type ReactNode } from 'react'
import { useNavigate } from 'react-router'
import { Alert, Box, Button, Chip, List, ListItem, ListItemText, Stack, Tab, Tabs, TextField, Typography } from '@mui/material'
import { Identity } from '../../services/Identity.ts'
import { Tenants, type TenantRemoval } from '../../services/Tenants.ts'
import { session, useSession } from '../../session/session.ts'
import { useMyProfile } from '../../people/usePeople.ts'
import { useConfirmIdentity } from '../../session/secondStep/ConfirmIdentity.tsx'
import type { EditorProps } from '../../workbench/points.ts'
import type { AccountObject } from './AccountObject.ts'
import DeletedTenants from '../tenants/DeletedTenants.tsx'
import AITab from './AITab.tsx'
import ConnectedPrograms from './ConnectedPrograms.tsx'
import SecondStep from './SecondStep.tsx'
import { NextHolidays, TimeAway, WorkingTime } from './PeopleProfile.tsx'

type Notice = { severity: 'success' | 'error'; text: string } | undefined

function Profile() {
  const { account } = useSession()
  const [displayName, setDisplayName] = useState(account?.user.displayName ?? '')
  const [email, setEmail] = useState(account?.user.email ?? '')
  const [notice, setNotice] = useState<Notice>()
  const { run, dialog } = useConfirmIdentity() // a new email is confirmed
  const changed = displayName !== account?.user.displayName || email !== (account?.user.email ?? '')

  const save = async (e: FormEvent) => {
    e.preventDefault()
    try {
      const saved = await run(() => Identity.updateAccount({ displayName, email }))
      if (!saved) return
      session.updated(saved)
      setNotice({ severity: 'success', text: 'Saved' })
    } catch (err) {
      setNotice({ severity: 'error', text: (err as Error).message })
    }
  }

  return (
    <Stack component="form" spacing={2} onSubmit={save} sx={{ maxWidth: 420 }}>
      <Typography variant="h6" component="h2">Profile</Typography>
      <TextField label="Username" value={account?.user.username ?? ''} disabled helperText="Usernames cannot change" />
      <TextField label="Display name" helperText="The chat calls you by its first word; choose another name or a tone in Settings › AI › Chat" value={displayName} onChange={(e) => setDisplayName(e.target.value)} />
      <TextField label="Email" type="email" value={email} onChange={(e) => setEmail(e.target.value)} />
      {notice && <Alert severity={notice.severity}>{notice.text}</Alert>}
      <Box>
        <Button type="submit" variant="contained" disabled={!changed}>Save</Button>
      </Box>
      {dialog}
    </Stack>
  )
}

function Password() {
  const [current, setCurrent] = useState('')
  const [next, setNext] = useState('')
  const [confirm, setConfirm] = useState('')
  const [notice, setNotice] = useState<Notice>()
  const mismatch = confirm !== '' && confirm !== next

  const save = async (e: FormEvent) => {
    e.preventDefault()
    if (mismatch) return
    try {
      session.updated(await Identity.updateAccount({ currentPassword: current, newPassword: next }))
      setCurrent('')
      setNext('')
      setConfirm('')
      setNotice({ severity: 'success', text: 'Password changed. You are signed out everywhere else.' })
    } catch (err) {
      setNotice({ severity: 'error', text: (err as Error).message })
    }
  }

  return (
    <Stack component="form" spacing={2} onSubmit={save} sx={{ maxWidth: 420 }}>
      <Typography variant="h6" component="h2">Password</Typography>
      <TextField label="Current password" type="password" autoComplete="current-password" value={current} onChange={(e) => setCurrent(e.target.value)} />
      <TextField label="New password" type="password" autoComplete="new-password" helperText="At least 8 characters" value={next} onChange={(e) => setNext(e.target.value)} />
      <TextField label="Confirm new password" type="password" autoComplete="new-password" error={mismatch} helperText={mismatch ? 'The passwords differ' : undefined} value={confirm} onChange={(e) => setConfirm(e.target.value)} />
      {notice && <Alert severity={notice.severity}>{notice.text}</Alert>}
      <Box>
        <Button type="submit" variant="contained" disabled={!current || !next || mismatch}>Change password</Button>
      </Box>
    </Stack>
  )
}

function MyTenants() {
  const { account } = useSession()
  const [error, setError] = useState<string>()
  const [removals, setRemovals] = useState<TenantRemoval[]>([])
  const load = useCallback(() => {
    Tenants.removals().then((r) => setRemovals(r.all ? [] : r.removals), () => {}) // everybody's are in Administration › Tenants
  }, [])
  useEffect(load, [load])
  if (!account) return null
  return (
    <Stack spacing={1} sx={{ maxWidth: 520 }}>
      <Typography variant="h6" component="h2">Tenants</Typography>
      <List dense disablePadding>
        {account.tenants.map((t) => (
          <ListItem
            key={t.id}
            secondaryAction={
              t.id === account.tenantId ? (
                <Chip size="small" label="Current" />
              ) : (
                <Button size="small" onClick={() => session.switchTenant(t.id).catch((err: Error) => setError(err.message))}>
                  Switch
                </Button>
              )
            }
          >
            <ListItemText primary={t.name} />
          </ListItem>
        ))}
      </List>
      {error && <Alert severity="error">{error}</Alert>}
      {removals.length > 0 && <DeletedTenants removals={removals} onChange={() => { load(); void session.load() }} />}
    </Stack>
  )
}

type AccountTab = 'profile' | 'time' | 'security' | 'tenants' | 'ai'

// The account page, in tabs (forge 250b-2): the user's profile, where and
// when they work and their time away (forge 26l-3a, with the People app),
// password, tenants, and AI credits and keys. In single-user mode it offers
// setting up accounts.
function AccountEditor({ registry }: EditorProps<AccountObject>) {
  const s = useSession()
  const [tab, setTab] = useState<AccountTab>('profile')
  const { missing } = useMyProfile() // no People app here
  const navigate = useNavigate()

  if (s.status === 'singleUser') {
    return (
      <Stack spacing={2} sx={{ p: 3, maxWidth: 520 }}>
        <Typography variant="h6" component="h2">Single-user mode</Typography>
        <Typography variant="body2" color="text.secondary">
          There are no accounts yet, so nobody signs in and everyone is the administrator. Setting up accounts makes the first tenant and its
          administrator, and everything made so far becomes theirs.
        </Typography>
        <Box>
          <Button variant="contained" onClick={() => navigate('/setup?next=/workbench')}>Set up accounts</Button>
        </Box>
      </Stack>
    )
  }
  const tabs: { id: AccountTab; label: string; body: ReactNode }[] = [
    { id: 'profile', label: 'Profile', body: <Profile /> },
    ...(missing ? [] : [{ id: 'time' as const, label: 'Working time', body: <Stack spacing={5}><WorkingTime /><TimeAway /><NextHolidays /></Stack> }]),
    { id: 'security', label: 'Security', body: <Stack spacing={5}><SecondStep /><Password /><ConnectedPrograms /></Stack> },
    { id: 'tenants', label: 'Tenants', body: <MyTenants /> },
    { id: 'ai', label: 'AI', body: <AITab registry={registry} /> },
  ]
  const shown = tabs.some((t) => t.id === tab) ? tab : 'profile'
  return (
    <Stack sx={{ height: '100%', minHeight: 0 }}>
      <Tabs value={shown} onChange={(_, t: AccountTab) => setTab(t)} variant="scrollable" allowScrollButtonsMobile aria-label="Account" sx={{ borderBottom: 1, borderColor: 'divider', flexShrink: 0 }}>
        {tabs.map((t) => <Tab key={t.id} value={t.id} label={t.label} id={`account-tab-${t.id}`} aria-controls={`account-${t.id}`} data-guide={`account.${t.id}`} />)}
      </Tabs>
      {/* All stay mounted, so what was typed in one is there on coming back */}
      {tabs.map((t) => (
        <Box key={t.id} role="tabpanel" id={`account-${t.id}`} aria-labelledby={`account-tab-${t.id}`} hidden={t.id !== shown} sx={{ p: 3, overflow: 'auto', flex: 1, minHeight: 0 }}>
          {t.body}
        </Box>
      ))}
    </Stack>
  )
}

export default AccountEditor
