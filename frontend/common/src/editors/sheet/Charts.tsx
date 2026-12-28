// Charts over a sheet (forge 80b-2): each lies on the grid and scrolls with
// it, is moved and sized with the mouse or the arrows, and is drawn from its
// cells whenever they change. sheets/charts.ts says what one is.

import { lazy, memo, Suspense, useEffect, useMemo, useRef, useState, useSyncExternalStore, type KeyboardEvent, type PointerEvent as ReactPointerEvent, type ReactNode } from 'react'
import { Box, Button, Checkbox, FormControlLabel, IconButton, InputBase, Paper, Popover, Stack, TextField, Tooltip, Typography } from '@mui/material'
import BarChartIcon from '@mui/icons-material/BarChart'
import StackedBarChartIcon from '@mui/icons-material/StackedBarChart'
import ShowChartIcon from '@mui/icons-material/ShowChart'
import AreaChartIcon from '@mui/icons-material/AreaChart'
import PieChartIcon from '@mui/icons-material/PieChart'
import InsertChartOutlinedIcon from '@mui/icons-material/InsertChartOutlined'
import TuneIcon from '@mui/icons-material/Tune'
import DeleteOutlineIcon from '@mui/icons-material/Delete'
import SwapHorizIcon from '@mui/icons-material/SwapHoriz'
import { otherKey } from '../../components/charts/chartData.ts'
import { boxOf, cellsText, chartKinds, chartNumber, chartsOf, drawingOf, figures, within, type Box as Place, type ChartFigures, type ChartKind, type SheetChart } from '../../sheets/charts.ts'
import type { SheetController } from '../../sheets/controller.ts'
import { TOUCH, useCompact } from '../../ui/compact.ts'
import { headHeight } from './paint.ts'
import { useShown } from './useShown.ts'

const ChartPicture = lazy(() => import('../../components/charts/ChartPicture.tsx'))

const kinds: Record<ChartKind, { name: string; Icon: typeof BarChartIcon }> = {
  bar: { name: 'Bars', Icon: BarChartIcon },
  stackedBar: { name: 'Stacked bars', Icon: StackedBarChartIcon },
  line: { name: 'Lines', Icon: ShowChartIcon },
  area: { name: 'Areas', Icon: AreaChartIcon },
  pie: { name: 'Pie', Icon: PieChartIcon },
}

export function InsertChart({ c }: { c: SheetController }) {
  useShown(c, () => [c.readOnly])
  const compact = useCompact()
  if (c.readOnly) return null
  return (
    <Tooltip title="Chart of the selected cells">
      <IconButton size="small" aria-label="Chart of the selected cells" data-guide="sheet.chart" onMouseDown={(e) => e.preventDefault()} onClick={() => c.insertChart()} sx={{ borderRadius: 1, ...(compact ? { width: TOUCH, height: TOUCH } : {}) }}>
        <InsertChartOutlinedIcon fontSize="small" />
      </IconButton>
    </Tooltip>
  )
}

export interface SheetChartsProps {
  c: SheetController
  scroll: { x: number; y: number }
  size: { width: number; height: number }
  left: number // the width of the rows' numbers
  onLeave(): void // the grid has the keyboard again
}

export function SheetCharts({ c, scroll, size, left, onLeave }: SheetChartsProps) {
  useSyncExternalStore(c.subscribe, c.snapshot)
  // what the cells hold has changed: figures are read again, once a frame
  const [stamp, setStamp] = useState(0)
  useEffect(() => {
    let frame = 0
    const off = c.w.onChange(() => {
      frame ||= requestAnimationFrame(() => {
        frame = 0
        setStamp((n) => n + 1)
      })
    })
    return () => {
      off()
      cancelAnimationFrame(frame)
    }
  }, [c])
  const all = chartsOf(c.w, c.sheet)
  if (!all.length || !size.width) return null
  const axes = c.axes()
  const stop = (e: { stopPropagation(): void }) => e.stopPropagation()
  return (
    // What is done on a chart, or in what it opens, is nothing to the grid
    <Box onPointerDown={stop} onPointerMove={stop} onMouseDown={stop} onClick={stop} onDoubleClick={stop} onContextMenu={stop} onKeyDown={stop} onCopy={stop} onPaste={stop} onCut={stop}
      sx={{ position: 'absolute', inset: 0, pointerEvents: 'none', cursor: 'default' }}>
      {all.map((chart) => {
        const box = boxOf(c.w, c.sheet, chart.id, axes)
        // one that begins in the rows or columns kept in view stays with them
        const [stayX, stayY] = [box.x < axes.cols.frozenSize, box.y < axes.rows.frozenSize]
        const clip = { left: left + (stayX ? 0 : axes.cols.frozenSize), top: headHeight + (stayY ? 0 : axes.rows.frozenSize) }
        const from = { x: left - clip.left - (stayX ? 0 : scroll.x), y: headHeight - clip.top - (stayY ? 0 : scroll.y) }
        const picked = c.chart === chart.id
        const seen = box.x + from.x < size.width - clip.left && box.x + box.w + from.x > 0 && box.y + from.y < size.height - clip.top && box.y + box.h + from.y > 0
        if (!seen && !picked) return null
        return (
          <Box key={chart.id} sx={{ position: 'absolute', overflow: 'clip', left: clip.left, top: clip.top, right: 0, bottom: 0 }}>
            <OneChart c={c} chart={chart} box={box} from={from} stamp={stamp} picked={picked} onLeave={onLeave} />
          </Box>
        )
      })}
    </Box>
  )
}

type Side = -1 | 0 | 1
const handles: [Side, Side, string][] = [[-1, -1, 'nwse'], [0, -1, 'ns'], [1, -1, 'nesw'], [1, 0, 'ew'], [1, 1, 'nwse'], [0, 1, 'ns'], [-1, 1, 'nesw'], [-1, 0, 'ew']]

function OneChart({ c, chart, box, from, stamp, picked, onLeave }: { c: SheetController; chart: SheetChart; box: Place; from: { x: number; y: number }; stamp: number; picked: boolean; onLeave(): void }) {
  const compact = useCompact()
  const self = useRef<HTMLDivElement>(null)
  const [held, setHeld] = useState<Place>() // while it is moved or sized
  const [over, setOver] = useState(false)
  const [asked, setAsked] = useState(false)
  const key = JSON.stringify(chart)
  // eslint-disable-next-line react-hooks/exhaustive-deps -- read again when the cells or the chart are others
  const f = useMemo(() => figures(c.w, c.sheet, chart), [c, c.sheet, key, stamp])
  const now = held ?? box
  const own = !c.readOnly
  const title = f?.title ?? chart.title ?? ''

  // One just put in has the keyboard
  useEffect(() => {
    if (picked && !self.current?.contains(document.activeElement)) self.current?.focus({ preventScroll: true })
  }, [picked])

  const hold = (e: ReactPointerEvent, dx: Side, dy: Side) => {
    if (e.button !== 0) return
    const touch = e.pointerType === 'touch'
    // on a phone the first tap picks it, and then it is moved
    if (touch && !picked) return
    c.pickChart(chart.id)
    if (!own) return
    const at = { x: e.clientX, y: e.clientY }
    let to: Place | undefined
    const move = (m: PointerEvent) => {
      const [mx, my] = [m.clientX - at.x, m.clientY - at.y]
      if (!to && Math.abs(mx) + Math.abs(my) < 5) return
      const axes = c.axes()
      if (!dx && !dy) to = within({ ...box, x: box.x + mx, y: box.y + my }, axes)
      else {
        const size = within({ ...box, w: box.w + dx * mx, h: box.h + dy * my }, axes)
        to = { x: dx < 0 ? Math.max(0, box.x + box.w - size.w) : box.x, y: dy < 0 ? Math.max(0, box.y + box.h - size.h) : box.y, w: size.w, h: size.h }
      }
      setHeld(to)
    }
    const done = (m: PointerEvent) => {
      window.removeEventListener('pointermove', move, true)
      window.removeEventListener('pointerup', done, true)
      window.removeEventListener('pointercancel', done, true)
      setHeld(undefined)
      if (to && m.type === 'pointerup') c.moveChart(chart.id, to)
    }
    // before the charts keep it from the grid
    window.addEventListener('pointermove', move, true)
    window.addEventListener('pointerup', done, true)
    window.addEventListener('pointercancel', done, true)
  }

  const leave = () => {
    c.pickChart(undefined)
    onLeave()
  }
  const onKey = (e: KeyboardEvent) => {
    // not what is typed in its title, nor what it opened
    if (!e.currentTarget.contains(e.target as Node) || e.target instanceof HTMLInputElement) return
    const ctrl = e.ctrlKey || e.metaKey
    const arrow = { ArrowLeft: [-1, 0], ArrowRight: [1, 0], ArrowUp: [0, -1], ArrowDown: [0, 1] }[e.key]
    if (e.key === 'Escape') leave()
    else if (!own) return
    else if (e.key === 'Delete' || e.key === 'Backspace') {
      c.removeChart(chart.id)
      onLeave()
    } else if (arrow) {
      const [x, y] = arrow.map((n) => n * 16)
      c.moveChart(chart.id, e.shiftKey ? { ...box, w: box.w + x, h: box.h + y } : { ...box, x: box.x + x, y: box.y + y })
    } else if (ctrl && e.key.toLowerCase() === 'z') {
      if (e.shiftKey) c.redo()
      else c.undo()
    } else if (ctrl && e.key.toLowerCase() === 'y') c.redo()
    else return
    e.preventDefault()
  }

  const wide = now.w >= 400
  const tools = own && (picked || (over && !compact))
  return (
    <Paper ref={self} square={false} elevation={0} tabIndex={0} role="group" aria-label={title ? `Chart: ${title}` : 'Chart'} data-sheet-chart={chart.id}
      onPointerDown={(e) => hold(e, 0, 0)} onClick={() => c.pickChart(chart.id)} onFocus={(e) => e.target === e.currentTarget && c.pickChart(chart.id)} onKeyDown={onKey}
      onPointerEnter={() => setOver(true)} onPointerLeave={() => setOver(false)}
      sx={{
        boxSizing: 'border-box', position: 'absolute', left: now.x + from.x, top: now.y + from.y, width: now.w, height: now.h, pointerEvents: 'auto', cursor: own ? 'move' : 'default', touchAction: picked && own ? 'none' : 'pan-x pan-y',
        display: 'flex', flexDirection: 'column', px: 1, pb: 1, pt: 0.5, border: 1, borderColor: picked ? 'primary.main' : 'divider', borderRadius: 1, outline: 'none', '&:focus-visible': { boxShadow: 4 }, zIndex: picked ? 1 : 0,
      }}>
      <Stack direction="row" sx={{ alignItems: 'center', minHeight: compact && tools ? TOUCH : 32, flexShrink: 0 }}>
        <Title key={title} c={c} chart={chart} shown={title} edited={tools && picked} />
        {tools && (
          <Stack direction="row" role="toolbar" aria-label="Chart" onPointerDown={(e) => e.stopPropagation()} sx={{ flexShrink: 0 }}>
            {wide && <Kinds c={c} chart={chart} />}
            <Tool title="Change what it shows" onClick={() => setAsked(true)}><TuneIcon fontSize="small" /></Tool>
            <Tool title="Delete the chart" onClick={() => {
              c.removeChart(chart.id)
              onLeave()
            }}><DeleteOutlineIcon fontSize="small" /></Tool>
          </Stack>
        )}
      </Stack>
      <Box sx={{ flex: 1, minHeight: 0, position: 'relative' }}>
        {f?.series.length ? <Picture f={f} kind={chart.kind} still={!!held} /> : (
          <Stack sx={{ height: '100%', alignItems: 'center', justifyContent: 'center', textAlign: 'center', gap: 0.5 }}>
            <Typography variant="body2" color="text.secondary">{f ? `There are no numbers in ${cellsText(c.w, c.sheet, chart)}` : 'The cells this chart showed were deleted'}</Typography>
            {own && <Button size="small" onPointerDown={(e) => e.stopPropagation()} onClick={() => setAsked(true)} sx={{ textTransform: 'none' }}>Choose the cells</Button>}
          </Stack>
        )}
      </Box>
      {f && <Told f={f} kind={chart.kind} />}
      {picked && own && handles.map(([x, y, cursor]) => (compact && (x !== 1 || y !== 1) ? null : (
        <Box key={`${x}${y}`} aria-hidden data-side={`${x},${y}`} onPointerDown={(e) => {
          e.stopPropagation()
          hold(e, x, y)
        }} sx={{
          position: 'absolute', cursor: `${cursor}-resize`, touchAction: 'none', display: 'grid', placeItems: 'center',
          ...(compact ? { width: TOUCH, height: TOUCH, right: -10, bottom: -10 } : {
            width: x ? 12 : 'calc(100% - 24px)', height: y ? 12 : 'calc(100% - 24px)',
            left: x < 0 ? -4 : x > 0 ? undefined : 12, right: x > 0 ? -4 : undefined, top: y < 0 ? -4 : y > 0 ? undefined : 12, bottom: y > 0 ? -4 : undefined,
          }),
        }}>
          <Box sx={{ width: 8, height: 8, bgcolor: 'primary.main', border: 1, borderColor: 'background.paper' }} />
        </Box>
      )))}
      <Popover open={asked} anchorEl={() => self.current!} onClose={() => setAsked(false)} disableRestoreFocus slotProps={{ transition: { onExited: () => self.current?.focus({ preventScroll: true }) } }}
        anchorOrigin={{ vertical: 'top', horizontal: 'right' }} transformOrigin={{ vertical: 'top', horizontal: 'left' }}>
        <Settings c={c} chart={chart} kinds={!wide} />
      </Popover>
    </Paper>
  )
}

function Tool({ title, active, onClick, children }: { title: string; active?: boolean; onClick(): void; children: ReactNode }) {
  const compact = useCompact()
  return (
    <Tooltip title={title}>
      <IconButton size="small" aria-label={title} aria-pressed={active} color={active ? 'primary' : 'default'} onClick={onClick} sx={{ borderRadius: 1, p: 0.5, ...(active ? { bgcolor: 'action.selected' } : {}), ...(compact ? { width: TOUCH, height: TOUCH } : {}) }}>{children}</IconButton>
    </Tooltip>
  )
}

function Kinds({ c, chart }: { c: SheetController; chart: SheetChart }) {
  return chartKinds.map((k) => {
    const { name, Icon } = kinds[k]
    return <Tool key={k} title={name} active={chart.kind === k} onClick={() => c.changeChart(chart.id, { kind: k })}><Icon fontSize="small" /></Tool>
  })
}

// Its title, which is typed over where it stands
function Title({ c, chart, shown, edited }: { c: SheetController; chart: SheetChart; shown: string; edited: boolean }) {
  const [text, setText] = useState(shown)
  if (!edited) return <Typography variant="subtitle2" noWrap sx={{ flex: 1, minWidth: 0, px: 0.5 }}>{shown}</Typography>
  const done = () => text.trim() !== shown && c.changeChart(chart.id, { title: text })
  return (
    <InputBase value={text} placeholder="Title" onChange={(e) => setText(e.target.value)} onBlur={done} onPointerDown={(e) => e.stopPropagation()}
      onKeyDown={(e) => {
        if (e.key === 'Escape') setText(shown)
        if (e.key !== 'Enter') return
        done()
        e.currentTarget.closest<HTMLElement>('[data-sheet-chart]')?.focus({ preventScroll: true })
      }}
      inputProps={{ 'aria-label': 'The chart’s title', maxLength: 200 }}
      sx={{ flex: 1, minWidth: 0, typography: 'subtitle2', '& input': { px: 0.5, py: 0.25, borderRadius: 0.5, textOverflow: 'ellipsis', userSelect: 'text', WebkitUserSelect: 'text', '&:hover, &:focus': { bgcolor: 'action.hover' } } }} />
  )
}

function Settings({ c, chart, kinds: showKinds }: { c: SheetController; chart: SheetChart; kinds: boolean }) {
  const now = cellsText(c.w, c.sheet, chart)
  const [text, setText] = useState<string>()
  const [wrong, setWrong] = useState(false)
  const take = () => {
    if (text === undefined || text === now) return setText(undefined)
    const ok = c.chartFrom(chart.id, text)
    setWrong(!ok)
    if (ok) setText(undefined)
  }
  const names = (what: 'firstRow' | 'firstCol', label: string) => (
    <FormControlLabel control={<Checkbox size="small" checked={chart[what]} onChange={(e) => c.changeChart(chart.id, { [what]: e.target.checked })} />} label={<Typography variant="body2">{label}</Typography>} />
  )
  return (
    <Stack sx={{ p: 2, gap: 1, width: 280 }}>
      {showKinds && <Stack direction="row" role="group" aria-label="Kind of chart" sx={{ justifyContent: 'space-between' }}><Kinds c={c} chart={chart} /></Stack>}
      <TextField size="small" label="Cells" autoFocus value={text ?? now} error={wrong} helperText={wrong ? 'Type cells such as A1:C13' : undefined} slotProps={{ htmlInput: { spellCheck: false } }}
        onChange={(e) => {
          setText(e.target.value)
          setWrong(false)
        }} onBlur={take} onKeyDown={(e) => e.key === 'Enter' && take()} sx={{ mb: 0.5 }} />
      {names('firstRow', 'The first row is names')}
      {names('firstCol', 'The first column is names')}
      <Button size="small" startIcon={<SwapHorizIcon />} onClick={() => c.changeChart(chart.id, { by: chart.by === 'cols' ? 'rows' : 'cols' })} sx={{ textTransform: 'none', alignSelf: 'flex-start' }}>Swap rows and columns</Button>
    </Stack>
  )
}

const Picture = memo(function Picture({ f, kind, still }: { f: ChartFigures; kind: ChartKind; still: boolean }) {
  const d = useMemo(() => drawingOf(f, kind), [f, kind])
  const format = d.series[0]?.format
  const notes = [
    ...(f.left ? [`The first ${f.names.length} of ${f.names.length + f.left} are shown`] : []),
    ...(d.below ? ['Amounts below zero are not in a pie'] : []),
    ...(kind === 'pie' && f.series.length > 1 ? [`A pie shows one: ${f.series[0].label}`] : []),
  ]
  return (
    <Stack sx={{ height: '100%' }}>
      <Box sx={{ flex: 1, minHeight: 0 }}>
        <Suspense fallback={null}>
          <ChartPicture kind={kind} series={d.series} data={d.data} slices={d.slices} still={still} small legend={kind === 'pie' || d.series.length > 1}
            xLabel={(x) => (x === otherKey ? 'Other' : (f.names[Number(x)] ?? ''))}
            fmt={(v, s) => chartNumber(v, s === undefined ? format : d.series.find((o) => o.key === s)?.format)}
            axisFmt={(v) => chartNumber(v, format, true)} />
        </Suspense>
      </Box>
      {notes.map((n) => <Typography key={n} variant="caption" color="text.secondary" noWrap>{n}</Typography>)}
    </Stack>
  )
})

// The same figures for a screen reader
const Told = memo(function Told({ f, kind }: { f: ChartFigures; kind: ChartKind }) {
  return (
    <Box sx={{ position: 'absolute', width: '1px', height: '1px', overflow: 'hidden', clipPath: 'inset(50%)', whiteSpace: 'nowrap' }}>
      <table>
        <caption>{`${kinds[kind].name}${f.title ? `: ${f.title}` : ''}`}</caption>
        <thead><tr><td />{f.series.map((s, i) => <th key={i} scope="col">{s.label}</th>)}</tr></thead>
        <tbody>
          {f.names.map((n, i) => <tr key={i}><th scope="row">{n}</th>{f.series.map((s, k) => <td key={k}>{s.values[i] === null ? '' : chartNumber(s.values[i]!, s.format)}</td>)}</tr>)}
        </tbody>
      </table>
    </Box>
  )
})
