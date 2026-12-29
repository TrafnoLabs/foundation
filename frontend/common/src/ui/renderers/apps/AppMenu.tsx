// app.menu (forge 97c-1): an application's ⋮ menu, in its frame's header.
// Its items are the tab's own, not the app's: Copy to…, for something that
// can go into another tenant of the person's (forge 79c-3), and Change this
// app, for those who may. It shows nothing when there is none.

import { useState } from 'react'
import { IconButton, ListItemIcon, ListItemText, Menu, MenuItem, Tooltip } from '@mui/material'
import MoreVertIcon from '@mui/icons-material/MoreVert'
import ContentCopyIcon from '@mui/icons-material/ContentCopy'
import HistoryIcon from '@mui/icons-material/History'
import TouchAppIcon from '@mui/icons-material/TouchApp'
import { useUiHost } from '../../UiHostContext.ts'

export function AppMenu() {
  const { changing, copy } = useUiHost()
  const [anchor, setAnchor] = useState<HTMLElement | null>(null)
  if (!changing && !copy) return null
  return (
    <>
      <Tooltip title="More">
        <IconButton size="small" aria-label="More" aria-haspopup="menu" data-guide="app-menu" onClick={(e) => setAnchor(e.currentTarget)}>
          <MoreVertIcon fontSize="small" />
        </IconButton>
      </Tooltip>
      <Menu anchorEl={anchor} open={!!anchor} onClose={() => setAnchor(null)}>
        {copy && (
          <MenuItem
            onClick={() => {
              setAnchor(null)
              copy()
            }}
          >
            <ListItemIcon>
              <ContentCopyIcon fontSize="small" />
            </ListItemIcon>
            <ListItemText primary="Copy to…" secondary="Into another tenant of yours" />
          </MenuItem>
        )}
        {changing && <MenuItem
          onClick={() => {
            setAnchor(null)
            changing.set(!changing.on)
          }}
        >
          <ListItemIcon>
            <TouchAppIcon fontSize="small" />
          </ListItemIcon>
          <ListItemText primary="Change this app" secondary="Press a thing to see what it is for" />
        </MenuItem>}
        {changing?.list && (
          <MenuItem
            onClick={() => {
              setAnchor(null)
              changing.list?.()
            }}
          >
            <ListItemIcon>
              <HistoryIcon fontSize="small" />
            </ListItemIcon>
            <ListItemText primary="Your changes" secondary="What was changed here, and by whom" />
          </MenuItem>
        )}
      </Menu>
    </>
  )
}
