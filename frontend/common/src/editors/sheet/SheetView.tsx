// A workbook edited by everyone who has it open (iteration 80): the same
// view for a Volume's spreadsheet and a record's sheet field, over the
// room's session.

import { useCallback, useEffect, useMemo, useRef, useState } from 'react'
import { Alert, Box, CircularProgress, Divider, IconButton, InputBase, ListItemText, Menu, MenuItem, Paper, Stack, Typography, useTheme } from '@mui/material'
import KeyboardArrowDownIcon from '@mui/icons-material/KeyboardArrowDown'
import KeyboardArrowUpIcon from '@mui/icons-material/KeyboardArrowUp'
import CloseIcon from '@mui/icons-material/Close'
import { asHtml, asText, nameOf } from '../../sheets/clip.ts'
import { columnName } from '../../sheets/address.ts'
import { SheetController } from '../../sheets/controller.ts'
import { LinkedTables } from '../../sheets/linked.ts'
import { useLiveTenant } from '../../live/useQuery.ts'
import { useCompact } from '../../ui/compact.ts'
import { useUiHost } from '../../ui/UiHostContext.ts'
import type { CollabSession } from '../markdown/collab/CollabSession.ts'
import { useCollabState } from '../markdown/collab/useCollabSession.ts'
import MarkdownStatusBar from '../markdown/MarkdownStatusBar.tsx'
import { InsertChart } from './Charts.tsx'
import { workbookOf } from './content.ts'
import { FilesButton, FilesTold } from './Files.tsx'
import { InsertTable, LinkedRefusal } from './Linked.tsx'
import { CellNote, ProposalBar } from './Proposals.tsx'
import { liveTables } from './tables.ts'
import { useSheetFiles } from './useSheetFiles.ts'
import { useOthers } from './others.ts'
import { coloursOf } from './paint.ts'
import { FormulaBar, SheetBar } from './SheetBar.tsx'
import { SheetGrid, type GridMenu } from './SheetGrid.tsx'
import { SheetTabs } from './SheetTabs.tsx'

export interface SheetSelection {
  sheet: string // its name
  cells: string // B7, A1:C3, 2:5
}

export interface SheetViewProps {
  session: CollabSession
  readOnly?: boolean
  label?: string
  toolbar?: boolean
  quiet?: boolean // without the line of who is here and what is saved
  minHeight?: number
  maxHeight?: number
  onSelection?(s: SheetSelection): void
}

export function SheetView(p: SheetViewProps) {
  const state = useCollabState(p.session)
  if (!state.loaded) {
    return (
      <Box sx={{ height: '100%', minHeight: p.minHeight ?? 200, display: 'grid', placeItems: 'center' }}>
        {state.saveError || state.closedReason ? <Alert severity="error" variant="outlined">{state.saveError ?? state.closedReason}</Alert> : <CircularProgress size={28} />}
      </Box>
    )
  }
  return <Loaded {...p} readOnly={p.readOnly || state.readOnly} />
}

function Loaded({ session, readOnly, label, toolbar = true, quiet, minHeight, maxHeight, onSelection }: SheetViewProps) {
  const state = useCollabState(session)
  const w = workbookOf(session.doc)
  const [c, setC] = useState<SheetController>()
  const host = useUiHost().tenant
  const tenant = useLiveTenant() ?? host
  useEffect(() => {
    const tables = new LinkedTables(w, liveTables(tenant))
    const made = new SheetController(w)
    setC(made)
    return () => {
      // what was being typed is kept when the tab closes
      made.commit()
      made.destroy()
      tables.destroy()
    }
  }, [w, tenant])
  if (!c) return null
  return <Sheet c={c} session={session} readOnly={!!readOnly || state.status === 'closed'} label={label} toolbar={toolbar} quiet={quiet} minHeight={minHeight} maxHeight={maxHeight} onSelection={onSelection} tenant={tenant} />
}

function Sheet({ c, tenant, session, readOnly, label, toolbar, quiet, minHeight, maxHeight, onSelection }: SheetViewProps & { c: SheetController; tenant?: string }) {
  c.readOnly = !!readOnly
  const state = useCollabState(session)
  const theme = useTheme()
  const colours = useMemo(() => coloursOf(theme), [theme])
  const input = useRef<HTMLTextAreaElement>(null)
  const peers = useOthers(c, session.awareness, state.loaded)
  const compact = useCompact()
  const [menu, setMenu] = useState<GridMenu>()
  const [finding, setFinding] = useState(false)
  const onFind = useCallback(() => setFinding(true), [])
  const files = useSheetFiles(c, session.fileId)
  const focus = () => input.current?.focus({ preventScroll: true })

  // TODAY and NOW go on while somebody looks
  useEffect(() => {
    const t = setInterval(() => document.visibilityState === 'visible' && c.w.tick(), 60_000)
    return () => clearInterval(t)
  }, [c])

  // What is selected is told once somebody stays there, not at every step
  const tellSelection = useRef(onSelection)
  useEffect(() => {
    tellSelection.current = onSelection
  })
  useEffect(() => {
    let before = ''
    let timer: ReturnType<typeof setTimeout> | undefined
    const tell = () => {
      clearTimeout(timer)
      timer = setTimeout(() => {
        const now = { sheet: c.w.sheetName(c.sheet) ?? '', cells: nameOf(c.range, c.selection.how) }
        const key = JSON.stringify(now)
        if (key === before) return
        before = key
        tellSelection.current?.(now)
      }, 200)
    }
    tell()
    const off = c.subscribe(tell)
    return () => {
      off()
      clearTimeout(timer)
    }
  }, [c])

  return (
    <Stack aria-label={label} data-sheet {...files.drop} sx={{ height: maxHeight || minHeight ? undefined : '100%', ...(minHeight || maxHeight ? { height: maxHeight ?? minHeight } : {}), minHeight: 0, bgcolor: 'background.paper', position: 'relative' }}>
      {toolbar && <SheetBar c={c} onFind={onFind} more={<><InsertChart c={c} /><InsertTable c={c} tenant={tenant} /><FilesButton c={c} files={files} name={label || c.w.sheetName(c.sheet) || 'Spreadsheet'} /></>} />}
      <FormulaBar c={c} colours={colours} grid={input} />
      <ProposalBar c={c} />
      <SheetGrid c={c} input={input} peers={peers} onMenu={setMenu} onFind={onFind} />
      {finding && <Finder c={c} onClose={() => {
        setFinding(false)
        focus()
      }} />}
      <LinkedRefusal c={c} />
      {compact && <Box sx={{ flexShrink: 0, '&:not(:empty)': { borderTop: 1, borderColor: 'divider', py: 0.5 } }}><CellNote c={c} /></Box>}
      <SheetTabs c={c} peers={peers} />
      {!quiet && <MarkdownStatusBar state={state} />}
      <FilesTold files={files} />
      <GridMenus c={c} menu={menu} onClose={() => {
        setMenu(undefined)
        requestAnimationFrame(focus)
      }} />
    </Stack>
  )
}

function Finder({ c, onClose }: { c: SheetController; onClose(): void }) {
  const [text, setText] = useState('')
  const [none, setNone] = useState(false)
  const go = (back = false) => setNone(!!text && !c.find(text, back))
  return (
    <Paper elevation={6} sx={{ position: 'absolute', zIndex: 6, top: 80, right: 24, display: 'flex', alignItems: 'center', pl: 1.5, pr: 0.5, py: 0.25 }}>
      <InputBase autoFocus placeholder="Find" value={text} inputProps={{ 'aria-label': 'Find' }} onChange={(e) => {
        setText(e.target.value)
        setNone(false)
      }} onKeyDown={(e) => {
        if (e.key === 'Enter') go(e.shiftKey)
        if (e.key === 'Escape') onClose()
      }} sx={{ width: 170 }} />
      {none && <Typography variant="caption" color="error" sx={{ mr: 0.5 }}>Not found</Typography>}
      <IconButton size="small" aria-label="Find the one before" onClick={() => go(true)}><KeyboardArrowUpIcon fontSize="small" /></IconButton>
      <IconButton size="small" aria-label="Find the next" onClick={() => go()}><KeyboardArrowDownIcon fontSize="small" /></IconButton>
      <IconButton size="small" aria-label="Close" onClick={onClose}><CloseIcon fontSize="small" /></IconButton>
    </Paper>
  )
}

function GridMenus({ c, menu, onClose }: { c: SheetController; menu?: GridMenu; onClose(): void }) {
  // the menu keeps what it held while it goes away
  const last = useRef(menu)
  if (menu) last.current = menu
  if (!last.current) return null
  const kind = (menu ?? last.current)?.kind ?? 'cells'
  const e = c.range
  const info = c.w.sheets().find((s) => s.id === c.sheet)
  const [nr, nc] = [e.row1 - e.row0 + 1, e.col1 - e.col0 + 1]
  const several = (n: number, what: string) => (n === 1 ? what : `${n} ${what}s`)
  const at = c.selection.active
  const item = (name: string, f: () => void, keys?: string, disabled?: boolean) => (
    <MenuItem key={name} dense disabled={disabled} onClick={() => {
      f()
      onClose()
    }}>
      <ListItemText>{name}</ListItemText>
      {keys && <Typography variant="caption" color="text.secondary" sx={{ ml: 4 }}>{keys}</Typography>}
    </MenuItem>
  )
  const copy = async (cut: boolean) => {
    const clip = c.copy(cut)
    const [text, html] = [asText(c.w, c.range), asHtml(c.w, clip)]
    try {
      await navigator.clipboard.write([new ClipboardItem({ 'text/plain': new Blob([text], { type: 'text/plain' }), 'text/html': new Blob([html], { type: 'text/html' }) })])
    } catch {
      // not allowed here: what was copied can still be pasted in this sheet
    }
  }
  const lanes = (k: 'rows' | 'cols') => {
    const [n, one] = k === 'rows' ? [nr, 'row'] : [nc, 'column']
    return [
      item(`Insert ${several(n, one)} ${k === 'rows' ? 'above' : 'before'}`, () => c.insert(k, false)),
      item(`Insert ${several(n, one)} ${k === 'rows' ? 'below' : 'after'}`, () => c.insert(k, true)),
      item(`Delete ${several(n, one)}`, () => c.remove(k)),
    ]
  }
  const whole = kind === 'rows' || kind === 'cols' ? kind : undefined
  return (
    <Menu open={!!menu} onClose={onClose} anchorReference="anchorPosition" anchorPosition={{ left: (menu ?? last.current)?.x ?? 0, top: (menu ?? last.current)?.y ?? 0 }}>
      {!c.readOnly && item('Cut', () => void copy(true), 'Ctrl+X')}
      {item('Copy', () => void copy(false), 'Ctrl+C')}
      {!c.readOnly && item('Paste', () => c.clip && c.paste(c.clip), 'Ctrl+V', !c.clip)}
      {!c.readOnly && item('Paste values only', () => c.clip && c.paste(c.clip, 'values'), 'Ctrl+Shift+V', !c.clip)}
      {!c.readOnly && item('Paste how it looks', () => c.clip && c.paste(c.clip, 'looks'), undefined, !c.clip)}
      {!c.readOnly && item('Clear', () => c.clear(), 'Delete')}
      {!c.readOnly && <Divider />}
      {!c.readOnly && (whole ? lanes(whole) : [...lanes('rows'), ...lanes('cols')])}
      {!c.readOnly && whole && <Divider />}
      {!c.readOnly && whole && item(`Hide ${several(whole === 'rows' ? nr : nc, whole === 'rows' ? 'row' : 'column')}`, () => c.hide(whole, true))}
      {!c.readOnly && whole && c.hides(whole) && item('Show what is hidden here', () => c.hide(whole, false))}
      {!c.readOnly && whole === 'cols' && item('Fit to what is in it', () => c.fit(e.col0))}
      {!c.readOnly && whole === 'rows' && item(`Keep rows 1 to ${e.row1 + 1} in view`, () => c.freeze(e.row1 + 1, info?.freezeCols ?? 0))}
      {!c.readOnly && whole === 'cols' && item(`Keep columns A to ${columnName(e.col1)} in view`, () => c.freeze(info?.freezeRows ?? 0, e.col1 + 1))}
      {!c.readOnly && !whole && (at.r > 0 || at.c > 0) && item('Keep what is above and before in view', () => c.freeze(at.r, at.c))}
      {!c.readOnly && c.tableHere && item(`Take ${c.tableHere} out of this sheet`, () => c.takeOutTable())}
      {!c.readOnly && !!(info?.freezeRows || info?.freezeCols) && item('Let everything scroll', () => c.freeze(0, 0))}
    </Menu>
  )
}
