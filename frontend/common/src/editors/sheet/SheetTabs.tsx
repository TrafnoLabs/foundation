// The workbook's sheets along the foot, and what the selected cells come to.

import { useEffect, useRef, useState } from 'react'
import { Box, IconButton, InputBase, Menu, MenuItem, Stack, Tooltip, Typography } from '@mui/material'
import AddIcon from '@mui/icons-material/Add'
import MenuIcon from '@mui/icons-material/Menu'
import type { SheetController } from '../../sheets/controller.ts'
import { show } from '../../sheets/format.ts'
import { TOUCH, useCompact } from '../../ui/compact.ts'
import type { PeerPlace } from './paint.ts'
import { useShown } from './useShown.ts'

export function SheetTabs({ c, peers }: { c: SheetController; peers: PeerPlace[] }) {
  useShown(c, () => [c.sheet, c.readOnly, c.w.sheets().map((s) => [s.id, s.name])])
  const compact = useCompact()
  const [menu, setMenu] = useState<{ id: string; x: number; y: number }>()
  const [all, setAll] = useState<HTMLElement>()
  const [naming, setNaming] = useState<{ id: string; name: string }>()
  const sheets = c.w.sheets()
  const active = useRef<HTMLButtonElement>(null)
  useEffect(() => {
    active.current?.scrollIntoView({ block: 'nearest', inline: 'nearest' })
  }, [c.sheet])
  const at = sheets.findIndex((s) => s.id === menu?.id)
  const done = (f: () => void) => () => {
    setMenu(undefined)
    f()
  }
  const named = () => {
    if (naming?.name.trim()) c.w.renameSheet(naming.id, naming.name.trim())
    setNaming(undefined)
  }
  return (
    <Stack direction="row" data-guide="sheet.tabs" sx={{ alignItems: 'stretch', borderTop: 1, borderColor: 'divider', minHeight: compact ? TOUCH : 32, flexShrink: 0 }}>
      {!c.readOnly && (
        <Tooltip title="Add a sheet">
          <IconButton size="small" aria-label="Add a sheet" onMouseDown={(e) => e.preventDefault()} onClick={() => c.open(c.w.addSheet(undefined, sheets.findIndex((s) => s.id === c.sheet) + 1))} sx={{ width: compact ? TOUCH : 32, borderRadius: 0 }}>
            <AddIcon fontSize="small" />
          </IconButton>
        </Tooltip>
      )}
      {sheets.length > 3 && (
        <Tooltip title="All sheets">
          <IconButton size="small" aria-label="All sheets" onClick={(e) => setAll(e.currentTarget)} sx={{ width: compact ? TOUCH : 32, borderRadius: 0 }}><MenuIcon fontSize="small" /></IconButton>
        </Tooltip>
      )}
      <Stack direction="row" role="tablist" aria-label="Sheets" sx={{ flex: 1, minWidth: 0, overflowX: 'auto', scrollbarWidth: 'none' }}>
        {sheets.map((s) => {
          const here = s.id === c.sheet
          const others = peers.filter((p) => p.range.sheet === s.id)
          return naming?.id === s.id ? (
            <InputBase key={s.id} autoFocus value={naming.name} inputProps={{ 'aria-label': 'The sheet’s name', maxLength: 100 }} onFocus={(e) => e.target.select()} onChange={(e) => setNaming({ ...naming, name: e.target.value })} onBlur={named}
              onKeyDown={(e) => {
                if (e.key === 'Enter') named()
                if (e.key === 'Escape') setNaming(undefined)
              }} sx={{ px: 1.5, width: 140, fontSize: compact ? 16 : 13, borderRight: 1, borderColor: 'divider', flexShrink: 0 }} />
          ) : (
            <Box key={s.id} component="button" ref={here ? active : undefined} role="tab" aria-selected={here}
              onMouseDown={(e) => e.preventDefault()}
              onClick={(e) => {
                // tapping the one that is open brings its menu on a phone
                if (here && compact) return setMenu({ id: s.id, x: e.clientX, y: e.clientY })
                // a formula may name cells of another sheet; anything else is entered
                if (c.editing && !c.editing.text.startsWith('=')) c.commit()
                c.open(s.id)
              }}
              onDoubleClick={() => !c.readOnly && setNaming({ id: s.id, name: s.name })}
              onContextMenu={(e) => {
                e.preventDefault()
                if (!c.readOnly) setMenu({ id: s.id, x: e.clientX, y: e.clientY })
              }}
              sx={{
                font: 'inherit', fontSize: 13, border: 0, borderRight: 1, borderTop: 2, borderColor: 'divider', borderTopColor: here ? 'primary.main' : 'transparent', px: 1.5, cursor: 'pointer', flexShrink: 0, maxWidth: 220,
                whiteSpace: 'nowrap', overflow: 'hidden', textOverflow: 'ellipsis', bgcolor: here ? 'background.paper' : 'action.hover', color: here ? 'primary.main' : 'text.primary', fontWeight: here ? 600 : 400,
              }}>
              {s.name}
              {!here && others.slice(0, 3).map((p, i) => <Box key={i} component="span" title={p.name} sx={{ display: 'inline-block', ml: 0.5, width: 8, height: 8, borderRadius: '50%', bgcolor: p.colour }} />)}
            </Box>
          )
        })}
      </Stack>
      <Sums c={c} />
      <Menu open={!!menu} onClose={() => setMenu(undefined)} anchorReference="anchorPosition" anchorPosition={menu ? { left: menu.x, top: menu.y } : undefined}>
        <MenuItem dense onClick={done(() => setNaming({ id: menu!.id, name: sheets[at]?.name ?? '' }))}>Rename</MenuItem>
        <MenuItem dense disabled={at <= 0} onClick={done(() => c.w.moveSheet(menu!.id, at - 1))}>Move left</MenuItem>
        <MenuItem dense disabled={at < 0 || at === sheets.length - 1} onClick={done(() => c.w.moveSheet(menu!.id, at + 1))}>Move right</MenuItem>
        <MenuItem dense disabled={sheets.length < 2} onClick={done(() => c.w.removeSheet(menu!.id))}>Delete</MenuItem>
      </Menu>
      <Menu open={!!all} anchorEl={all} onClose={() => setAll(undefined)}>
        {sheets.map((s) => <MenuItem key={s.id} dense selected={s.id === c.sheet} onClick={() => {
          setAll(undefined)
          c.open(s.id)
        }}>{s.name}</MenuItem>)}
      </Menu>
    </Stack>
  )
}

// The numbers among what is selected, added up
function Sums({ c }: { c: SheetController }) {
  useShown(c, () => (c.one || c.editing ? null : c.stats))
  const compact = useCompact()
  if (c.one || c.editing) return null
  const s = c.stats
  if (!s.count) return null
  const n = (v: number) => show(v, s.format && s.format !== '@' ? s.format : '#,##0.##').text.replace(/\.$/, '')
  return (
    <Typography variant="caption" color="text.secondary" data-sheet-sums sx={{ display: 'flex', alignItems: 'center', gap: 1.5, px: 1.5, whiteSpace: 'nowrap', borderLeft: 1, borderColor: 'divider' }}>
      {s.numbers > 0 && <span>Sum {n(s.sum)}</span>}
      {s.numbers > 0 && !compact && <span>Average {n(s.average!)}</span>}
      {(!compact || !s.numbers) && <span>Count {s.count}</span>}
    </Typography>
  )
}
