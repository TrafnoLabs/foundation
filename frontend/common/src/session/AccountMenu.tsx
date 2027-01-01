import { useState } from 'react'
import { useNavigate } from 'react-router'
import { Avatar, Badge, ListItemIcon, ListItemText, ListSubheader, Menu, MenuItem } from '@mui/material'
import InfoOutlinedIcon from '@mui/icons-material/InfoOutlined'
import LogoutIcon from '@mui/icons-material/Logout'
import ManageAccountsIcon from '@mui/icons-material/ManageAccounts'
import PersonIcon from '@mui/icons-material/Person'
import AboutDialog from '../about/AboutDialog.tsx'
import { session, useSession } from './session.ts'
import { AccountObject } from '../editors/account/AccountObject.ts'
import type { EditorRegistry } from '../pages/workbench/EditorRegistry.ts'
import { MenuButton } from '../workbench/MenuButton.tsx'
import { useThemeMenu } from '../theme/ThemeMenu.tsx'
import { useStatusMenu } from '../people/StatusMenu.tsx'
import { WithStatus } from '../people/StatusDot.tsx'
import { EntityProfile, useAvailability, useMyProfile, usePeopleSync } from '../people/usePeople.ts'
import { fileUrl } from '../services/Records.ts'

function initials(name: string): string {
  const parts = name.trim().split(/\s+/)
  return ((parts[0]?.[0] ?? '') + (parts.length > 1 ? parts[parts.length - 1][0] : '')).toUpperCase() || '?'
}

// The account button at the bottom of the main menu: who is signed in, the
// account page, the theme, About Axiom… (forge 89m) and signing out. The tenant is chosen with the workspace, in
// the menu above it (forge 89j). In single-user mode it offers setting up
// accounts. With the People app (forge 26l-3a) it shows
// the person's status dot and picture and sets their status.
function AccountMenu({ registry, collapsed }: { registry: EditorRegistry; collapsed?: boolean }) {
  const s = useSession()
  const navigate = useNavigate()
  const [anchor, setAnchor] = useState<HTMLElement | null>(null)
  const [aboutOpen, setAboutOpen] = useState(false)
  const close = () => setAnchor(null)
  const account = s.account
  // Only what the server says is single-user mode is called that
  const nobody = s.status === 'singleUser' ? 'Single-user mode' : 'Account'
  const me = account?.user.id ?? ''
  usePeopleSync()
  const { profile } = useMyProfile()
  const mine = useAvailability(me ? [me] : [])[me]
  const status = useStatusMenu(close)
  const theme = useThemeMenu(registry, close)
  const about = (
    <MenuItem key="about" onClick={() => { close(); setAboutOpen(true) }}>
      <ListItemIcon><InfoOutlinedIcon fontSize="small" /></ListItemIcon>
      <ListItemText>About Axiom…</ListItemText>
    </MenuItem>
  )
  const title = account ? `${account.user.displayName}${mine ? ` · ${mine.label}` : ''}${account.asks ? ' · something waits for your answer' : ''}` : nobody
  const picture = profile?.avatar?.id ? fileUrl(EntityProfile, me, 'avatar', profile.avatar.id) : undefined

  return (
    <>
      <MenuButton guide="account-menu" name={`Account: ${title}`} label={account?.user.displayName ?? nobody} tooltip={title} popup="menu" collapsed={collapsed} onClick={(e) => { setAnchor(e.currentTarget); if (account) void session.look() }}>
        {account ? (
          <Badge variant="dot" color="primary" invisible={!account.asks} overlap="circular" anchorOrigin={{ vertical: 'top', horizontal: 'right' }}>
            <WithStatus state={mine?.state} label={mine?.label}>
              <Avatar src={picture} sx={{ width: 26, height: 26, fontSize: 12 }}>{initials(account.user.displayName)}</Avatar>
            </WithStatus>
          </Badge>
        ) : (
          <PersonIcon />
        )}
      </MenuButton>
      <Menu anchorEl={anchor} open={!!anchor} onClose={close} anchorOrigin={{ vertical: 'top', horizontal: 'right' }} transformOrigin={{ vertical: 'bottom', horizontal: 'left' }}>
        {account ? (
          [
            <ListSubheader key="who" sx={{ lineHeight: 2.5 }}>
              {account.user.displayName} ({account.user.username})
            </ListSubheader>,
            ...status.items,
            <MenuItem key="account" onClick={() => { close(); registry.edit(new AccountObject()) }}>
              <ListItemIcon><ManageAccountsIcon fontSize="small" /></ListItemIcon>
              <ListItemText secondary={account.asks ? (account.asks === 1 ? 'Something waits for your answer' : `${account.asks} things wait for your answer`) : undefined}>Account…</ListItemText>
            </MenuItem>,
            theme.item,
            about,
            <MenuItem key="out" onClick={() => { close(); void session.logout() }}>
              <ListItemIcon><LogoutIcon fontSize="small" /></ListItemIcon>
              <ListItemText>Sign out</ListItemText>
            </MenuItem>,
          ]
        ) : s.status !== 'singleUser' ? (
          [
            theme.item,
            about,
            <MenuItem key="out" onClick={() => { close(); void session.logout() }}>
              <ListItemIcon><LogoutIcon fontSize="small" /></ListItemIcon>
              <ListItemText>Sign out</ListItemText>
            </MenuItem>,
          ]
        ) : (
          [
            <ListSubheader key="who" sx={{ lineHeight: 2.5 }}>
              Single-user mode: no sign-in
            </ListSubheader>,
            theme.item,
            <MenuItem key="setup" onClick={() => { close(); navigate('/setup?next=/workbench') }}>
              <ListItemIcon><ManageAccountsIcon fontSize="small" /></ListItemIcon>
              <ListItemText>Set up accounts…</ListItemText>
            </MenuItem>,
            about,
          ]
        )}
      </Menu>
      {theme.menu}
      {status.dialogs}
      <AboutDialog open={aboutOpen} onClose={() => setAboutOpen(false)} />
    </>
  )
}

export default AccountMenu
