import { useState } from 'react'
import { Box, IconButton, InputBase, ListItemIcon, ListItemText, Menu, MenuItem, Stack, Typography } from '@mui/material'
import FitScreenIcon from '@mui/icons-material/FitScreen'
import MoreVertIcon from '@mui/icons-material/MoreVert'
import SearchIcon from '@mui/icons-material/Search'
import TocIcon from '@mui/icons-material/Toc'
import ZoomInIcon from '@mui/icons-material/ZoomIn'
import ZoomOutIcon from '@mui/icons-material/ZoomOut'
import ToolbarAction from '../../components/folders/ToolbarAction.tsx'
import { PresenceAvatars, type PresentUser } from '../../live/index.ts'
import { TOUCH } from '../../ui/compact.ts'
import { nextZoom } from './layout.ts'
import type { ToolbarItem } from './view.ts'

// The page being read, typed over to go to another
function PageBox({ page, pages, onPage }: { page: number; pages: number; onPage: (page: number) => void }) {
  const [typed, setTyped] = useState<string>()
  const go = () => {
    const n = Number(typed)
    if (typed && Number.isInteger(n)) onPage(Math.min(Math.max(n, 1), pages))
    setTyped(undefined)
  }
  return (
    <Stack direction="row" spacing={0.75} sx={{ alignItems: 'center', px: 0.5 }}>
      <InputBase
        value={typed ?? String(page)}
        onFocus={(e) => e.target.select()}
        onChange={(e) => setTyped(e.target.value.replace(/\D/g, ''))}
        onBlur={go}
        onKeyDown={(e) => {
          if (e.key === 'Enter') go()
          else if (e.key === 'Escape') setTyped(undefined)
        }}
        inputProps={{ 'aria-label': 'Page', inputMode: 'numeric', style: { textAlign: 'right', width: `${Math.max(2, String(pages).length)}ch`, padding: '2px 6px' } }}
        sx={{ fontSize: 14, border: 1, borderColor: 'divider', borderRadius: 1 }}
      />
      <Typography variant="body2" color="text.secondary" sx={{ whiteSpace: 'nowrap' }}>of {pages}</Typography>
    </Stack>
  )
}

export interface Paging {
  page: number
  pages: number
  zoom: number
  onPage: (page: number) => void
  onZoom: (zoom: number) => void
}

// What can be done with a file: in a row, or behind ⋮ on a phone
function FileToolbar({ phone, paging, others, onContents, onFind, items }: {
  phone: boolean
  paging?: Paging // of a PDF
  others: PresentUser[]
  onContents?: () => void // when the file has a list of them
  onFind: () => void
  items: readonly ToolbarItem[]
}) {
  const [menu, setMenu] = useState<HTMLElement | null>(null)
  const contents: ToolbarItem[] = onContents ? [{ title: 'Contents', icon: <TocIcon fontSize="small" />, does: onContents }] : []
  const zoom = paging?.zoom ?? 1
  const zooms: ToolbarItem[] = paging ? [
    { title: 'Zoom out', icon: <ZoomOutIcon fontSize="small" />, does: () => paging.onZoom(nextZoom(zoom, false)), off: nextZoom(zoom, false) === zoom },
    { title: 'Fit to width', icon: <FitScreenIcon fontSize="small" />, does: () => paging.onZoom(1), off: zoom === 1 },
    { title: 'Zoom in', icon: <ZoomInIcon fontSize="small" />, does: () => paging.onZoom(nextZoom(zoom, true)), off: nextZoom(zoom, true) === zoom },
  ] : []
  const more = [...contents, ...zooms, ...items]
  const button = (a: ToolbarItem) => <ToolbarAction key={a.title} title={a.title} disabled={a.off} onClick={a.does}>{a.icon}</ToolbarAction>
  const size = { width: TOUCH, height: TOUCH }
  return (
    <Stack direction="row" role="toolbar" aria-label="File" sx={{ alignItems: 'center', px: 1, py: phone ? 0 : 0.5, borderBottom: 1, borderColor: 'divider', flexShrink: 0 }}>
      {!phone && contents.map(button)}
      {paging && <PageBox {...paging} />}
      {!phone && zooms.map(button)}
      {!phone && paging && <Typography variant="caption" color="text.secondary" sx={{ minWidth: '4ch' }}>{Math.round(zoom * 100)}%</Typography>}
      <Box sx={{ flex: 1 }} />
      <PresenceAvatars users={others} max={phone ? 2 : 5} />
      {phone ? (
        <>
          <IconButton aria-label="Find" onClick={onFind} sx={size}><SearchIcon fontSize="small" /></IconButton>
          {more.length > 0 && <IconButton aria-label="More" aria-haspopup="menu" onClick={(e) => setMenu(e.currentTarget)} sx={size}><MoreVertIcon fontSize="small" /></IconButton>}
          <Menu open={!!menu} anchorEl={menu} onClose={() => setMenu(null)}>
            {more.map((a) => (
              <MenuItem key={a.title} disabled={a.off} sx={{ minHeight: TOUCH }} onClick={() => { setMenu(null); a.does() }}>
                <ListItemIcon>{a.icon}</ListItemIcon>
                <ListItemText>{a.title}</ListItemText>
              </MenuItem>
            ))}
          </Menu>
        </>
      ) : (
        [{ title: 'Find', icon: <SearchIcon fontSize="small" />, does: onFind }, ...items].map(button)
      )}
    </Stack>
  )
}

export default FileToolbar
