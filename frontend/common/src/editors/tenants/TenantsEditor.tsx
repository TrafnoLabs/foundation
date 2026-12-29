import { useCallback, useEffect, useState } from 'react'
import {
  Alert,
  Box,
  Button,
  Chip,
  Dialog,
  DialogActions,
  DialogContent,
  DialogTitle,
  IconButton,
  List,
  ListItem,
  ListItemButton,
  ListItemText,
  MenuItem,
  Select,
  Stack,
  Tab,
  Tabs,
  TextField,
  Tooltip,
  Typography,
} from '@mui/material'
import AddIcon from '@mui/icons-material/Add'
import BlockIcon from '@mui/icons-material/Block'
import DeleteIcon from '@mui/icons-material/Delete'
import EditIcon from '@mui/icons-material/Edit'
import PersonAddAltIcon from '@mui/icons-material/PersonAddAlt'
import PersonRemoveIcon from '@mui/icons-material/PersonRemove'
import SupportIcon from '@mui/icons-material/SupportAgent'
import NameDialog from '../../components/folders/NameDialog.tsx'
import ToolbarAction from '../../components/folders/ToolbarAction.tsx'
import ShareDialog from '../../components/share/ShareDialog.tsx'
import { useQuery } from '../../live/useQuery.ts'
import type { AppSales, SeatPrice } from '../../services/AppCatalog.ts'
import { ServiceError, Tenants, type Member, type TenantRemoval, type TenantSeats, type TenantSummary } from '../../services/Tenants.ts'
import { Users, type UserSummary } from '../../services/Users.ts'
import { PersonalMark } from '../../session/PersonalMark.tsx'
import { useSession } from '../../session/session.ts'
import { useCan } from '../../session/permissions.ts'
import type { EditorRegistry } from '../../pages/workbench/EditorRegistry.ts'
import { useContributions } from '../../workbench/extensions/index.ts'
import AICreditsTab from './AICreditsTab.tsx'
import BulkMailTab from './BulkMailTab.tsx'
import DeletedTenants from './DeletedTenants.tsx'
import DeleteTenantDialog from './DeleteTenantDialog.tsx'
import { deletedText } from './deleted.ts'
import Subscribers from './Subscribers.tsx'
import { SuspendDialog, Suspensions } from './Suspending.tsx'
import SponsorSwitch from './SponsorSwitch.tsx'
import SubscriptionTab from './SubscriptionTab.tsx'
import { current, money, people, subscribersOf } from './subscribers.ts'
import ApplicationsTab from './ApplicationsTab.tsx'
import UserDialog from '../users/UserDialog.tsx'
import SomebodysOwn from './SomebodysOwn.tsx'
import CopyingOut from './CopyingOut.tsx'
import TenantSecondStep from './TenantSecondStep.tsx'
import HelpDialog from './HelpDialog.tsx'
import SeatDialog from './SeatDialog.tsx'
import { takenLine, personalLine } from './seatText.ts'
import GroupsTab from './groups/GroupsTab.tsx'
import PersonAccess from './groups/PersonAccess.tsx'
import { TimeStamp } from '../../time/TimeStamp.tsx'
import { tenantActions, type TenantActionContribution } from './points.ts'
import ListSearchBox from '../../search/ListSearchBox.tsx'
import { useListSearch } from '../../search/useListSearch.ts'
import { onShowApplications } from './showApplications.ts'

const defaultTenant = '1'

// The entry above the tenants that shows who subscribes (forge 88m-1)
const everySubscriber = 'subscribers'

// The entry under the tenants that shows the deleted ones (forge 88k-10)
const deletedOnes = 'deleted'

// Adding a guest by email and name (forge 26j-4a): someone who never signs
// in here, holding no role until one is granted, who talks to the tenant's
// bots once a Nexus administrator links their chat accounts
function GuestDialog({ tenant, onClose, onAdded, fail }: { tenant: TenantSummary; onClose: () => void; onAdded: () => void; fail: (err: unknown) => void }) {
  const [email, setEmail] = useState('')
  const [name, setName] = useState('')
  const [busy, setBusy] = useState(false)
  const valid = /^[^\s@]+@[^\s@]+$/.test(email.trim())
  const add = async () => {
    setBusy(true)
    try {
      await Tenants.addGuest(tenant.id, email.trim(), name.trim())
      onAdded()
      onClose()
    } catch (err) {
      fail(err)
    } finally {
      setBusy(false)
    }
  }
  return (
    <Dialog open onClose={onClose}>
      <DialogTitle>Add a guest to {tenant.name}</DialogTitle>
      <DialogContent>
        <Typography variant="body2" color="text.secondary" sx={{ mb: 2 }}>
          A guest never signs in here and holds no role until you grant one. Link their chat accounts in Messaging so the bot can act for them.
        </Typography>
        <Stack spacing={2}>
          <TextField autoFocus label="Email" value={email} onChange={(e) => setEmail(e.target.value)} size="small" />
          <TextField label="Full name" value={name} onChange={(e) => setName(e.target.value)} size="small" />
        </Stack>
      </DialogContent>
      <DialogActions>
        <Button onClick={onClose}>Cancel</Button>
        <Button variant="contained" disabled={!valid || busy} onClick={() => void add()}>
          Add guest
        </Button>
      </DialogActions>
    </Dialog>
  )
}

// The selected tenant's members with their roles there, with adding (as
// Editor) and removing; roles are changed in the Share dialog, from within
// the tenant. Who may manage groups sees each person's access, and the
// list again whenever membership, roles or groups change (forge 88d).
function Members({ tenant, users, current, onChange, fail }: { tenant: TenantSummary; users: UserSummary[]; current: boolean; onChange: () => void; fail: (err: unknown) => void }) {
  const can = useCan()
  const [members, setMembers] = useState<Member[]>([])
  const [adding, setAdding] = useState('')
  const [sharing, setSharing] = useState(false)
  const [guesting, setGuesting] = useState(false)
  const [helping, setHelping] = useState(false)
  const [person, setPerson] = useState<Member>()
  const [making, setMaking] = useState(false)
  const [seats, setSeats] = useState<TenantSeats>()
  // Adding a seat (forge 79b-1), for the person who found none, if any
  const [seating, setSeating] = useState<{ person?: UserSummary }>()
  const resource = `tenant:${tenant.id}`
  const mayGroups = can('tenant.manageGroups', resource)
  const changed = useQuery(mayGroups ? 'groups.list' : undefined, { tenant: tenant.id }).data
  // A seat bought elsewhere shows by itself (forge 79b-1)
  const mayPay = can('app.install', resource)
  const held = useQuery<SeatPrice>(mayPay ? 'apps.seats' : undefined, { tenant: tenant.id }).data?.seats

  const load = useCallback(() => {
    Tenants.members(tenant.id).then((r) => { setMembers(r.users); setSeats(r.seats) }, fail)
  }, [tenant.id, fail])
  useEffect(load, [load, changed, held])

  const run = async (op: () => Promise<unknown>) => {
    try {
      await op()
      load()
      onChange()
    } catch (err) {
      fail(err)
    }
  }
  const join = async (id: string) => {
    await Tenants.addMember(tenant.id, id)
    setAdding('')
  }
  const add = () => run(async () => {
    try {
      await join(adding)
    } catch (err) {
      if (!mayPay || !(err instanceof ServiceError) || err.errorCode !== 'no_seat_left') throw err
      setSeating({ person: users.find((u) => u.id === adding) })
    }
  })
  const { shown, needed, box } = useListSearch(members, (m) => ({ id: m.id, title: m.displayName, keywords: m.username, text: `${m.roles.join(' ')}${m.guest ? ' guest' : ''}${m.disabled ? ' disabled' : ''}` }))
  const others = users.filter((u) => !members.some((m) => m.id === u.id))

  return (
    <Stack spacing={1} sx={{ minWidth: 0 }}>
      <Stack direction="row" spacing={1} sx={{ alignItems: 'center' }}>
        <Typography variant="subtitle1" component="h3" sx={{ flex: 1 }}>
          Members of {tenant.name}
        </Typography>
        <Button size="small" startIcon={<PersonAddAltIcon />} disabled={!can('tenant.addGuest', resource)} onClick={() => setGuesting(true)}>
          Add guest…
        </Button>
        {!tenant.personal && can('tenant.help', 'app') && tenant.id !== '2' && tenant.id !== '3' && (
          <Button size="small" startIcon={<SupportIcon />} onClick={() => setHelping(true)}>
            Help this tenant…
          </Button>
        )}
        <Tooltip title={current ? 'Grant and revoke roles in this tenant' : 'Switch to this tenant to change its roles'}>
          <span>
            <Button size="small" disabled={!current || !can('grant.read', resource)} onClick={() => setSharing(true)}>
              Roles…
            </Button>
          </span>
        </Tooltip>
      </Stack>
      {seats && (
        <Stack direction="row" spacing={1} sx={{ alignItems: 'center' }}>
          <Typography variant="body2" color={seats.taken > seats.total ? 'warning.main' : 'text.secondary'}>
            {takenLine(seats)}
          </Typography>
          {mayPay && (
            <Button size="small" onClick={() => setSeating({})} sx={{ flexShrink: 0 }}>
              Add a seat…
            </Button>
          )}
        </Stack>
      )}
      {seats?.personal && (
        <Typography variant="body2" color="text.secondary">
          {personalLine}
        </Typography>
      )}
      {seating && (
        <SeatDialog
          tenantId={tenant.id}
          person={seating.person?.displayName}
          onClose={() => { setSeating(undefined); load() }}
          onAdded={async () => {
            if (seating.person) await join(seating.person.id)
            load()
            onChange()
          }}
        />
      )}
      {can('tenant.update', resource) && <TenantSecondStep tenant={tenant} members={members} fail={fail} />}
      {!tenant.personal && can('tenant.update', resource) && <CopyingOut key={tenant.id} tenant={tenant} fail={fail} />}
      {needed && <ListSearchBox {...box} label="Search members" />}
      <List dense disablePadding>
        {shown.map((m) => (
          <ListItem
            key={m.id}
            sx={{ pr: 16 }}
            secondaryAction={
              <>
                {mayGroups && !m.guest && !m.helpingUntil && (
                  <Button size="small" aria-label={`Access of ${m.username}`} onClick={() => setPerson(m)} sx={{ mr: 1 }}>
                    Access
                  </Button>
                )}
                {m.helpingUntil ? (
                  <Button size="small" aria-label={`End the help of ${m.username}`} onClick={() => void run(() => Tenants.endHelp(tenant.id, m.id))}>
                    End now
                  </Button>
                ) : (
                  <Tooltip title="Remove from the tenant">
                    <IconButton edge="end" aria-label={`Remove ${m.username}`} onClick={() => void run(() => Tenants.removeMember(tenant.id, m.id))}>
                      <PersonRemoveIcon fontSize="small" />
                    </IconButton>
                  </Tooltip>
                )}
              </>
            }
          >
            <ListItemText
              primary={m.displayName}
              secondary={
                <>
                  {`${m.username}${m.guest ? ' · guest' : ''}${m.unseated ? ' · no seat' : ''} · ${m.roles.length ? m.roles.join(', ') : 'no role'}${m.superAdmin ? ' · Super Administrator' : ''}${m.disabled ? ' · disabled' : ''}`}
                  {m.helpingUntil && <> · helping until <TimeStamp value={m.helpingUntil} variant="body2" /></>}
                </>
              }
            />
          </ListItem>
        ))}
        {members.length === 0 && <Typography variant="body2" color="text.secondary">No members</Typography>}
      </List>
      {person && <PersonAccess person={{ id: person.id, name: person.displayName }} tenants={[tenant]} everything={person.superAdmin} onClose={() => setPerson(undefined)} />}
      {guesting && <GuestDialog tenant={tenant} onClose={() => setGuesting(false)} onAdded={() => { load(); onChange() }} fail={fail} />}
      {helping && <HelpDialog tenant={tenant} users={others} onClose={() => setHelping(false)} onStarted={() => { load(); onChange() }} />}
      {sharing && (
        <ShareDialog
          resource={resource}
          title={tenant.name}
          onClose={() => {
            setSharing(false)
            load()
          }}
        />
      )}
      {tenant.personal && (
        <Typography variant="body2" color="text.secondary">
          This is somebody’s own tenant. Its Owner asks people in from Account › Tenants, at most three in all, and they come in by saying yes.
        </Typography>
      )}
      {!tenant.personal && users.length > 0 && others.length === 0 && (
        <Typography variant="body2" color="text.secondary">
          Everyone with an account is already a member.
        </Typography>
      )}
      <Stack direction="row" spacing={1} sx={{ alignItems: 'center', display: users.length && !tenant.personal ? undefined : 'none' }}>
        {others.length > 0 && (
          <>
            <Select size="small" displayEmpty value={adding} onChange={(e) => setAdding(e.target.value)} sx={{ minWidth: 200 }} inputProps={{ 'aria-label': 'User to add' }}>
              <MenuItem value="">
                <em>Add a user…</em>
              </MenuItem>
              {others.map((u) => (
                <MenuItem key={u.id} value={u.id}>
                  {u.displayName} ({u.username})
                </MenuItem>
              ))}
            </Select>
            <Button
              startIcon={<AddIcon />}
              disabled={!adding}
              onClick={() => void add()}
            >
              Add
            </Button>
          </>
        )}
        {can('user.create', 'app') && (
          <Button startIcon={<PersonAddAltIcon />} onClick={() => setMaking(true)}>
            New user…
          </Button>
        )}
      </Stack>
      {making && (
        <UserDialog
          tenants={[tenant]}
          tenantIds={[tenant.id]}
          self={false}
          onClose={() => setMaking(false)}
          onSaved={() => {
            setMaking(false)
            load()
            onChange()
          }}
        />
      )}
    </Stack>
  )
}

// Administration › Tenants: create, rename and delete tenants, and choose
// their members, groups (forge 88d), applications (forge 88b), bulk mail
// (forge 62c-3), AI
// credits (forge 250b-1) and subscription (forge 88m-1), or see everyone who
// subscribes and the deleted tenants (forge 88k-10). A tenant's Owner or
// Administrator sees only their tenant, and adds no one: adding needs the
// users list (user.list).
function TenantsEditor({ registry }: { registry: EditorRegistry }) {
  const s = useSession()
  const can = useCan()
  const mayListUsers = can('user.list', 'app')
  const [tenants, setTenants] = useState<TenantSummary[]>([])
  const [users, setUsers] = useState<UserSummary[]>([])
  const [selected, setSelected] = useState<string>()
  const [error, setError] = useState<string>()
  const [creating, setCreating] = useState(false)
  const [renaming, setRenaming] = useState(false)
  const [deleting, setDeleting] = useState(false)
  const [suspending, setSuspending] = useState(false) // or lifting
  const [asking, setAsking] = useState<TenantActionContribution>()
  const [tab, setTab] = useState<'members' | 'groups' | 'applications' | 'credits' | 'bulkMail' | 'subscription'>('members')
  const [done, setDone] = useState<string>()
  const actions = useContributions(tenantActions, { can, tenantId: s.account?.tenantId ?? defaultTenant })
  const [removals, setRemovals] = useState<TenantRemoval[]>([])
  const fail = useCallback((err: unknown) => setError((err as Error).message), [])

  const load = useCallback(() => {
    Tenants.list().then((r) => setTenants(r.tenants), fail)
    Tenants.removals().then((r) => setRemovals(r.removals), fail)
    if (mayListUsers) Users.list().then((r) => setUsers(r.users), fail)
  }, [fail, mayListUsers])
  useEffect(load, [load])
  // A link to a tenant's applications (forge 88j-3) shows them
  useEffect(() => onShowApplications((id) => { setSelected(id); setTab('applications') }), [])

  const search = useListSearch(tenants, (t) => ({ id: t.id, title: t.name }))
  // Who administers one tenant only has no list to choose from
  const tenant = tenants.find((t) => t.id === selected) ?? (tenants.length === 1 && selected !== everySubscriber && selected !== deletedOnes ? tenants[0] : undefined)
  // Somebody else's personal tenant (forge 79a-2)
  const closed = !!tenant?.personal && !can('tenant.read', `tenant:${tenant.id}`)
  const mayInstall = !!tenant && can('app.install', `tenant:${tenant.id}`)
  const mayGroups = !!tenant && can('tenant.manageGroups', `tenant:${tenant.id}`)
  const mayCredits = can('aiCredits.give', 'app')
  const mayBulkMail = can('bulkMail.manage', 'app')
  const maySales = can('appCatalog.offer', 'app')
  const { data: sales, error: salesError } = useQuery<AppSales>(maySales ? 'apps.sales' : undefined)
  const subscribers = sales ? subscribersOf(sales, (id) => tenants.find((t) => t.id === id)?.name).filter((x) => x.subscriptions.some(current)) : []
  const showDeleted = selected === deletedOnes
  const everyone = maySales && selected === everySubscriber
  const shown = (tab === 'applications' && !mayInstall) || (tab === 'groups' && !mayGroups) || (tab === 'credits' && !mayCredits) || (tab === 'bulkMail' && !mayBulkMail) || (tab === 'subscription' && !maySales) ? 'members' : tab
  const paysFor = (id: string) => {
    const x = subscribers.find((x) => x.tenantId === id)
    return x ? ` · ${[...x.subscriptions.filter((y) => current(y) && !y.extra).map((y) => y.item), ...(x.extraPeople ? [`${people(x.extraPeople)} more`] : [])].join(', ')}` : ''
  }
  const suspended = !!tenant?.suspensions?.length && !tenant.suspensions[0].liftedAt
  const maySuspend = can('tenant.suspend', 'app')
  const run = async (op: () => Promise<unknown>) => {
    setError(undefined)
    try {
      await op()
      load()
    } catch (err) {
      fail(err)
    }
  }

  return (
    <Stack sx={{ height: '100%', minHeight: 0 }}>
      <Stack direction="row" sx={{ px: 1, borderBottom: 1, borderColor: 'divider', alignItems: 'center' }}>
        <ToolbarAction title="New tenant" disabled={!can('tenant.create', 'app')} onClick={() => setCreating(true)}>
          <AddIcon />
        </ToolbarAction>
        <ToolbarAction title="Rename tenant" disabled={!tenant || (!!tenant.personal && !can('tenant.update', `tenant:${tenant.id}`))} onClick={() => setRenaming(true)}>
          <EditIcon />
        </ToolbarAction>
        <ToolbarAction title={tenant?.id === defaultTenant ? 'The default tenant cannot be deleted' : 'Delete tenant'} disabled={!tenant || tenant.id === defaultTenant || !can('tenant.delete', `tenant:${tenant.id}`)} onClick={() => setDeleting(true)}>
          <DeleteIcon />
        </ToolbarAction>
        {maySuspend && (
          <ToolbarAction title={suspended ? 'Lift the suspension' : 'Suspend tenant'} disabled={!tenant || ['1', '2', '3'].includes(tenant.id) || tenant.id === s.account?.tenantId} onClick={() => setSuspending(true)}>
            <BlockIcon />
          </ToolbarAction>
        )}
      </Stack>
      {done && (
        <Alert severity="success" onClose={() => setDone(undefined)} sx={{ m: 1 }}>
          {done}
        </Alert>
      )}
      {error && (
        <Alert severity="error" onClose={() => setError(undefined)} sx={{ m: 1 }}>
          {error}
        </Alert>
      )}
      <Stack direction={{ xs: 'column', sm: 'row' }} spacing={2} sx={{ flex: 1, minHeight: 0, p: 1, overflow: 'auto' }}>
        <Box sx={{ width: { xs: '100%', sm: 280 }, maxHeight: { xs: '35%', sm: 'none' }, overflow: { xs: 'auto', sm: 'visible' }, flexShrink: 0 }}>
        {search.needed && <ListSearchBox {...search.box} label="Search tenants" />}
        <List dense aria-label="Tenants">
          {maySales && (
            <ListItemButton selected={everyone} onClick={() => setSelected(everySubscriber)} divider>
              <ListItemText primary="Subscribers" secondary={sales?.seller ? `${subscribers.length} now · ${money(subscribers.reduce((n, x) => n + x.monthly, 0), sales.currency)} a month` : 'Who pays for what'} />
            </ListItemButton>
          )}
          {search.shown.map((t) => (
            <ListItemButton key={t.id} selected={t.id === tenant?.id} onClick={() => setSelected(t.id)}>
              <ListItemText
                primary={<>{t.name + (t.id === s.account?.tenantId ? ' (current)' : '')} {t.personal && <PersonalMark />} {!!t.suspensions?.length && !t.suspensions[0].liftedAt && <Chip size="small" color="warning" variant="outlined" label="Suspended" />}</>}
                secondary={`${t.members} member${t.members === 1 ? '' : 's'}${t.id === defaultTenant ? ' · default, has the Libraries' : ''}${paysFor(t.id)}`}
              />
            </ListItemButton>
          ))}
          {removals.length > 0 && (
            <ListItemButton selected={showDeleted} onClick={() => setSelected(deletedOnes)}>
              <ListItemText primary="Deleted tenants" secondary={deletedText(removals)} />
            </ListItemButton>
          )}
        </List>
        </Box>
        <Box sx={{ flex: 1, minWidth: 0 }}>
          {tenant && !!tenant.suspensions?.length && <Suspensions key={tenant.id} all={tenant.suspensions} onLift={() => setSuspending(true)} />}
          {tenant && !closed && actions.length > 0 && (
            <Stack direction="row" spacing={1} sx={{ mb: 1 }}>
              {actions.map((a) => (
                <Button key={a.id} size="small" variant="outlined" onClick={() => setAsking(a)}>
                  {a.title}
                </Button>
              ))}
            </Stack>
          )}
          {tenant && (
            <Tabs value={shown} onChange={(_, v: typeof tab) => setTab(v)} sx={{ mb: 1 }}>
              <Tab value="members" label="Members" />
              {mayGroups && <Tab value="groups" label="Groups" />}
              {mayInstall && <Tab value="applications" label="Applications" />}
              {maySales && <Tab value="subscription" label="Subscription" />}
              {mayCredits && <Tab value="credits" label="AI credits" />}
              {mayBulkMail && <Tab value="bulkMail" label="Bulk mail" />}
            </Tabs>
          )}
          {showDeleted ? (
            <DeletedTenants removals={removals} onChange={load} />
          ) : everyone ? (
            <Subscribers
              sales={sales}
              error={salesError?.message}
              tenants={tenants}
              onOpen={(id) => {
                setSelected(id)
                setTab('subscription')
              }}
            />
          ) : tenant && shown === 'subscription' ? (
            <>
              {!tenant.personal && !['2', '3'].includes(tenant.id) && can('tenant.sponsor', 'app') && <SponsorSwitch tenant={tenant} onChange={load} fail={fail} />}
              <SubscriptionTab key={tenant.id} tenant={tenant} sales={sales} error={salesError?.message} />
            </>
          ) : tenant && shown === 'bulkMail' ? (
            <BulkMailTab key={tenant.id} tenant={tenant} />
          ) : tenant && shown === 'credits' ? (
            <AICreditsTab key={tenant.id} tenant={tenant} />
          ) : tenant && shown === 'applications' ? (
            <ApplicationsTab key={tenant.id} tenant={tenant} />
          ) : tenant && shown === 'groups' ? (
            <GroupsTab key={tenant.id} tenant={tenant} registry={tenant.id === (s.account?.tenantId ?? defaultTenant) ? registry : undefined} />
          ) : tenant && closed ? (
            <SomebodysOwn key={tenant.id} tenant={tenant} users={users} fail={fail} />
          ) : tenant ? (
            <Members tenant={tenant} users={users} current={tenant.id === (s.account?.tenantId ?? defaultTenant)} onChange={load} fail={fail} />
          ) : (
            <Typography variant="body2" color="text.secondary" sx={{ p: 1 }}>
              Select a tenant to see its members, groups and applications.
            </Typography>
          )}
        </Box>
      </Stack>
      {creating && <NameDialog open title="New tenant" onClose={() => setCreating(false)} onCreate={(name) => { setCreating(false); void run(() => Tenants.create(name)) }} />}
      {renaming && tenant && (
        <NameDialog open title={`Rename ${tenant.name}`} onClose={() => setRenaming(false)} onCreate={(name) => { setRenaming(false); void run(() => Tenants.rename(tenant.id, name)) }} />
      )}
      <Dialog open={!!asking && !!tenant} onClose={() => setAsking(undefined)}>
        <DialogTitle>{asking?.confirm.title}</DialogTitle>
        <DialogContent>
          <Typography variant="body2">{asking?.confirm.text}</Typography>
        </DialogContent>
        <DialogActions>
          <Button onClick={() => setAsking(undefined)}>Cancel</Button>
          <Button
            variant="contained"
            onClick={() => {
              const a = asking
              setAsking(undefined)
              setDone(undefined)
              if (a && tenant) void run(async () => setDone((await a.run(tenant)) || `${a.title}: done`))
            }}
          >
            {asking?.confirm.label ?? asking?.title}
          </Button>
        </DialogActions>
      </Dialog>
      {suspending && tenant && (
        <SuspendDialog
          tenant={tenant}
          lift={suspended}
          onClose={() => setSuspending(false)}
          onDone={(said) => {
            setSuspending(false)
            setDone(said)
            load()
          }}
        />
      )}
      {deleting && tenant && (
        <DeleteTenantDialog
          tenant={tenant}
          current={tenant.id === s.account?.tenantId}
          only={s.account?.tenants.length === 1 && s.account.tenants[0].id === tenant.id}
          onClose={() => setDeleting(false)}
          onDeleted={() => {
            setDeleting(false)
            if (tenant.id === s.account?.tenantId) return location.reload() // this session's tenant is closed
            setSelected(undefined)
            setDone(`${tenant.name} is deleted. It can be brought back under Deleted tenants.`)
            load()
          }}
        />
      )}
    </Stack>
  )
}

export default TenantsEditor
