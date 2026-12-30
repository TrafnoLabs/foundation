import { createElement, useEffect, useRef, useState } from 'react'
import {
  Alert,
  Box,
  Button,
  Checkbox,
  Chip,
  CircularProgress,
  Dialog,
  DialogActions,
  DialogContent,
  DialogTitle,
  FormControlLabel,
  IconButton,
  List,
  ListItem,
  ListItemIcon,
  ListItemText,
  Menu,
  MenuItem,
  Stack,
  Switch,
  TextField,
  Tooltip,
  Typography,
} from '@mui/material'
import MoreVertIcon from '@mui/icons-material/MoreVert'
import { useQuery } from '../../live/useQuery.ts'
import { AppCatalog, bundlesFirst, type AppStanding, type TenantApp } from '../../services/AppCatalog.ts'
import type { TenantSummary } from '../../services/Tenants.ts'
import { useSession } from '../../session/session.ts'
import UpdateDialog from './UpdateDialog.tsx'
import { StoppedButton } from './SubscribeAgain.tsx'
import { TrialNotice } from './TrialNotice.tsx'
import YourSubscription from './YourSubscription.tsx'
import PeopleDialog from './PeopleDialog.tsx'
import { EveryDialog, EveryStatus } from './EveryStatus.tsx'
import { installable, upgradable, type EveryKind } from './everyApp.ts'
import { everyRuns } from './everyRuns.ts'
import { goesLine, paidLine, seatsLine, stoppedLine } from './subscriptionText.ts'
import { useViewerZone } from '../../time/zone.ts'
import { useCan } from '../../session/permissions.ts'
import { iconComponent } from '../../ui/renderers/mui/iconMap.ts'
import ListSearchBox from '../../search/ListSearchBox.tsx'
import { useListSearch } from '../../search/useListSearch.ts'

type Action = { app: TenantApp; kind: 'install' | 'uninstall' }
type Updating = { app: TenantApp; reset: boolean }
type Filter = 'all' | 'installed' | 'update' | 'available' | 'included'

const filters: Record<Filter, { label: string; has: (a: TenantApp) => boolean }> = {
  all: { label: 'All applications', has: (a) => !a.included },
  installed: { label: 'Installed', has: (a) => a.state === 'installed' && !a.included },
  // one included with others too, when it has an update of its own
  update: { label: 'Update available', has: (a) => a.update },
  available: { label: 'Not installed', has: (a) => a.state !== 'installed' },
  included: { label: 'Included with others', has: (a) => a.included },
}

// What an action does, confirmed before it runs
function ActionDialog({ action, tenant, onClose, onRun }: { action: Action; tenant: TenantSummary; onClose: () => void; onRun: (withApps: boolean) => void }) {
  const [withApps, setWithApps] = useState(false)
  const { app, kind } = action
  const bundle = app.contains.length > 0
  const verb = { install: 'Install', uninstall: 'Uninstall' }[kind]
  return (
    <Dialog open onClose={onClose}>
      <DialogTitle>
        {verb} {app.name} {kind === 'uninstall' ? 'from' : 'in'} {tenant.name}?
      </DialogTitle>
      <DialogContent>
        <Stack spacing={1}>
          {kind === 'install' && bundle && <Typography variant="body2">A bundle of applications: {app.contains.join(', ')}. Each gets its own place in the menu; the bundle has none.</Typography>}
          {kind === 'install' && app.installs.length > 0 && <Typography variant="body2">Also installs what it needs: {app.installs.join(', ')}.</Typography>}
          {kind === 'install' && <Typography variant="body2">You get its administrator role, if you are a member here. Give others theirs in Roles.</Typography>}
          {kind === 'uninstall' && (
            <Typography variant="body2">
              {app.contains.length > 0
                ? 'Its applications stay installed unless you choose to remove them too. Their records are kept either way.'
                : 'Its records are kept, and installing it again brings them back.'}
            </Typography>
          )}
          {kind === 'uninstall' && app.grants > 0 && (
            <Alert severity="warning">
              {app.grants === 1 ? '1 role given to a person or agent is' : `${app.grants} roles given to people and agents are`} removed, and must be given again after a reinstall.
            </Alert>
          )}
          {kind === 'uninstall' && bundle && (
            <FormControlLabel
              control={<Checkbox checked={withApps} onChange={(e) => setWithApps(e.target.checked)} />}
              label={`Also uninstall its applications that nothing else needs: ${app.contains.join(', ')}`}
            />
          )}
        </Stack>
      </DialogContent>
      <DialogActions>
        <Button onClick={onClose}>Cancel</Button>
        <Button variant="contained" color={kind === 'uninstall' ? 'error' : 'primary'} onClick={() => onRun(withApps)}>
          {verb}
        </Button>
      </DialogActions>
    </Dialog>
  )
}

function status(a: TenantApp, zone?: string, left = false): string[] {
  const out: string[] = []
  if (left) return ['Not in what this workspace subscribes to now: it can be read and exported, not changed']
  if (a.paid && !a.byHand) out.push(paidLine(a.paid, zone))
  else if (a.state === 'installed' && !a.included && !a.offered && !a.neededBy.length) out.push('No longer offered')
  if (a.offeredWith && (a.byHand || !a.paid)) out.push(`Offered with ${a.offeredWith}`)
  if (a.personal && !a.byHand && !a.paid) out.push('Included in the Personal plan')
  if (a.seats && a.state === 'installed') out.push(seatsLine(a.seats))
  if (a.contains.length) out.push(`Contains ${a.contains.join(', ')}`)
  if (a.neededBy.length) out.push(`Needed by ${a.neededBy.join(', ')}`)
  return out
}

// A tenant's applications (forge 88b): what is installed, what it may
// install, and, for who offers applications, what is offered to it. The
// list is live, so another administrator's change shows at once.
function ApplicationsTab({ tenant }: { tenant: TenantSummary }) {
  const can = useCan()
  const mayOffer = can('appCatalog.offer', 'app')
  const { data, error, loading } = useQuery<{ apps: TenantApp[] }>('apps.tenant', { tenant: tenant.id })
  // Its own tenant's subscriptions that are not paid (forge 88j-3)
  const own = tenant.id === (useSession().account?.tenantId ?? '1')
  const { data: standing } = useQuery<AppStanding>(own ? 'apps.standing' : undefined, {})
  const zone = useViewerZone()
  const [filter, setFilter] = useState<Filter>('all')
  const [action, setAction] = useState<Action>()
  const [updating, setUpdating] = useState<Updating>()
  const [more, setMore] = useState<{ app: TenantApp; at: HTMLElement }>()
  const [people, setPeople] = useState<string>() // the app whose people are chosen
  const [every, setEvery] = useState<EveryKind>()
  const [working, setBusy] = useState<string>()
  const [failed, setFailed] = useState<string>()

  const run = async (app: string, op: () => Promise<unknown>) => {
    setBusy(app)
    setFailed(undefined)
    try {
      await op()
    } catch (err) {
      setFailed((err as Error).message)
    } finally {
      setBusy(undefined)
    }
  }
  const all = { install: installable(data?.apps ?? []), upgrade: upgradable(data?.apps ?? []) }
  const running = everyRuns.use(tenant.id)
  // Another change waits until everything is done
  const busy = working ?? (running?.now && 'every')
  const latest = useRef(data?.apps)
  useEffect(() => {
    latest.current = data?.apps
  }, [data])
  const chosen = data?.apps.find((a) => a.app === people)
  const { shown: apps, searching, box } = useListSearch((data?.apps ?? []).filter(filters[filter].has).sort(bundlesFirst), (a) => ({ id: a.app, title: a.name, keywords: a.app, text: `${a.description} ${a.contains.join(' ')}` }))

  return (
    <Stack spacing={1} sx={{ minWidth: 0 }}>
      <Stack direction="row" spacing={1} useFlexGap sx={{ flexWrap: 'wrap', alignItems: 'center' }}>
        <ListSearchBox {...box} label="Search applications" sx={{ flex: '1 1 220px' }} />
        <TextField select size="small" label="Show" value={filter} onChange={(e) => setFilter(e.target.value as Filter)} sx={{ width: 200 }}>
          {(Object.keys(filters) as Filter[]).map((f) => (
            <MenuItem key={f} value={f}>
              {filters[f].label}
            </MenuItem>
          ))}
        </TextField>
        <Button disabled={!!busy || !all.install.length} onClick={() => setEvery('install')}>
          Install all
        </Button>
        <Button disabled={!!busy || !all.upgrade.length} onClick={() => setEvery('upgrade')}>
          Upgrade all
        </Button>
      </Stack>
      {running && <EveryStatus run={running} onStop={() => everyRuns.stop(tenant.id)} onClose={() => everyRuns.dismiss(tenant.id)} />}
      {(failed || error) && (
        <Alert severity="error" onClose={failed ? () => setFailed(undefined) : undefined}>
          {failed ?? error?.message}
        </Alert>
      )}
      {standing?.trial && <TrialNotice trial={standing.trial} tenant={tenant.id} mayPay={standing.mayPay} bundle={standing.has.find((x) => x.trial && x.bundle)} />}
      {standing && <YourSubscription standing={standing} tenant={tenant.id} />}
      {standing?.stopped.map((x) => (
        <Alert key={x.subscription} severity={x.paid.standing === 'stopped' ? 'error' : 'warning'} action={standing.mayPay && <StoppedButton tenant={tenant.id} stopped={x} onError={setFailed} />}>
          {stoppedLine(x.paid, zone, x.ended)}
          {x.paid.trial && goesLine(standing.goes)}
        </Alert>
      ))}
      {loading && <CircularProgress size={24} aria-label="Loading" />}
      <List disablePadding aria-label={`Applications of ${tenant.name}`}>
        {apps.map((a) => (
          <ListItem key={a.app} divider disableGutters alignItems="flex-start" sx={{ gap: 1, flexWrap: { xs: 'wrap', sm: 'nowrap' } }}>
            <ListItemIcon sx={{ minWidth: 32, mt: 1 }}>{createElement(iconComponent(a.icon))}</ListItemIcon>
            <ListItemText
              sx={{ minWidth: { xs: 'calc(100% - 40px)', sm: 0 } }}
              primary={
                <Stack direction="row" spacing={1} sx={{ alignItems: 'center', flexWrap: 'wrap' }}>
                  <span>{a.name}</span>
                  {a.state === 'installed' && <Chip size="small" color="success" variant="outlined" label={a.included ? 'Included' : 'Installed'} />}
                  {a.kind === 'bundle' && <Chip size="small" variant="outlined" label="Bundle" />}
                  {a.kind === 'demo' && <Chip size="small" variant="outlined" label="Demo" />}
                  {a.kind === 'tenant' && <Chip size="small" variant="outlined" label="Made here" />}
                </Stack>
              }
              secondary={
                <>
                  <Box component="span" sx={{ display: '-webkit-box', WebkitLineClamp: 2, WebkitBoxOrient: 'vertical', overflow: 'hidden' }}>
                    {a.description}
                  </Box>
                  {status(a, zone, standing?.left.includes(a.app)).map((line) => (
                    <Box key={line} component="span" sx={{ display: 'block' }}>
                      {line}
                    </Box>
                  ))}
                </>
              }
            />
            <Stack direction="row" spacing={1} sx={{ alignItems: 'center', flexShrink: 0, mt: 0.5, ml: 'auto' }}>
              {mayOffer && !a.included && a.kind !== 'tenant' && (
                <Tooltip title={a.offeredAll ? 'Offered to all tenants: change it in Application catalog' : a.byHand && a.offeredWith ? `Offered with ${a.offeredWith}` : a.paid ? 'Whether this tenant may use it whatever it pays for' : 'Whether this tenant may install it'}>
                  <FormControlLabel
                    control={
                      <Switch
                        size="small"
                        checked={a.byHand}
                        disabled={a.offeredAll || (a.byHand && !!a.offeredWith) || busy === a.app}
                        onChange={(e) => void run(a.app, () => AppCatalog.offerTenant(a.app, tenant.id, e.target.checked))}
                      />
                    }
                    label="Offered"
                  />
                </Tooltip>
              )}
              {busy === a.app && <CircularProgress size={20} aria-label={`Changing ${a.name}`} />}
              {a.seats && a.state === 'installed' && (
                <Button size="small" onClick={() => setPeople(a.app)}>
                  People…
                </Button>
              )}
              {a.update && (
                <Button size="small" disabled={!!busy} onClick={() => setUpdating({ app: a, reset: false })}>
                  Update
                </Button>
              )}
              {!a.included && a.state === 'installed' && (
                <Tooltip title={a.neededBy.length ? `Uninstall ${a.neededBy.join(', ')} first` : ''}>
                  <span>
                    <Button size="small" color="error" disabled={!!busy || a.neededBy.length > 0} onClick={() => setAction({ app: a, kind: 'uninstall' })}>
                      Uninstall
                    </Button>
                  </span>
                </Tooltip>
              )}
              {a.state !== 'installed' && (
                <Tooltip title={a.state !== 'notOffered' ? '' : a.paid ? `Its ${a.paid.with} subscription is not paid` : 'Offer it to this tenant first'}>
                  <span>
                    <Button size="small" variant="contained" disabled={!!busy || a.state === 'notOffered'} onClick={() => setAction({ app: a, kind: 'install' })}>
                      Install
                    </Button>
                  </span>
                </Tooltip>
              )}
              {a.state === 'installed' && a.kind !== 'tenant' && a.kind !== 'bundle' && (
                <IconButton size="small" aria-label={`More for ${a.name}`} disabled={!!busy} onClick={(e) => setMore({ app: a, at: e.currentTarget })}>
                  <MoreVertIcon fontSize="small" />
                </IconButton>
              )}
            </Stack>
          </ListItem>
        ))}
      </List>
      {data && apps.length === 0 && !searching && (
        <Typography variant="body2" color="text.secondary">
          {filter === 'update' ? 'Every application is up to date.' : filter !== 'all' ? 'No application matches.' : 'No applications are offered to this tenant yet. A Super Administrator offers them.'}
        </Typography>
      )}
      <Menu open={!!more} anchorEl={more?.at} onClose={() => setMore(undefined)}>
        <MenuItem
          onClick={() => {
            if (more) setUpdating({ app: more.app, reset: true })
            setMore(undefined)
          }}
        >
          Reset to Axiom's version…
        </MenuItem>
      </Menu>
      {updating && (
        <UpdateDialog
          app={updating.app}
          tenant={tenant}
          reset={updating.reset}
          onClose={() => setUpdating(undefined)}
          onRun={(picks) => {
            const { app, reset } = updating
            setUpdating(undefined)
            void run(app.app, () => AppCatalog.update(app.app, tenant.id, reset ? { reset } : { picks }))
          }}
        />
      )}
      {every && (
        <EveryDialog
          kind={every}
          apps={all[every]}
          tenant={tenant}
          onClose={() => setEvery(undefined)}
          onRun={() => {
            setEvery(undefined)
            everyRuns.start(every, tenant.id, all[every], (app) => latest.current?.find((a) => a.app === app)?.update ?? true)
          }}
        />
      )}
      {chosen?.seats && <PeopleDialog app={chosen} seats={chosen.seats} tenant={tenant} onClose={() => setPeople(undefined)} />}
      {action && (
        <ActionDialog
          action={action}
          tenant={tenant}
          onClose={() => setAction(undefined)}
          onRun={(withApps) => {
            const { app, kind } = action
            setAction(undefined)
            void run(app.app, () => (kind === 'uninstall' ? AppCatalog.uninstall(app.app, tenant.id, withApps) : AppCatalog.install(app.app, tenant.id)))
          }}
        />
      )}
    </Stack>
  )
}

export default ApplicationsTab
