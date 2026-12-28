// What stands over the grid: the buttons for how cells look, and under them
// the name of where one is and what the cell holds.

import { useRef, useState, useSyncExternalStore, type MouseEvent, type ReactNode, type RefObject } from 'react'
import { Box, Button, Divider, IconButton, InputBase, ListItemText, Menu, MenuItem, Popover, Stack, Tooltip, useTheme } from '@mui/material'
import UndoIcon from '@mui/icons-material/Undo'
import RedoIcon from '@mui/icons-material/Redo'
import ArrowDropDownIcon from '@mui/icons-material/ArrowDropDown'
import FormatBoldIcon from '@mui/icons-material/FormatBold'
import FormatItalicIcon from '@mui/icons-material/FormatItalic'
import FormatUnderlinedIcon from '@mui/icons-material/FormatUnderlined'
import StrikethroughSIcon from '@mui/icons-material/StrikethroughS'
import FormatColorTextIcon from '@mui/icons-material/FormatColorText'
import FormatColorFillIcon from '@mui/icons-material/FormatColorFill'
import FormatAlignLeftIcon from '@mui/icons-material/FormatAlignLeft'
import FormatAlignCenterIcon from '@mui/icons-material/FormatAlignCenter'
import FormatAlignRightIcon from '@mui/icons-material/FormatAlignRight'
import WrapTextIcon from '@mui/icons-material/WrapText'
import BorderAllIcon from '@mui/icons-material/BorderAll'
import BorderBottomIcon from '@mui/icons-material/BorderBottom'
import BorderClearIcon from '@mui/icons-material/BorderClear'
import BorderOuterIcon from '@mui/icons-material/BorderOuter'
import BorderTopIcon from '@mui/icons-material/BorderTop'
import FunctionsIcon from '@mui/icons-material/Functions'
import SearchIcon from '@mui/icons-material/Search'
import CheckIcon from '@mui/icons-material/Check'
import CloseIcon from '@mui/icons-material/Close'
import { nameOf, type Lines } from '../../sheets/clip.ts'
import type { SheetController } from '../../sheets/controller.ts'
import { show } from '../../sheets/format.ts'
import { TOUCH, useCompact } from '../../ui/compact.ts'
import { CellInput } from './CellInput.tsx'
import { LinkedNote } from './Linked.tsx'
import type { Colours } from './paint.ts'
import { useShown } from './useShown.ts'

const formats: { name: string; pattern?: string; sample: number }[] = [
  { name: 'Automatic', sample: 1234.5 },
  { name: 'Number', pattern: '#,##0.00', sample: 1234.5 },
  { name: 'Whole number', pattern: '#,##0', sample: 1234.5 },
  { name: 'Percent', pattern: '0.00%', sample: 0.125 },
  { name: 'Currency', pattern: '"$"#,##0.00', sample: 1234.5 },
  { name: 'Whole currency', pattern: '"$"#,##0', sample: 1234.5 },
  { name: 'Accounting', pattern: '"$"#,##0.00;("$"#,##0.00);"$"0.00', sample: -1234.5 },
  { name: 'Date', pattern: 'm/d/yyyy', sample: 46398 },
  { name: 'Long date', pattern: 'mmmm d, yyyy', sample: 46398 },
  { name: 'Month', pattern: 'mmm yyyy', sample: 46398 },
  { name: 'Weekday', pattern: 'dddd', sample: 46398 },
  { name: 'Time', pattern: 'h:mm AM/PM', sample: 0.5625 },
  { name: 'Date and time', pattern: 'm/d/yyyy h:mm AM/PM', sample: 46398.5625 },
  { name: 'Hours', pattern: '[h]:mm', sample: 1.0625 },
  { name: 'Text', pattern: '@', sample: 1234.5 },
]

const inks = ['#000000', '#5f6368', '#c5221f', '#b06000', '#137333', '#1967d2', '#7627bb', '#a50e5b', '#ffffff', '#bdc1c6', '#f28b82', '#fdd663', '#81c995', '#8ab4f8', '#c58af9', '#ff8bcb']
const fills = ['#f1f3f4', '#fce8e6', '#fef7e0', '#e6f4ea', '#e8f0fe', '#f3e8fd', '#fde7f3', '#e4f7fb', '#3c4043', '#5c2b29', '#5c4a16', '#1e4620', '#1a3d6d', '#42275e', '#5b2245', '#16504b']

function Tool({ title, active, disabled, onClick, children }: { title: string; active?: boolean; disabled?: boolean; onClick(e: MouseEvent<HTMLElement>): void; children: ReactNode }) {
  const compact = useCompact()
  return (
    <Tooltip title={title}>
      {/* the button has the name, not what is round it */}
      <span aria-label={undefined}>
        {/* the sheet keeps the keyboard */}
        <IconButton size="small" aria-label={title} aria-pressed={active} disabled={disabled} color={active ? 'primary' : 'default'} onMouseDown={(e) => e.preventDefault()} onClick={onClick}
          sx={{ borderRadius: 1, ...(active ? { bgcolor: 'action.selected' } : {}), ...(compact ? { width: TOUCH, height: TOUCH } : {}) }}>
          {children}
        </IconButton>
      </span>
    </Tooltip>
  )
}

export function SheetBar({ c, onFind, more }: { c: SheetController; onFind(): void; more?: ReactNode }) {
  useShown(c, () => [c.look, c.readOnly, c.selection.how, c.canUndo, c.canRedo])
  const [colour, setColour] = useState<{ what: 'c' | 'bg'; at: HTMLElement }>()
  const [lines, setLines] = useState<HTMLElement>()
  const [format, setFormat] = useState<HTMLElement>()
  const theme = useTheme()
  const compact = useCompact()
  const look = c.look
  const off = c.readOnly
  const now = formats.find((f) => f.pattern === look.n)
  const border = (l: Lines) => {
    c.border(l)
    setLines(undefined)
  }
  const bar = { alignItems: 'center', px: 0.5, py: 0.25, borderBottom: 1, borderColor: 'divider', flexWrap: compact ? 'nowrap' : 'wrap', ...(compact ? { overflowX: 'auto' } : {}), flexShrink: 0, '& > *': { flexShrink: 0 } }
  const find = <Tool title="Find (Ctrl+F)" onClick={onFind}><SearchIcon fontSize="small" /></Tool>
  // who only reads it has no use for the rest
  if (off) return <Stack direction="row" data-guide="sheet.toolbar" role="toolbar" aria-label="Cells" sx={bar}>{find}{more}</Stack>
  const rule = <Divider orientation="vertical" flexItem sx={{ mx: 0.5, my: 0.5 }} />
  return (
    <Stack direction="row" data-guide="sheet.toolbar" role="toolbar" aria-label="Cells" sx={bar}>
      <Tool title="Undo (Ctrl+Z)" disabled={!c.canUndo} onClick={() => c.undo()}><UndoIcon fontSize="small" /></Tool>
      <Tool title="Redo (Ctrl+Y)" disabled={!c.canRedo} onClick={() => c.redo()}><RedoIcon fontSize="small" /></Tool>
      {rule}
      <Button size="small" color="inherit" endIcon={<ArrowDropDownIcon />} aria-haspopup="menu" aria-label="How numbers are shown" onMouseDown={(e) => e.preventDefault()} onClick={(e) => setFormat(e.currentTarget)}
        sx={{ textTransform: 'none', minWidth: 110, justifyContent: 'space-between', ...(compact ? { height: TOUCH } : {}) }}>
        {now?.name ?? 'Custom'}
      </Button>
      <Tool title="Fewer decimal places" onClick={() => c.places(-1)}><Box component="span" sx={{ fontSize: 13, lineHeight: '20px', minWidth: 20 }}>.0←</Box></Tool>
      <Tool title="More decimal places" onClick={() => c.places(1)}><Box component="span" sx={{ fontSize: 13, lineHeight: '20px', minWidth: 20 }}>.00→</Box></Tool>
      {rule}
      <Tool title="Bold (Ctrl+B)" active={!!look.b} onClick={() => c.toggle('b')}><FormatBoldIcon fontSize="small" /></Tool>
      <Tool title="Italic (Ctrl+I)" active={!!look.i} onClick={() => c.toggle('i')}><FormatItalicIcon fontSize="small" /></Tool>
      <Tool title="Underline (Ctrl+U)" active={!!look.u} onClick={() => c.toggle('u')}><FormatUnderlinedIcon fontSize="small" /></Tool>
      <Tool title="Strike through" active={!!look.s} onClick={() => c.toggle('s')}><StrikethroughSIcon fontSize="small" /></Tool>
      <Tool title="Text colour" onClick={(e) => setColour({ what: 'c', at: e.currentTarget })}><FormatColorTextIcon fontSize="small" style={look.c ? { color: look.c } : undefined} /></Tool>
      <Tool title="Fill colour" onClick={(e) => setColour({ what: 'bg', at: e.currentTarget })}><FormatColorFillIcon fontSize="small" style={look.bg ? { color: look.bg } : undefined} /></Tool>
      <Tool title="Borders" disabled={c.selection.how !== 'cells'} onClick={(e) => setLines(e.currentTarget)}><BorderAllIcon fontSize="small" /></Tool>
      {rule}
      {([['left', FormatAlignLeftIcon], ['center', FormatAlignCenterIcon], ['right', FormatAlignRightIcon]] as const).map(([al, Icon]) => (
        <Tool key={al} title={`Align ${al}`} active={look.al === al} onClick={() => c.style({ al: look.al === al ? undefined : al })}><Icon fontSize="small" /></Tool>
      ))}
      <Tool title="Wrap text" active={!!look.wrap} onClick={() => c.toggle('wrap')}><WrapTextIcon fontSize="small" /></Tool>
      {rule}
      <Tool title="Sum" onClick={() => c.sum()}><FunctionsIcon fontSize="small" /></Tool>
      {find}
      {more}

      <Menu open={!!format} anchorEl={format} onClose={() => setFormat(undefined)}>
        {formats.map((f) => (
          <MenuItem key={f.name} dense selected={f === now} onClick={() => {
            c.style({ n: f.pattern })
            setFormat(undefined)
          }}>
            <ListItemText>{f.name}</ListItemText>
            <Box component="span" sx={{ ml: 4, color: 'text.secondary', fontSize: 13 }}>{show(f.sample, f.pattern).text}</Box>
          </MenuItem>
        ))}
      </Menu>
      <Popover open={!!colour} anchorEl={colour?.at} onClose={() => setColour(undefined)} anchorOrigin={{ vertical: 'bottom', horizontal: 'left' }}>
        <Box sx={{ p: 1, display: 'grid', gridTemplateColumns: 'repeat(8, 1fr)', gap: 0.5 }}>
          {(colour?.what === 'c' ? inks : fills).map((x) => (
            <Box key={x} component="button" aria-label={x} onClick={() => {
              c.style({ [colour!.what]: x })
              setColour(undefined)
            }} sx={{ width: compact ? 36 : 24, height: compact ? 36 : 24, borderRadius: 1, border: 1, borderColor: 'divider', bgcolor: x, cursor: 'pointer', p: 0 }} />
          ))}
          <Button size="small" sx={{ gridColumn: 'span 4' }} onClick={() => {
            c.style({ [colour!.what]: undefined })
            setColour(undefined)
          }}>None</Button>
          <Box component="label" sx={{ gridColumn: 'span 4', display: 'flex', alignItems: 'center', justifyContent: 'center', gap: 0.5, fontSize: 13 }}>
            Other
            <input type="color" value={(colour && look[colour.what]) || theme.palette.primary.main} onChange={(e) => colour && c.style({ [colour.what]: e.target.value })} style={{ width: 28, height: 22, padding: 0, border: 0, background: 'none' }} />
          </Box>
        </Box>
      </Popover>
      <Popover open={!!lines} anchorEl={lines} onClose={() => setLines(undefined)} anchorOrigin={{ vertical: 'bottom', horizontal: 'left' }}>
        <Stack direction="row" sx={{ p: 0.5 }}>
          <Tool title="All lines" onClick={() => border('all')}><BorderAllIcon fontSize="small" /></Tool>
          <Tool title="Around the outside" onClick={() => border('outer')}><BorderOuterIcon fontSize="small" /></Tool>
          <Tool title="On top" onClick={() => border('top')}><BorderTopIcon fontSize="small" /></Tool>
          <Tool title="Underneath" onClick={() => border('bottom')}><BorderBottomIcon fontSize="small" /></Tool>
          <Tool title="No lines" onClick={() => border('none')}><BorderClearIcon fontSize="small" /></Tool>
        </Stack>
      </Popover>
    </Stack>
  )
}

// Where one is, and what the cell holds as it was typed
export function FormulaBar({ c, colours, grid }: { c: SheetController; colours: Colours; grid: RefObject<HTMLTextAreaElement | null> }) {
  useSyncExternalStore(c.subscribe, c.snapshot)
  const compact = useCompact()
  const input = useRef<HTMLTextAreaElement>(null)
  const [place, setPlace] = useState<string>()
  const [wrong, setWrong] = useState(false)
  const e = c.editing
  const text = e ? e.text : c.w.editText(c.activeCell)
  const fontSize = compact ? 16 : 13
  const back = () => grid.current?.focus({ preventScroll: true })
  const lines = Math.min(6, Math.max(1, text.split('\n').length, e?.where === 'bar' ? Math.ceil(text.length / 160) : 1))
  return (
    <Stack direction="row" data-guide="sheet.formula" sx={{ alignItems: 'stretch', borderBottom: 1, borderColor: 'divider', flexShrink: 0, minHeight: compact ? TOUCH : 34 }}>
      <Tooltip title="Go to a cell: type its name, such as B7 or A1:C3">
        <InputBase value={place ?? nameOf(c.range, c.selection.how)} error={wrong} inputProps={{ 'aria-label': 'Go to a cell', spellCheck: false }}
          onFocus={(ev) => {
            if (c.editing) c.commit()
            setPlace(nameOf(c.range, c.selection.how))
            ev.target.select()
          }}
          onBlur={() => {
            setPlace(undefined)
            setWrong(false)
          }}
          onChange={(ev) => {
            setPlace(ev.target.value)
            setWrong(false)
          }}
          onKeyDown={(ev) => {
            if (ev.key === 'Escape') back()
            if (ev.key !== 'Enter') return
            ev.preventDefault()
            if (place && c.goTo(place)) back()
            else setWrong(true)
          }}
          sx={{ width: compact ? 72 : 96, px: 1, fontSize, borderRight: 1, borderColor: 'divider', color: wrong ? 'error.main' : undefined }} />
      </Tooltip>
      {e && (
        <Stack direction="row" sx={{ alignItems: 'center' }}>
          <Tool title="Leave it as it was (Esc)" onClick={() => {
            c.cancel()
            back()
          }}><CloseIcon fontSize="small" /></Tool>
          <Tool title="Enter" onClick={() => {
            c.commit()
            back()
          }}><CheckIcon fontSize="small" /></Tool>
        </Stack>
      )}
      <Box sx={{ position: 'relative', flex: 1, minWidth: 0, minHeight: compact ? TOUCH : lines * (fontSize + 5) + 16 }}>
        <CellInput c={c} colours={colours} where="bar" input={input} text={text} typing={!!e} label="What the cell holds"
          style={{ font: `400 ${fontSize}px/${fontSize + 5}px ${colours.family}`, padding: compact ? '12px 8px' : '8px', color: colours.text }}
          hints={{ top: '100%', left: 0 }}
          onFocus={() => {
            const at = input.current!.selectionStart
            if (c.editing) {
              c.editing = { ...c.editing, where: 'bar', over: false }
              c.touch()
            } else if (!c.readOnly) {
              c.edit(undefined, 'bar')
              c.typed(text, [at, at])
            }
          }}
          onKey={(ev) => {
            // the grid has the keyboard again once the cell is left
            if (['Enter', 'Tab', 'Escape'].includes(ev.key) && !(ev.key === 'Enter' && (ev.altKey || ev.ctrlKey || ev.metaKey))) queueMicrotask(back)
            return false
          }} />
      </Box>
      {!compact && <Box sx={{ display: 'flex', flexShrink: 0, maxWidth: '45%', '&:not(:empty)': { borderLeft: 1, borderColor: 'divider' } }}><LinkedNote c={c} /></Box>}
    </Stack>
  )
}
