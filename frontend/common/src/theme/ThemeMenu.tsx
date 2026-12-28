// Theme ▸ in the account menu: the app's themes a click away for the
// workspace this tab shows (forge 82j), and More… for
// tabs, canvases and the team's in Settings.

import { useState } from 'react'
import { Box, Divider, ListItemIcon, ListItemText, ListSubheader, Menu, MenuItem, Typography } from '@mui/material'
import CheckIcon from '@mui/icons-material/Check'
import ChevronRightIcon from '@mui/icons-material/ChevronRight'
import PaletteOutlinedIcon from '@mui/icons-material/PaletteOutlined'
import { SettingsObject } from '../editors/settings/SettingsObject.ts'
import { log } from '../logging/index.ts'
import type { EditorRegistry } from '../pages/workbench/EditorRegistry.ts'
import { configuration } from '../settings/points.ts'
import { useContributions } from '../workbench/extensions/index.ts'
import { useWorkspace } from '../workspace/workspaceStore.ts'
import { useDrawnThemes } from './context.ts'
import { appThemes } from './points.ts'
import { systemTheme } from './resolve.ts'
import { chooseThemes, themeSection } from './setting.ts'
import { useThemeState } from './themeStore.ts'
import type { ThemeTokens } from './tokens.ts'

export function useThemeMenu(registry: EditorRegistry, closeAll: () => void) {
  const themes = useContributions(appThemes)
  const section = useContributions(configuration).find((s) => s.id === themeSection)
  const { choice } = useThemeState()
  const drawn = useDrawnThemes()
  const { current } = useWorkspace()
  const [anchor, setAnchor] = useState<HTMLElement | null>(null)

  // Left open, so a person can look at one and then another
  const choose = (app: string) => {
    chooseThemes({ app }).catch((err: Error) => log.In('theme').fromError(err).warn('the theme was not saved'))
  }
  if (!drawn) return { item: undefined, menu: undefined } // an app without themes

  const system = choice.app === systemTheme
  const item = (
    <MenuItem key="theme" aria-haspopup="menu" aria-expanded={!!anchor} data-guide="theme-menu" onClick={(e) => setAnchor(e.currentTarget)}>
      <ListItemIcon><PaletteOutlinedIcon fontSize="small" /></ListItemIcon>
      <ListItemText>Theme</ListItemText>
      <Typography variant="body2" sx={{ color: 'text.secondary', ml: 2 }}>{system ? 'System' : drawn.app.title}</Typography>
      <ChevronRightIcon fontSize="small" sx={{ color: 'text.secondary', mr: -0.5 }} />
    </MenuItem>
  )
  const option = (id: string, title: string, chosen: boolean, tokens?: ThemeTokens) => (
    <MenuItem key={id} role="menuitemradio" aria-checked={chosen} selected={chosen} onClick={() => choose(id)}>
      <ListItemIcon>{tokens ? <Swatch tokens={tokens} /> : <PaletteOutlinedIcon fontSize="small" />}</ListItemIcon>
      <ListItemText>{title}</ListItemText>
      {chosen && <CheckIcon fontSize="small" sx={{ ml: 2 }} />}
    </MenuItem>
  )
  const menu = (
    <Menu
      anchorEl={anchor}
      open={!!anchor}
      onClose={() => setAnchor(null)}
      anchorOrigin={{ vertical: 'bottom', horizontal: 'right' }}
      transformOrigin={{ vertical: 'bottom', horizontal: 'left' }}
      slotProps={{ list: { 'aria-label': 'Theme' } }}
    >
      {current && <ListSubheader disableSticky sx={{ lineHeight: 2.5, bgcolor: 'transparent' }}>For the workspace {current.name}</ListSubheader>}
      {option(systemTheme, 'System', system)}
      {themes.map((t) => option(t.id, t.title, choice.app === t.id, t.tokens))}
      <Divider />
      <MenuItem
        disabled={!section}
        onClick={() => {
          setAnchor(null)
          closeAll()
          if (section) registry.edit(new SettingsObject(section, 'user'))
        }}
      >
        <ListItemText inset>More…</ListItemText>
      </MenuItem>
    </Menu>
  )
  return { item, menu }
}

function Swatch({ tokens }: { tokens: ThemeTokens }) {
  return (
    <Box sx={{ width: 20, height: 20, borderRadius: '50%', border: 1, borderColor: 'divider', background: `linear-gradient(135deg, ${tokens.background} 50%, ${tokens.button ?? tokens.accent} 50%)` }} />
  )
}
