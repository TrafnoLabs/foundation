// What a person sees of a sheet's linked tables beside the cells themselves:
// the button that puts one in, and what there is to say of the cell one is on.

import { useEffect, useState, useSyncExternalStore } from 'react'
import { Box, Button, CircularProgress, IconButton, ListSubheader, Menu, MenuItem, Paper, Tooltip, Typography } from '@mui/material'
import TableChartIcon from '@mui/icons-material/TableChart'
import CloseIcon from '@mui/icons-material/Close'
import { useQuery } from '../../live/useQuery.ts'
import type { SheetController } from '../../sheets/controller.ts'
import type { CellId } from '../../sheets/engine.ts'
import type { TableKind } from '../../sheets/linked.ts'
import { TOUCH, useCompact } from '../../ui/compact.ts'
import { useShown } from './useShown.ts'

interface Choice {
  name: string
  params: Record<string, unknown>
}

// Puts one in where the selection is. There is no button in a tenant whose
// apps give none.
export function InsertTable({ c, tenant }: { c: SheetController; tenant?: string }) {
  useShown(c, () => [c.readOnly, c.w.linked?.kinds])
  const compact = useCompact()
  const [at, setAt] = useState<HTMLElement>()
  const kinds = (c.w.linked?.kinds ?? []).filter((k) => k.choices)
  if (!kinds.length || c.readOnly) return null
  return (
    <>
      <Tooltip title="Put in a table that stays up to date">
        <IconButton size="small" aria-label="Put in a linked table" aria-haspopup="menu" data-guide="sheet.table" onMouseDown={(e) => e.preventDefault()} onClick={(e) => setAt(e.currentTarget)} sx={{ borderRadius: 1, ...(compact ? { width: TOUCH, height: TOUCH } : {}) }}>
          <TableChartIcon fontSize="small" />
        </IconButton>
      </Tooltip>
      <Menu open={!!at} anchorEl={at} onClose={() => setAt(undefined)}>
        {kinds.map((k) => (
          <Choices key={k.id} kind={k} tenant={tenant} onPick={(choice) => {
            setAt(undefined)
            c.insertTable(k, choice.name, choice.params)
          }} />
        ))}
      </Menu>
    </>
  )
}

function Choices({ kind, tenant, onPick }: { kind: TableKind; tenant?: string; onPick(c: Choice): void }) {
  const q = useQuery<{ tables: Choice[] }>(kind.choices, {}, { tenant })
  const all = q.data?.tables ?? []
  return (
    <Box component="li" sx={{ listStyle: 'none' }}>
      <Box component="ul" sx={{ p: 0 }} role="group" aria-label={kind.title}>
        <ListSubheader sx={{ lineHeight: '32px', bgcolor: 'transparent' }}>{kind.title}</ListSubheader>
        {q.loading && <Box sx={{ px: 2, py: 1 }}><CircularProgress size={16} /></Box>}
        {!q.loading && !all.length && <Typography variant="body2" color="text.secondary" sx={{ px: 2, pb: 1 }}>{q.error ? 'These could not be read' : 'There are none yet'}</Typography>}
        {all.map((x) => <MenuItem key={JSON.stringify(x.params)} dense onClick={() => onPick(x)}>{x.name}</MenuItem>)}
      </Box>
    </Box>
  )
}

// What there is to say of the cell one is on, and what to do about it
export function LinkedNote({ c }: { c: SheetController }) {
  useSyncExternalStore(c.subscribe, c.snapshot)
  const at = c.activeCell
  const s = c.w.linked?.state(at)
  if (!s || s.message || s.head || c.editing) return null
  const act = (name: string, f: () => void) => (
    <Button size="small" onMouseDown={(e) => e.preventDefault()} onClick={f} sx={{ textTransform: 'none', py: 0, minWidth: 0, whiteSpace: 'nowrap' }}>{name}</Button>
  )
  let said: string | undefined
  let buttons
  if (s.refused) {
    said = s.refused.why
    const again = s.refused.again
    buttons = !c.readOnly && <>{again && act('Use mine', again)}{act('Leave it', () => c.w.linked?.dismiss(at))}</>
  } else if (s.waiting) said = 'Saving…'
  else if (s.needs) said = s.needs.length ? `Still needs ${s.needs.join(' and ')}` : undefined
  else if (s.kind === 'changed') {
    said = s.base ? `Changed from ${s.base}` : 'Changed by hand'
    buttons = !c.readOnly && s.editable && act('Put back', () => c.w.setContent(at, undefined))
  } else if (s.row === 'new') said = `Type here to add to ${s.name}`
  else if (s.row === 'total' || s.kind === 'worked') said = `Worked out by ${s.name}`
  else if (!s.editable && s.row) said = `From ${s.name}; not changed here`
  if (s.note && !s.refused) said = said ? `${said}. ${s.note}` : s.note
  if (!said) return null
  return (
    <Box role="status" data-linked-note sx={{ display: 'flex', alignItems: 'center', gap: 0.5, px: 1, minWidth: 0 }}>
      <Typography variant="caption" color={s.refused ? 'error' : 'text.secondary'} sx={{ overflow: 'hidden', textOverflow: 'ellipsis', display: '-webkit-box', WebkitLineClamp: 2, WebkitBoxOrient: 'vertical' }} title={said}>{said}</Typography>
      {buttons}
    </Box>
  )
}

const on = (c: SheetController, at: CellId) => c.activeCell.sheet === at.sheet && c.activeCell.col === at.col && c.activeCell.row === at.row

// Says why something typed was not taken, where one may have gone on from
export function LinkedRefusal({ c }: { c: SheetController }) {
  const [said, setSaid] = useState<{ at?: CellId; why: string }>()
  const linked = c.w.linked
  useShown(c, () => !!said?.at && on(c, said.at))
  useEffect(() => {
    if (!linked) return
    linked.onRefused = (at, why) => setSaid({ at, why })
    return () => {
      linked.onRefused = undefined
    }
  }, [linked])
  useEffect(() => {
    if (!said) return
    const t = setTimeout(() => setSaid(undefined), 8000)
    return () => clearTimeout(t)
  }, [said])
  if (!said) return null
  const { at } = said
  const here = !at || on(c, at)
  // the note beside the cell's text says so already
  if (at && here && linked?.state(at)?.refused) return null
  return (
    <Paper role="alert" elevation={6} sx={{ position: 'absolute', zIndex: 6, bottom: 56, left: '50%', transform: 'translateX(-50%)', maxWidth: 'calc(100% - 24px)', display: 'flex', alignItems: 'center', gap: 1, pl: 2, pr: 0.5, py: 0.5 }}>
      <Typography variant="body2">{said.why}</Typography>
      {!here && <Button size="small" sx={{ whiteSpace: 'nowrap' }} onClick={() => {
        c.show(at)
        setSaid(undefined)
      }}>Go there</Button>}
      <IconButton size="small" aria-label="Close" onClick={() => setSaid(undefined)}><CloseIcon fontSize="small" /></IconButton>
    </Paper>
  )
}
