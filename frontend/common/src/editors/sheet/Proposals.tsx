// Changes somebody proposes to the sheet, the chat most often (80b-3): a bar
// over the grid to take or leave them all, and beside a cell's text what is
// proposed for that one. The cells themselves show them (paint.ts).

import KeyboardArrowDownIcon from '@mui/icons-material/KeyboardArrowDown'
import KeyboardArrowUpIcon from '@mui/icons-material/KeyboardArrowUp'
import { Box, Button, IconButton, Stack, Typography } from '@mui/material'
import type { SheetController } from '../../sheets/controller.ts'
import type { CellId, Content } from '../../sheets/engine.ts'
import { shown } from '../../sheets/formula.ts'
import type { Proposal } from '../../sheets/proposals.ts'
import { TOUCH, useCompact } from '../../ui/compact.ts'
import { LinkedNote } from './Linked.tsx'
import { useShown } from './useShown.ts'

const count = (n: number) => (n === 1 ? '1 change' : `${n} changes`)

// Who proposes them, as one says it
function whose(all: readonly Proposal[]): string {
  const names = [...new Set(all.map((p) => p.by))]
  return names.length < 3 ? names.join(' and ') : `${names[0]} and ${names.length - 1} others`
}

export function ProposalBar({ c }: { c: SheetController }) {
  useShown(c, () => [c.readOnly, c.proposed.map((p) => [p.by, p.fresh]), c.proposedHere.length])
  const compact = useCompact()
  const all = c.proposed
  if (!all.length) return null
  const fresh = all.filter((p) => p.fresh)
  const old = all.length - fresh.length
  const here = c.proposedHere.filter((p) => p.fresh)
  const some = here.length > 1 && here.length < fresh.length
  const touch = compact ? { minHeight: TOUCH } : { py: 0.25 }
  // the grid keeps the keyboard
  const hold = { onMouseDown: (e: React.MouseEvent) => e.preventDefault() }
  const act = (name: string, f: () => void, main = false) => (
    <Button size="small" variant={main ? 'contained' : 'text'} disableElevation {...hold} onClick={f} sx={{ textTransform: 'none', whiteSpace: 'nowrap', ...touch }}>{name}</Button>
  )
  return (
    <Stack direction="row" data-proposals data-guide="sheet.proposals" sx={{ alignItems: 'center', flexWrap: 'wrap', columnGap: 0.5, px: 1, py: 0.5, borderBottom: 1, borderColor: 'divider', flexShrink: 0 }}>
      <Typography variant="body2" role="status" sx={{ mr: 0.5, flex: compact ? '1 1 60%' : undefined }}>
        {whose(all)} {names(all) > 1 ? 'propose' : 'proposes'} {count(all.length)}{old > 0 && `, ${old === all.length ? '' : `${old} `}to ${old === 1 ? 'a cell' : 'cells'} changed since`}
      </Typography>
      <IconButton size="small" aria-label="Previous proposed change" {...hold} onClick={() => c.toProposal(true)} sx={compact ? { width: TOUCH, height: TOUCH } : {}}><KeyboardArrowUpIcon fontSize="small" /></IconButton>
      <IconButton size="small" aria-label="Next proposed change" {...hold} onClick={() => c.toProposal()} sx={compact ? { width: TOUCH, height: TOUCH } : {}}><KeyboardArrowDownIcon fontSize="small" /></IconButton>
      <Box sx={{ flex: 1 }} />
      {!c.readOnly && (
        <>
          {some && act(`Take the ${here.length} selected`, () => c.take(here))}
          {act(all.length === 1 ? 'Leave it' : 'Leave all', () => c.leave(all))}
          {fresh.length > 0 && act(all.length === 1 ? 'Take it' : old ? `Take the other ${fresh.length}` : 'Take all', () => c.take(fresh), true)}
        </>
      )}
    </Stack>
  )
}

const names = (all: readonly Proposal[]) => new Set(all.map((p) => p.by)).size

// What there is to say of the cell one is on: what is proposed for it, or
// where it comes from
export function CellNote({ c }: { c: SheetController }) {
  useShown(c, () => {
    const p = c.editing ? undefined : c.proposal(c.activeCell)
    return p && [p, c.readOnly, said(c, p)]
  })
  const p = c.editing ? undefined : c.proposal(c.activeCell)
  if (!p) return <LinkedNote c={c} />
  const text = said(c, p)
  const act = (name: string, f: () => void) => (
    <Button size="small" onMouseDown={(e) => e.preventDefault()} onClick={f} sx={{ textTransform: 'none', py: 0, minWidth: 0, whiteSpace: 'nowrap' }}>{name}</Button>
  )
  return (
    <Box role="status" data-proposal-note sx={{ display: 'flex', alignItems: 'center', gap: 0.5, px: 1, minWidth: 0 }}>
      <Typography variant="caption" color="text.secondary" sx={{ overflow: 'hidden', textOverflow: 'ellipsis', display: '-webkit-box', WebkitLineClamp: 2, WebkitBoxOrient: 'vertical' }} title={text}>{text}</Typography>
      {!c.readOnly && <>{act(p.fresh ? 'Take' : 'Take anyway', () => c.take([p]))}{act('Leave', () => c.leave([p]))}</>}
    </Box>
  )
}

function said(c: SheetController, p: Proposal): string {
  const now = told(c, p.at, c.w.content(p.at))
  if (p.to === undefined) return p.fresh ? `${p.by} proposes to empty it` : `${p.by} proposed to empty it before it was changed`
  const to = told(c, p.at, p.to, p.n)
  if (!p.fresh) return `${p.by} proposed ${to} before this was changed`
  return `${p.by} proposes ${to}. Now ${now === '' ? 'empty' : now}`
}

function told(c: SheetController, at: CellId, x: Content | undefined, n = c.w.look(at).n): string {
  if (x === undefined) return ''
  return typeof x === 'object' ? `=${shown(x.f, at.sheet, c.w)}` : c.w.display(x, n)
}
