import { useEffect, useRef, useState, type KeyboardEvent, type MouseEvent } from 'react'
import {
  Box, Button, Dialog, DialogActions, DialogContent, DialogContentText, DialogTitle, Divider,
  ListItemIcon, ListItemText, ListSubheader, Menu, MenuItem, TextField,
} from '@mui/material'
import AddIcon from '@mui/icons-material/Add'
import ArrowDownwardIcon from '@mui/icons-material/ArrowDownward'
import ArrowUpwardIcon from '@mui/icons-material/ArrowUpward'
import BusinessIcon from '@mui/icons-material/Business'
import CheckIcon from '@mui/icons-material/Check'
import ChevronRightIcon from '@mui/icons-material/ChevronRight'
import ContentCopyIcon from '@mui/icons-material/ContentCopy'
import DeleteIcon from '@mui/icons-material/Delete'
import EditIcon from '@mui/icons-material/Edit'
import HomeIcon from '@mui/icons-material/HomeOutlined'
import SyncIcon from '@mui/icons-material/Sync'
import SyncDisabledIcon from '@mui/icons-material/SyncDisabled'
import { useQuery } from '../live/index.ts'
import { log } from '../logging/Logger.ts'
import { PersonalMark } from '../session/PersonalMark.tsx'
import { useSession } from '../session/session.ts'
import { useFormFactor } from '../ui/formFactor.ts'
import { MenuButton } from '../workbench/MenuButton.tsx'
import CascadeMenu from './CascadeMenu.tsx'
import { nameProblem, type Workspace } from './current.ts'
import { tenantRows, type Choice, type Everywhere, type TenantRow } from './everywhere.ts'
import { useWorkspace, workspaces } from './workspaceStore.ts'
import { useWorkspaceWindows, workspaceWindows } from './windows.ts'

const menuLog = log.In('workspace').Tags('menu')

// The letters shown for a workspace on its button
export function workspaceInitials(name: string): string {
  const words = name.trim().split(/\s+/).filter((w) => /[\p{L}\p{N}]/u.test(w))
  const letter = (w?: string) => [...(w ?? '')].find((c) => /[\p{L}\p{N}]/u.test(c)) ?? ''
  return (letter(words[0]) + (words.length > 1 ? letter(words[words.length - 1]) : '')).toUpperCase() || '?'
}

function messageOf(err: unknown): string {
  return err instanceof Error ? err.message : String(err)
}

// Asks for a workspace's name, checked as the server checks it
function NameDialog({ title, action, initial, list, self, onClose, onSave }: {
  title: string
  action: string
  initial: string
  list: readonly Workspace[]
  self?: string
  onClose: () => void
  onSave: (name: string) => Promise<void>
}) {
  const [name, setName] = useState(initial)
  const [error, setError] = useState<string>()
  const [busy, setBusy] = useState(false)
  const problem = nameProblem(name, list, self)
  const save = async () => {
    if (problem || busy) return
    setBusy(true)
    try {
      await onSave(name)
      onClose()
    } catch (err) {
      setError(messageOf(err))
      setBusy(false)
    }
  }
  return (
    <Dialog open onClose={onClose} maxWidth="xs" fullWidth>
      <DialogTitle>{title}</DialogTitle>
      <DialogContent>
        <TextField
          autoFocus fullWidth margin="dense" label="Name" value={name}
          onChange={(e) => { setName(e.target.value); setError(undefined) }}
          onKeyDown={(e) => e.key === 'Enter' && void save()}
          error={!!error || (!!problem && name !== initial)}
          helperText={error ?? (name !== initial ? problem : undefined) ?? ' '}
          slotProps={{ htmlInput: { 'aria-label': 'Workspace name' } }}
        />
      </DialogContent>
      <DialogActions>
        <Button onClick={onClose}>Cancel</Button>
        <Button onClick={() => void save()} disabled={!!problem || busy}>{action}</Button>
      </DialogActions>
    </Dialog>
  )
}

type Asking = { kind: 'new' } | { kind: 'rename'; workspace: Workspace } | { kind: 'delete'; workspace: Workspace }

// How long the pointer rests on an item before its menu opens or another's
// closes, so that crossing the items between does neither
const rest = 150

// Where the person is, on the button: <tenant>/<workspace>. A long tenant
// name is cut before the workspace's.
function Place({ tenant, workspace, personal }: { tenant: string; workspace: string; personal?: boolean }) {
  return (
    <Box component="span" sx={{ display: 'flex', minWidth: 0, alignItems: 'center' }}>
      {personal && <HomeIcon sx={{ fontSize: 16, mr: 0.5, flexShrink: 0, color: 'text.secondary' }} />}
      <Box component="span" sx={{ overflow: 'hidden', textOverflow: 'ellipsis', minWidth: '3ch' }}>{tenant}</Box>
      <Box component="span" sx={{ overflow: 'hidden', textOverflow: 'ellipsis', flexShrink: 0, maxWidth: '65%' }}>/{workspace}</Box>
    </Box>
  )
}

// The button in the main menu that says where the person is, above the
// account button: <tenant>/<workspace> (forge 89j; the workspace alone
// without accounts). Its menu switches, makes, renames, duplicates, moves
// and deletes this tenant's workspaces, and Switch Tenant… pulls out the
// person's tenants, each pulling out their workspaces there.
function WorkspaceMenu({ collapsed }: { collapsed?: boolean }) {
  const { workspaces: list, current } = useWorkspace()
  const windows = useWorkspaceWindows()
  const unsaved = windows.mode === 'unsaved' && windows.workspace === current?.id
  const [anchor, setAnchor] = useState<HTMLElement | null>(null)
  const [asking, setAsking] = useState<Asking>()
  const [error, setError] = useState<string>()
  const account = useSession().account
  const phone = useFormFactor() === 'phone'
  const everywhere = useQuery<Everywhere>(anchor && account ? 'workspace.everywhere' : undefined)
  const rows = tenantRows(account, list, everywhere.data, !!everywhere.error)
  // The menus pulled out: the tenants, and one tenant's workspaces
  const [tenantsAt, setTenantsAt] = useState<HTMLElement | null>(null)
  const [into, setInto] = useState<{ id: string; at: HTMLElement }>()
  const inside = into && rows.find((t) => t.id === into.id)
  const resting = useRef<ReturnType<typeof setTimeout>>(undefined)
  const stay = () => clearTimeout(resting.current)
  const afterRest = (fn: () => void) => {
    stay()
    if (!phone) resting.current = setTimeout(fn, rest)
  }
  useEffect(() => stay, [])
  const showTenants = (at: HTMLElement | null) => {
    stay()
    setInto(undefined)
    setTenantsAt(at)
  }
  const showInto = (next?: { id: string; at: HTMLElement }) => {
    stay()
    setInto(next)
  }
  const close = () => {
    showTenants(null)
    setAnchor(null)
  }
  const index = current ? list.findIndex((w) => w.id === current.id) : -1
  const run = (what: string, fn: () => Promise<unknown>) => {
    close()
    fn().catch((err) => {
      menuLog.fromError(err).warn('cannot %s', what)
      setError(messageOf(err))
    })
  }

  const switchTo = (tenant: TenantRow, workspace: Choice) => {
    if (tenant.current) {
      close()
      workspaces.switchTo(workspace.id)
      return
    }
    run('switch tenants', () => workspaces.switchTenant({ tenant, workspace }))
  }
  // An item that pulls out a menu: by a click, by → or by resting on it
  const pulls = (open: (at: HTMLElement) => void) => ({
    'data-pulls': true,
    'aria-haspopup': 'menu' as const,
    onClick: (e: MouseEvent<HTMLElement>) => open(e.currentTarget),
    onKeyDown: (e: KeyboardEvent<HTMLElement>) => {
      if (e.key !== 'ArrowRight') return
      e.preventDefault()
      open(e.currentTarget)
    },
    onMouseEnter: (e: MouseEvent<HTMLElement>) => {
      const at = e.currentTarget
      afterRest(() => open(at))
    },
  })

  const here = account?.tenants.find((t) => t.id === account.tenantId)
  const tenant = here?.name
  const personal = !!here?.personal // their own rather than a business's (forge 79a-1)
  const note = unsaved ? ' (not saved in this window)' : ''
  const label = `${tenant ? `${tenant}/` : ''}${current?.name ?? '…'}`
  const title = current ? `Workspace: ${current.name}${tenant ? ` · ${tenant}` : ''}${personal ? ' (personal)' : ''}${note}` : 'Workspaces'
  return (
    <>
      <MenuButton guide="workspace-menu" name={title} label={label} text={tenant ? <Place tenant={tenant} personal={personal} workspace={current?.name ?? '…'} /> : undefined} tooltip={`${label}${personal ? ' · Personal' : ''}${note}`} popup="menu" collapsed={collapsed} onClick={(e) => setAnchor(e.currentTarget)}>
        <Box
          sx={{
            width: 26, height: 26, borderRadius: 1, border: 1, borderColor: 'primary.main', color: 'text.primary',
            display: 'flex', alignItems: 'center', justifyContent: 'center', fontSize: 11, fontWeight: 600, letterSpacing: 0.3,
          }}
        >
          {current ? workspaceInitials(current.name) : '…'}
        </Box>
        {unsaved && (
          <Box sx={{ position: 'absolute', right: -3, top: -3, width: 8, height: 8, borderRadius: '50%', bgcolor: windows.changedElsewhere ? 'warning.main' : 'text.secondary' }} />
        )}
      </MenuButton>
      <Menu
        anchorEl={anchor} open={!!anchor && !(phone && tenantsAt)} onClose={close}
        anchorOrigin={{ vertical: 'top', horizontal: 'right' }} transformOrigin={{ vertical: 'bottom', horizontal: 'left' }}
        slotProps={{
          list: { 'aria-label': 'Workspaces', dense: !phone },
          paper: {
            sx: { minWidth: 240 },
            // Resting on another item puts the tenants away
            onMouseOver: (e: MouseEvent) => {
              if (tenantsAt && !(e.target as HTMLElement).closest('[data-pulls]')) afterRest(() => showTenants(null))
            },
          },
        }}
      >
        <ListSubheader sx={{ lineHeight: 2.5, backgroundImage: 'var(--Paper-overlay)' }}>{tenant ? `Workspaces in ${tenant}` : 'Workspaces'} {personal && <PersonalMark />}</ListSubheader>
        {list.map((w) => (
          <MenuItem key={w.id} selected={w.id === current?.id} onClick={() => { close(); workspaces.switchTo(w.id) }}>
            <ListItemIcon>{w.id === current?.id && <CheckIcon fontSize="small" />}</ListItemIcon>
            <ListItemText
              secondary={w.id === current?.id && unsaved ? (windows.changedElsewhere ? 'Not saved here · changed in another window' : 'Not saved in this window') : undefined}
            >
              {w.name}
            </ListItemText>
          </MenuItem>
        ))}
        {unsaved && (
          <MenuItem onClick={() => { close(); workspaceWindows.choose('follow') }}>
            <ListItemIcon><SyncIcon fontSize="small" /></ListItemIcon>
            <ListItemText secondary="Take the saved layout and keep it in step">Live follow</ListItemText>
          </MenuItem>
        )}
        {!unsaved && windows.workspace === current?.id && windows.others > 0 && (
          <MenuItem onClick={() => { close(); workspaceWindows.choose('unsaved') }}>
            <ListItemIcon><SyncDisabledIcon fontSize="small" /></ListItemIcon>
            <ListItemText secondary={`Open in ${windows.others === 1 ? 'another window' : `${windows.others} other windows`}`}>Don't save this window</ListItemText>
          </MenuItem>
        )}
        {rows.length > 1 && [
          <Divider key="tenants-line" />,
          <MenuItem key="tenants" data-guide="switch-tenant" aria-expanded={!!tenantsAt} selected={!!tenantsAt} {...pulls(showTenants)}>
            <ListItemIcon><BusinessIcon fontSize="small" /></ListItemIcon>
            <ListItemText>Switch Tenant…</ListItemText>
            <ChevronRightIcon fontSize="small" sx={{ color: 'text.secondary', ml: 1 }} />
          </MenuItem>,
        ]}
        <Divider />
        <MenuItem onClick={() => { close(); setAsking({ kind: 'new' }) }}>
          <ListItemIcon><AddIcon fontSize="small" /></ListItemIcon>
          <ListItemText>New workspace…</ListItemText>
        </MenuItem>
        {current && [
          <MenuItem key="rename" onClick={() => { close(); setAsking({ kind: 'rename', workspace: current }) }}>
            <ListItemIcon><EditIcon fontSize="small" /></ListItemIcon>
            <ListItemText>Rename…</ListItemText>
          </MenuItem>,
          <MenuItem key="duplicate" onClick={() => run('duplicate', () => workspaces.duplicate(current.id))}>
            <ListItemIcon><ContentCopyIcon fontSize="small" /></ListItemIcon>
            <ListItemText>Duplicate</ListItemText>
          </MenuItem>,
          index > 0 && (
            <MenuItem key="up" onClick={() => run('move', () => workspaces.move(current.id, index - 1))}>
              <ListItemIcon><ArrowUpwardIcon fontSize="small" /></ListItemIcon>
              <ListItemText>Move up</ListItemText>
            </MenuItem>
          ),
          index >= 0 && index < list.length - 1 && (
            <MenuItem key="down" onClick={() => run('move', () => workspaces.move(current.id, index + 1))}>
              <ListItemIcon><ArrowDownwardIcon fontSize="small" /></ListItemIcon>
              <ListItemText>Move down</ListItemText>
            </MenuItem>
          ),
          !current.isDefault && (
            <MenuItem key="delete" onClick={() => { close(); setAsking({ kind: 'delete', workspace: current }) }}>
              <ListItemIcon><DeleteIcon fontSize="small" /></ListItemIcon>
              <ListItemText>Delete…</ListItemText>
            </MenuItem>
          ),
        ]}
      </Menu>
      {anchor && tenantsAt && !(phone && inside) && (
        <CascadeMenu
          title="Tenants" anchor={phone ? anchor : tenantsAt} items={rows} phone={phone} onBack={() => showTenants(null)} onEnter={stay}
          row={(t) => (
            <MenuItem key={t.id} data-row selected={into ? into.id === t.id : t.current} aria-expanded={into?.id === t.id} {...pulls((at) => showInto({ id: t.id, at }))}>
              <ListItemIcon>{t.current && <CheckIcon fontSize="small" />}</ListItemIcon>
              <ListItemText slotProps={{ primary: { noWrap: true } }}>{t.name}</ListItemText>
              {t.personal && <Box component="span" sx={{ ml: 1.5, display: 'flex' }}><PersonalMark /></Box>}
              <ChevronRightIcon fontSize="small" sx={{ color: 'text.secondary', ml: 1 }} />
            </MenuItem>
          )}
        />
      )}
      {anchor && tenantsAt && into && inside && (
        <CascadeMenu
          key={into.id} title={`Workspaces in ${inside.name}`} anchor={phone ? anchor : into.at} items={inside.workspaces ?? []} loading={!inside.workspaces}
          phone={phone} onBack={() => showInto()} onEnter={stay}
          row={(w) => {
            const shown = inside.current && w.id === current?.id
            return (
              <MenuItem key={w.id} data-row selected={shown} onClick={() => switchTo(inside, w)}>
                <ListItemIcon>{shown && <CheckIcon fontSize="small" />}</ListItemIcon>
                <ListItemText slotProps={{ primary: { noWrap: true } }}>{w.name}</ListItemText>
              </MenuItem>
            )
          }}
        />
      )}

      {asking?.kind === 'new' && (
        <NameDialog
          title="New workspace" action="Create" initial="" list={list} onClose={() => setAsking(undefined)}
          onSave={async (name) => { await workspaces.createAndSwitch(name) }}
        />
      )}
      {asking?.kind === 'rename' && (
        <NameDialog
          title="Rename workspace" action="Rename" initial={asking.workspace.name} list={list} self={asking.workspace.id}
          onClose={() => setAsking(undefined)} onSave={(name) => workspaces.rename(asking.workspace.id, name)}
        />
      )}
      {asking?.kind === 'delete' && (
        <Dialog open onClose={() => setAsking(undefined)} maxWidth="xs">
          <DialogTitle>Delete {asking.workspace.name}?</DialogTitle>
          <DialogContent>
            <DialogContentText>Its chats move to {list.find((w) => w.isDefault)?.name ?? 'Default'}; nothing is lost.</DialogContentText>
          </DialogContent>
          <DialogActions>
            <Button onClick={() => setAsking(undefined)}>Cancel</Button>
            <Button color="error" onClick={() => { const w = asking.workspace; setAsking(undefined); run('delete', () => workspaces.remove(w.id)) }}>
              Delete
            </Button>
          </DialogActions>
        </Dialog>
      )}
      {error && (
        <Dialog open onClose={() => setError(undefined)} maxWidth="xs">
          <DialogTitle>That did not work</DialogTitle>
          <DialogContent><DialogContentText>{error}</DialogContentText></DialogContent>
          <DialogActions><Button onClick={() => setError(undefined)}>OK</Button></DialogActions>
        </Dialog>
      )}
    </>
  )
}

export default WorkspaceMenu
