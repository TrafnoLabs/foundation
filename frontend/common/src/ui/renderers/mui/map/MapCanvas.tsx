// map.canvas (forge 81b-5): a map drawn on the server, with its places,
// lines and names to take hold of drawn over it. Each gesture is one edit,
// sent to the page and shown here until the picture that has it comes; the
// map itself is only ever the server's.

import { Box, Button, IconButton, Paper, Slider, Stack, TextField, ToggleButton, ToggleButtonGroup, Tooltip, Typography } from '@mui/material'
import AddIcon from '@mui/icons-material/Add'
import DownloadIcon from '@mui/icons-material/Download'
import FenceIcon from '@mui/icons-material/Fence'
import ForestIcon from '@mui/icons-material/Forest'
import GrassIcon from '@mui/icons-material/Grass'
import OpenWithIcon from '@mui/icons-material/OpenWith'
import PublicIcon from '@mui/icons-material/Public'
import PushPinIcon from '@mui/icons-material/PushPinOutlined'
import RemoveIcon from '@mui/icons-material/Remove'
import RouteIcon from '@mui/icons-material/Route'
import SailingIcon from '@mui/icons-material/Sailing'
import StraightenIcon from '@mui/icons-material/Straighten'
import TerrainIcon from '@mui/icons-material/Terrain'
import TitleIcon from '@mui/icons-material/Title'
import WavesIcon from '@mui/icons-material/Waves'
import { useEffect, useRef, useState, type KeyboardEvent, type PointerEvent, type ReactNode } from 'react'
import { log } from '../../../../logging/index.ts'
import { useCompact } from '../../../compact.ts'
import type { RendererProps } from '../../../points.ts'
import {
  brushes, circlesOf, clampView, drawn, far, fileName, kept, kmText, length, lines, linesOf, onMap, PAPER, placesOf, pointsOf, regionsOf, scaleFor, stopsOf, whole, withPicture, zoomed,
  type Edit, type Place, type Point, type Tool, type View,
} from './mapLogic.ts'

// How long a gesture is shown while no picture has it: a change that was
// refused goes away again
const HOLD = 6000

const tools: { id: Tool; title: string; icon: ReactNode; land?: boolean }[] = [
  { id: 'move', title: 'Choose and move places', icon: <OpenWithIcon fontSize="small" /> },
  { id: 'land', title: 'Raise land', icon: <PublicIcon fontSize="small" />, land: true },
  { id: 'sea', title: 'Cut in the sea', icon: <SailingIcon fontSize="small" />, land: true },
  { id: 'hills', title: 'Raise hills', icon: <TerrainIcon fontSize="small" />, land: true },
  { id: 'plain', title: 'Make it flat and bare', icon: <GrassIcon fontSize="small" />, land: true },
  { id: 'trees', title: 'Grow a wood', icon: <ForestIcon fontSize="small" />, land: true },
  { id: 'river', title: 'Draw a river', icon: <WavesIcon fontSize="small" /> },
  { id: 'road', title: 'Draw a road', icon: <RouteIcon fontSize="small" /> },
  { id: 'border', title: 'Draw a border', icon: <FenceIcon fontSize="small" /> },
  { id: 'region', title: 'Name a region', icon: <TitleIcon fontSize="small" /> },
  { id: 'measure', title: 'Measure, or set the scale', icon: <StraightenIcon fontSize="small" /> },
  { id: 'keep', title: 'Mark a part to keep when the map is drawn again', icon: <PushPinIcon fontSize="small" />, land: true },
]

const hints: Partial<Record<Tool, string>> = {
  region: 'Type a name, then press where it goes.',
  measure: 'Draw a line between two places.',
  keep: 'Draw from the middle out. Press a marked part to unmark it.',
}

const isBrush = (t: Tool) => (brushes as readonly string[]).includes(t)
const isLine = (t: Tool) => (lines as readonly string[]).includes(t)
const units = (p: Point) => `${p[0] * PAPER} ${p[1] * PAPER}`
const pathOf = (points: Point[]) => (points.length === 1 ? `M${units(points[0])}h.01` : `M${points.map(units).join('L')}`)

// usePictured is the SVG as an address an image shows, with the author's
// own picture put in; the one before it stays until the next is ready.
function usePictured(svg: string, picture: string): { src: string; text: string } {
  const [shown, setShown] = useState({ src: '', text: '' })
  const cache = useRef({ picture: '', data: '' })
  useEffect(() => {
    let gone = false
    const show = async () => {
      let text = svg
      if (picture && svg.includes('<image')) {
        if (cache.current.picture !== picture) {
          const blob = await (await fetch(picture)).blob()
          const data = await new Promise<string>((done, fail) => {
            const r = new FileReader()
            r.onload = () => done(String(r.result))
            r.onerror = () => fail(r.error)
            r.readAsDataURL(blob)
          })
          cache.current = { picture, data }
        }
        text = withPicture(svg, picture, cache.current.data)
      }
      const src = URL.createObjectURL(new Blob([text], { type: 'image/svg+xml' }))
      const img = new Image()
      img.src = src
      await img.decode().catch(() => undefined)
      if (gone) URL.revokeObjectURL(src)
      else setShown({ src, text })
    }
    if (svg) show().catch((err: unknown) => log.In('ui').Tags('map').fromError(err).warn('the map cannot be shown'))
    return () => {
      gone = true
    }
  }, [svg, picture])
  useEffect(() => () => URL.revokeObjectURL(shown.src), [shown.src])
  return shown
}

function save(blob: Blob, name: string) {
  const a = document.createElement('a')
  a.href = URL.createObjectURL(blob)
  a.download = name
  a.click()
  setTimeout(() => URL.revokeObjectURL(a.href), 1000)
}

async function savePng(src: string, tall: number, name: string) {
  const img = new Image()
  img.src = src
  await img.decode()
  const canvas = document.createElement('canvas')
  canvas.width = PAPER * 2
  canvas.height = PAPER * 2 * tall
  canvas.getContext('2d')?.drawImage(img, 0, 0, canvas.width, canvas.height)
  canvas.toBlob((blob) => blob && save(blob, name), 'image/png')
}

interface Drag {
  tool: Tool | 'pan' | 'put'
  id?: string // the place taken hold of
  from: Point
  points: Point[]
  view: View
  start: [number, number] // on the screen
  moved: boolean
}

export default function MapCanvas(p: RendererProps) {
  const compact = useCompact()
  const svg = String(p.props.svg ?? '')
  const tall = typeof p.props.tall === 'number' && p.props.tall > 0 ? p.props.tall : 0.75
  const width = typeof p.props.width === 'number' ? p.props.width : 0
  const ink = { text: '#22303a', halo: '#ffffff', road: '#9a5b34', ...(p.props.ink as object) }
  const places = placesOf(p.props.places)
  const editable = p.props.editable === true
  const put = String(p.props.put ?? '')
  const keep = circlesOf(p.props.keep)
  const path = pointsOf(p.props.path)
  const selected = String(p.props.selected ?? '')
  const download = String(p.props.download ?? '')
  const shown = usePictured(svg, String(p.props.picture ?? ''))

  const [tool, setTool] = useState<Tool>('move')
  const [radius, setRadius] = useState(0.04)
  const [name, setName] = useState('')
  const [view, setView] = useState(whole)
  const [drag, setDrag] = useState<Drag>()
  const [measured, setMeasured] = useState<Point[]>([])
  const [km, setKm] = useState('')
  // What was done here and no picture has yet
  const [waiting, setWaiting] = useState<{ edit: Edit; at: number }[]>([])
  const [seen, setSeen] = useState(p.props.places)
  const [seenSvg, setSeenSvg] = useState(shown.src)
  if (seen !== p.props.places || seenSvg !== shown.src) {
    setSeen(p.props.places)
    setSeenSvg(shown.src)
    setWaiting(waiting.filter((w) => (w.edit.kind === 'place' ? seen === p.props.places : seenSvg === shown.src)))
  }
  const oldest = waiting[0]?.at
  useEffect(() => {
    if (oldest === undefined) return
    const t = setTimeout(() => setWaiting((w) => w.filter((x) => x.at !== oldest)), Math.max(0, oldest + HOLD - Date.now()))
    return () => clearTimeout(t)
  }, [oldest])
  const sheet = useRef<SVGSVGElement>(null)
  const nudge = useRef<{ id: string; at: Point; timer: number } | undefined>(undefined)

  const send = (edit: Edit) => {
    setWaiting((w) => [...w, { edit, at: Date.now() }])
    p.emit('edit', { edits: [edit] })
  }
  const placeAt = (q: Place): Point => {
    if (drag?.id === q.id && drag.moved) return drag.points[drag.points.length - 1]
    const w = waiting.findLast((x) => x.edit.kind === 'place' && (x.edit.of as string[])[0] === q.id)
    return w ? (w.edit.at as Point) : q.at
  }
  const pointOf = (e: { clientX: number; clientY: number }): Point => {
    const r = sheet.current!.getBoundingClientRect()
    return onMap([(e.clientX - r.left) / r.width, (e.clientY - r.top) / r.width], tall)
  }

  const down = (e: PointerEvent, id?: string) => {
    if (e.button !== 0) return
    e.stopPropagation()
    sheet.current?.setPointerCapture(e.pointerId)
    const at = pointOf(e)
    const what = put && editable ? 'put' : editable && tool !== 'move' ? tool : id ? 'move' : 'pan'
    setDrag({ tool: what, id: what === 'move' ? id : undefined, from: at, points: [at], view, start: [e.clientX, e.clientY], moved: false })
  }
  const move = (e: PointerEvent) => {
    if (!drag) return
    const moved = drag.moved || Math.hypot(e.clientX - drag.start[0], e.clientY - drag.start[1]) > 4
    if (drag.tool === 'pan') {
      const w = sheet.current!.getBoundingClientRect().width / view.zoom
      setView(clampView({ zoom: drag.view.zoom, x: drag.view.x - (e.clientX - drag.start[0]) / w, y: drag.view.y - (e.clientY - drag.start[1]) / w }, tall))
      setDrag({ ...drag, moved })
      return
    }
    setDrag({ ...drag, moved, points: drag.tool === 'measure' || drag.tool === 'keep' || drag.id ? [drag.from, pointOf(e)] : [...drag.points, pointOf(e)] })
  }
  const up = () => {
    if (!drag) return
    setDrag(undefined)
    const last = drag.points[drag.points.length - 1]
    switch (drag.tool) {
      case 'pan':
        if (!drag.moved) p.emit('select', { id: '', kind: '' })
        return
      case 'put':
        p.emit('put', { at: last })
        return
      case 'move':
        if (!drag.moved) p.emit('select', { id: drag.id, kind: 'place' })
        else if (editable) send({ kind: 'place', of: [drag.id], at: last })
        return
      case 'measure':
        setMeasured(length(drag.points) > 0.005 ? drag.points : [])
        setKm('')
        return
      case 'keep':
        p.emit('keep', { keep: kept(keep, drag.from, last) })
        return
      default: {
        const edit = drawn(drag.tool, drag.points, radius, name)
        if (edit) {
          send(edit)
          if (edit.name) setName('')
        }
      }
    }
  }
  const keys = (e: KeyboardEvent) => {
    if ((e.target as HTMLElement).tagName === 'INPUT') return
    const key = e.key.toLowerCase()
    if ((e.ctrlKey || e.metaKey) && (key === 'z' || key === 'y')) {
      e.preventDefault()
      p.emit(key === 'y' || e.shiftKey ? 'redo' : 'undo')
    }
    if (key === 'escape') {
      setDrag(undefined)
      setMeasured([])
      setTool('move')
    }
  }
  // Arrows move a place a little at a time, sent once they stop
  const placeKeys = (e: KeyboardEvent, q: Place) => {
    if (e.key === 'Enter' || e.key === ' ') {
      e.preventDefault()
      p.emit(e.key === 'Enter' && selected === q.id && q.inside ? 'open' : 'select', { id: q.id, kind: 'place' })
      return
    }
    const by = { ArrowLeft: [-1, 0], ArrowRight: [1, 0], ArrowUp: [0, -1], ArrowDown: [0, 1] }[e.key]
    if (!by || !editable) return
    e.preventDefault()
    const was = nudge.current?.id === q.id ? nudge.current.at : placeAt(q)
    const at = onMap([was[0] + by[0] * 0.005, was[1] + by[1] * 0.005], tall)
    window.clearTimeout(nudge.current?.timer)
    const edit = { kind: 'place', of: [q.id], at }
    setWaiting((w) => [...w.filter((x) => x.edit.kind !== 'place' || (x.edit.of as string[])[0] !== q.id), { edit, at: Date.now() }])
    nudge.current = {
      id: q.id, at,
      timer: window.setTimeout(() => {
        nudge.current = undefined
        p.emit('edit', { edits: [edit] })
      }, 700),
    }
  }

  const less = view.zoom ** 0.6 // names grow less than the map does
  const centre: Point = [(view.x + 0.5) / view.zoom, (view.y + tall / 2) / view.zoom]
  const strokeOf = (e: Edit) =>
    e.kind === 'brush'
      ? { stroke: { land: '#c9a35b', sea: '#4a86a8', hills: '#7a5a3a', plain: '#d8c88a', trees: '#5e7d3a' }[String(e.brush)], strokeWidth: Number(e.radius) * 2 * PAPER, opacity: 0.4 }
      : { stroke: { river: '#4a86a8', road: ink.road, border: '#a0524a' }[String(e.line)], strokeWidth: 5, opacity: 0.9 }
  const drawing = drag && (isBrush(drag.tool as Tool) || isLine(drag.tool as Tool))
    ? isBrush(drag.tool as Tool) ? { kind: 'brush', brush: drag.tool, points: drag.points, radius } : { kind: 'line', line: drag.tool, points: drag.points }
    : undefined
  const strokes = [...waiting.map((w) => w.edit), ...(drawing ? [drawing as Edit] : [])].filter((e) => e.kind === 'brush' || e.kind === 'line')
  const ruler = drag?.tool === 'measure' ? drag.points : measured
  const circle = drag?.tool === 'keep' ? [...keep, { at: drag.from, radius: far(drag.from, drag.points[drag.points.length - 1]) }] : keep
  const label = String(p.props.label ?? 'Map')
  const height = typeof p.props.height === 'number' ? p.props.height : undefined
  const cursor = put || (editable && tool !== 'move') ? 'crosshair' : view.zoom > 1 ? 'grab' : 'default'

  return (
    <Stack spacing={1} sx={{ minWidth: 0, width: '100%', maxWidth: height ? height / tall : undefined, ...(p.props.sx as object) }} onKeyDown={keys}>
      {editable && (
        <Stack direction="row" useFlexGap sx={{ flexWrap: 'wrap', gap: 1, alignItems: 'center' }} data-guide="map-tools">
          <ToggleButtonGroup exclusive size={compact ? 'medium' : 'small'} value={tool} onChange={(_, v: Tool | null) => { setTool(v ?? 'move'); setMeasured([]) }} aria-label="Tools" sx={{ flexWrap: 'wrap' }}>
            {tools.filter((t) => !t.land || p.props.blank !== true).map((t) => (
              <ToggleButton key={t.id} value={t.id} aria-label={t.title} title={t.title}>{t.icon}</ToggleButton>
            ))}
          </ToggleButtonGroup>
          {isBrush(tool) && (
            <Slider size="small" min={0.01} max={0.15} step={0.005} value={radius} onChange={(_, v) => setRadius(v as number)} aria-label="How wide the brush is" sx={{ width: 120, mx: 1 }} />
          )}
          {(isLine(tool) || tool === 'region') && (
            <TextField size="small" value={name} onChange={(e) => setName(e.target.value)} label={tool === 'region' ? 'Name' : 'Name, if it has one'} sx={{ width: 200 }} slotProps={{ htmlInput: { maxLength: 80 } }} />
          )}
          {hints[tool] && <Typography variant="body2" color="text.secondary">{hints[tool]}</Typography>}
        </Stack>
      )}
      {put && <Typography variant="body2" role="status">Press where on the map {put} is.</Typography>}
      <Box
        role="group" aria-label={label}
        sx={{ position: 'relative', width: '100%', aspectRatio: `${1 / tall}`, overflow: 'hidden', borderRadius: 1, border: 1, borderColor: 'divider', bgcolor: ink.halo }}
        onWheel={(e) => {
          if (e.ctrlKey || e.metaKey) setView(zoomed(view, e.deltaY < 0 ? 1.2 : 1 / 1.2, pointOf(e), tall))
        }}
      >
        <Box sx={{ position: 'absolute' }} style={{ width: `${view.zoom * 100}%`, height: `${view.zoom * 100}%`, left: `${-view.x * 100}%`, top: `${(-view.y / tall) * 100}%` }}>
          {shown.src && <img src={shown.src} alt="" draggable={false} style={{ position: 'absolute', width: '100%', height: '100%', display: 'block' }} />}
          <svg
            ref={sheet} viewBox={`0 0 ${PAPER} ${PAPER * tall}`} fontFamily="Georgia, 'Times New Roman', serif"
            style={{ position: 'absolute', inset: 0, width: '100%', height: '100%', touchAction: view.zoom > 1 || editable ? 'none' : 'manipulation', cursor, userSelect: 'none' }}
            onPointerDown={(e) => down(e)} onPointerMove={move} onPointerUp={up} onPointerCancel={() => setDrag(undefined)}
          >
            {strokes.map((e, i) => (
              <path key={i} d={pathOf(e.points as Point[])} fill="none" strokeLinecap="round" strokeLinejoin="round" {...strokeOf(e)} />
            ))}
            {waiting.filter((w) => w.edit.kind === 'region').map((w) => (
              <text key={w.at} x={(w.edit.at as Point)[0] * PAPER} y={(w.edit.at as Point)[1] * PAPER} fontSize={36} textAnchor="middle" fill={ink.text} opacity={0.6}>{String(w.edit.name).toUpperCase()}</text>
            ))}
            {linesOf(p.props.lines).map((l) => (
              <path
                key={l.id} d={pathOf(l.points)} fill="none" stroke={l.id === selected ? '#d9822b' : 'transparent'} strokeOpacity={0.55} strokeWidth={14} strokeLinecap="round" strokeLinejoin="round"
                pointerEvents={tool === 'move' && !put ? 'stroke' : 'none'} style={{ cursor: 'pointer' }}
                onPointerDown={(e) => { e.stopPropagation(); p.emit('select', { id: l.id, kind: 'line' }) }}
              ><title>{l.label}</title></path>
            ))}
            {regionsOf(p.props.regions).map((r) => (
              <circle
                key={r.id} cx={r.at[0] * PAPER} cy={r.at[1] * PAPER - 10} r={46} fill={r.id === selected ? '#d9822b' : 'transparent'} fillOpacity={0.3}
                pointerEvents={tool === 'move' && !put ? 'all' : 'none'} style={{ cursor: 'pointer' }}
                onPointerDown={(e) => { e.stopPropagation(); p.emit('select', { id: r.id, kind: 'region' }) }}
              ><title>{r.name}</title></circle>
            ))}
            {circle.map((c, i) => (
              <circle key={i} cx={c.at[0] * PAPER} cy={c.at[1] * PAPER} r={c.radius * PAPER} fill="#d9822b" fillOpacity={0.12} stroke="#d9822b" strokeWidth={4} strokeDasharray="10 8" pointerEvents="none" />
            ))}
            {path.length > 1 && <path d={pathOf(path)} fill="none" stroke="#c2410c" strokeWidth={6 / less} strokeDasharray={`${16 / less} ${10 / less}`} strokeLinecap="round" strokeLinejoin="round" pointerEvents="none" />}
            {ruler.length > 1 && (
              <g pointerEvents="none">
                <path d={pathOf(ruler)} stroke="#1d4ed8" strokeWidth={5 / less} />
                {ruler.map((r, i) => <circle key={i} cx={r[0] * PAPER} cy={r[1] * PAPER} r={9 / less} fill="#1d4ed8" />)}
              </g>
            )}
            {places.map((q) => {
              const at = placeAt(q)
              const on = q.id === selected
              const x = at[0] * PAPER
              const y = at[1] * PAPER
              const words = 26 / less
              return (
                <g
                  key={q.id} tabIndex={0} role="button" aria-label={q.title} aria-pressed={on} style={{ cursor: tool === 'move' ? 'pointer' : undefined, outline: 'none' }} pointerEvents={tool === 'move' && !put ? 'all' : 'none'}
                  onPointerDown={(e) => down(e, q.id)} onDoubleClick={() => p.emit('open', { id: q.id })} onKeyDown={(e) => placeKeys(e, q)}
                >
                  <circle cx={x} cy={y} r={20 / less} fill={on ? '#d9822b' : 'transparent'} fillOpacity={0.45} />
                  {q.mark === 'square' && <rect x={x - 6 / less} y={y - 6 / less} width={12 / less} height={12 / less} fill={ink.halo} stroke={ink.text} strokeWidth={2 / less} />}
                  {q.mark === 'ring' && <><circle cx={x} cy={y} r={8 / less} fill="none" stroke={ink.text} strokeWidth={2.5 / less} /><circle cx={x} cy={y} r={3 / less} fill={ink.text} /></>}
                  {q.mark === 'dot' && <circle cx={x} cy={y} r={6 / less} fill={ink.text} stroke={ink.halo} strokeWidth={2 / less} />}
                  <text
                    x={x + ((q.text[0] - q.at[0]) * PAPER) / less} y={y + ((q.text[1] - q.at[1]) * PAPER) / less} fontSize={words} textAnchor={q.side} fill={ink.text} stroke={ink.halo} strokeWidth={5 / less} strokeLinejoin="round" paintOrder="stroke"
                    fontStyle={q.mark === 'none' ? 'italic' : undefined} fontWeight={on ? 700 : undefined} textDecoration={q.inside ? 'underline' : undefined}
                  >{q.title}</text>
                </g>
              )
            })}
            {stopsOf(p.props.stops).map((s) => (
              <g key={s.n} pointerEvents="none">
                <circle cx={s.at[0] * PAPER - 20 / less} cy={s.at[1] * PAPER - 20 / less - ((s.n - 1) % 3) * (24 / less)} r={13 / less} fill="#c2410c" />
                <text x={s.at[0] * PAPER - 20 / less} y={s.at[1] * PAPER - 14.5 / less - ((s.n - 1) % 3) * (24 / less)} fontSize={16 / less} textAnchor="middle" fill="#fff" fontFamily="sans-serif">{s.n}</text>
              </g>
            ))}
          </svg>
        </Box>
        <Paper elevation={2} sx={{ position: 'absolute', right: 8, top: 8, display: 'flex', borderRadius: 2 }}>
          <Tooltip title="Smaller"><span><IconButton size={compact ? 'medium' : 'small'} aria-label="Smaller" disabled={view.zoom <= 1} onClick={() => setView(zoomed(view, 1 / 1.5, centre, tall))}><RemoveIcon fontSize="small" /></IconButton></span></Tooltip>
          <Tooltip title="Larger"><span><IconButton size={compact ? 'medium' : 'small'} aria-label="Larger" disabled={view.zoom >= 8} onClick={() => setView(zoomed(view, 1.5, centre, tall))}><AddIcon fontSize="small" /></IconButton></span></Tooltip>
        </Paper>
      </Box>
      {ruler.length > 1 && !drag && (
        <Stack direction="row" useFlexGap sx={{ flexWrap: 'wrap', gap: 1, alignItems: 'center' }}>
          <Typography variant="body2">That line is {kmText(length(ruler) * width)} long.</Typography>
          <TextField size="small" type="number" label="It should be, km" value={km} onChange={(e) => setKm(e.target.value)} sx={{ width: 160 }} />
          <Button
            variant="outlined" size="small" disabled={!scaleFor(ruler, Number(km))}
            onClick={() => { send({ kind: 'set', width: scaleFor(ruler, Number(km)) }); setMeasured([]); setTool('move') }}
          >Set the scale</Button>
        </Stack>
      )}
      {download && shown.src && (
        <Stack direction="row" spacing={1}>
          <Button size="small" startIcon={<DownloadIcon />} onClick={() => void savePng(shown.src, tall, fileName(download, 'png'))}>Save as PNG</Button>
          <Button size="small" startIcon={<DownloadIcon />} onClick={() => save(new Blob([shown.text], { type: 'image/svg+xml' }), fileName(download, 'svg'))}>Save as SVG</Button>
        </Stack>
      )}
    </Stack>
  )
}
