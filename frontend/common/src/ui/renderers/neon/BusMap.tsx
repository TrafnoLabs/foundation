// mui.busMap (forge 72c-1): a deployment live, as it really is joined: its
// message bus a glowing line, every part on it by a line of its own, what
// is reached beside the bus on a thin rail. Pulses travel at the rate of the
// messages measured; a part that is down is dark, outlined in red, and its
// line broken. mui.busDiagram (23e-5b) draws one machine's containers and
// their work; this draws how parts talk.

import { useEffect, useMemo, useRef } from 'react'
import { Box, ButtonBase, alpha, useTheme } from '@mui/material'
import type { RendererProps } from '../../points.ts'
import { useCompact } from '../../compact.ts'
import { NamedIcon } from '../mui/icons.tsx'
import { along, layoutOf, lengthOf, mapNodes, pulsesFor, type MapNode, type Pt, type Rect } from './busLayout.ts'
import { brackets, colorOf, lookOf, outline, stateOfTone, type Look } from './look.ts'
import { useBox, useStill } from './useBox.ts'

const path = (at: Pt[]) => at.map((p, i) => `${i ? 'L' : 'M'}${p[0]} ${p[1]}`).join('')

export default function BusMap(p: RendererProps) {
  const theme = useTheme()
  const look = lookOf(theme.palette.mode)
  const compact = useCompact()
  const still = useStill()
  const { ref, size, seen } = useBox<HTMLDivElement>()
  const canvas = useRef<HTMLCanvasElement>(null)
  const nodes = useMemo(() => mapNodes(p.props.nodes), [p.props.nodes])
  const bus = useMemo(() => mapNodes([p.props.bus])[0], [p.props.bus])
  const links = useMemo(() => (Array.isArray(p.props.links) ? p.props.links : []).map((l) => ({ from: String(l?.from ?? ''), to: String(l?.to ?? ''), rate: Number(l?.rate) || 0 })), [p.props.links])
  const small = compact || (size.w > 0 && size.w < 620)
  const busState = stateOfTone(bus?.tone, bus?.word)
  const busUp = !!bus && (busState === 'fine' || busState === 'slow')
  const map = useMemo(() => layoutOf(Math.max(size.w, 280), nodes, links, busUp, small, Number(p.props.height) || 0), [size.w, nodes, links, busUp, small, p.props.height])

  // The pulses, drawn only while they can be seen. Their places live
  // through the figures that come every 15 seconds.
  const now = useRef({ map, look })
  useEffect(() => {
    now.current = { map, look }
  })
  const moving = seen && !still
  useEffect(() => {
    const c = canvas.current
    const ctx = c?.getContext('2d')
    if (!c || !ctx || !moving) return
    const scale = Math.min(window.devicePixelRatio || 1, 2)
    c.width = Math.round(map.w * scale)
    c.height = Math.round(map.h * scale)
    let sent: { way: string; done: number; back: boolean }[] = []
    const due = new Map<string, number>()
    let last = performance.now()
    let frame = 0
    const draw = (t: number) => {
      frame = requestAnimationFrame(draw)
      const passed = Math.min(0.1, (t - last) / 1000)
      last = t
      const { map: m, look: l } = now.current
      const ways = new Map(m.ways.map((w) => [`${w.from}>${w.to}`, w]))
      for (const [id, w] of ways) {
        if (!w.live) continue
        const next = (due.get(id) ?? Math.random()) - passed * pulsesFor(w.rate)
        if (next <= 0) sent.push({ way: id, done: 0, back: w.kind === 'bus' && Math.random() < 0.5 })
        due.set(id, next <= 0 ? next + 0.6 + Math.random() * 0.8 : next)
      }
      ctx.setTransform(scale, 0, 0, scale, 0, 0)
      ctx.clearRect(0, 0, m.w, m.h)
      ctx.lineCap = 'round'
      sent = sent.filter((s) => {
        const w = ways.get(s.way)
        if (!w || !w.live) return false
        const long = lengthOf(w.at)
        s.done += passed * 210
        if (s.done > long + 26) return false
        // A bright head with a tail behind it
        for (let i = 0; i < 6; i++) {
          const a = Math.max(0, Math.min(long, s.done - i * 4.5))
          const b = Math.max(0, Math.min(long, s.done - (i + 1) * 4.5))
          if (a === b) continue
          const [x1, y1] = along(w.at, s.back ? long - a : a)
          const [x2, y2] = along(w.at, s.back ? long - b : b)
          ctx.globalAlpha = (1 - i / 6) * 0.95
          ctx.strokeStyle = i === 0 && l.glow ? '#e9fcff' : l.frame
          ctx.lineWidth = i === 0 ? 3 : 2.4 - i * 0.25
          ctx.beginPath()
          ctx.moveTo(x1, y1)
          ctx.lineTo(x2, y2)
          ctx.stroke()
          if (i === 0 && l.glow) {
            ctx.strokeStyle = l.frame
            ctx.globalAlpha = 0.35
            ctx.lineWidth = 9
            ctx.stroke()
          }
        }
        return true
      })
      ctx.globalAlpha = 1
    }
    frame = requestAnimationFrame(draw)
    return () => {
      cancelAnimationFrame(frame)
      ctx.setTransform(1, 0, 0, 1, 0, 0)
      ctx.clearRect(0, 0, c.width, c.height)
    }
  }, [moving, map.w, map.h])

  const select = (id: string) => p.handles('select') && p.emit('select', { id })
  const busColor = colorOf(look, busState)
  const line = (d: string, color: string, live: boolean, wide: number, key: string) => (
    <g key={key} fill="none" stroke={color} strokeLinejoin="round">
      {look.glow > 0 && live && <path d={d} strokeWidth={wide * 6} opacity={0.07} />}
      {look.glow > 0 && live && <path d={d} strokeWidth={wide * 3} opacity={0.14} />}
      <path d={d} strokeWidth={wide} opacity={live ? 0.85 : 0.55} strokeDasharray={live ? undefined : '3 6'} />
    </g>
  )
  const id = `grid-${p.path.join('-').replace(/[^\w-]/g, '_')}`
  return (
    <Box ref={ref} role="group" aria-label={p.props.label ? String(p.props.label) : 'Map of the parts and what passes between them'} sx={{ position: 'relative', width: '100%', height: map.h, ...(p.props.sx as object) }}>
      <svg width={map.w} height={map.h} aria-hidden style={{ position: 'absolute', inset: 0, overflow: 'visible' }}>
        <defs>
          <pattern id={id} width="26" height="26" patternUnits="userSpaceOnUse"><path d="M26 .5H.5V26" fill="none" stroke={look.frame} strokeWidth="1" /></pattern>
          <radialGradient id={`${id}-fade`}><stop offset="0" stopColor="#fff" /><stop offset="1" stopColor="#000" /></radialGradient>
          <mask id={`${id}-mask`}><rect width={map.w} height={map.h} fill={`url(#${id}-fade)`} /></mask>
        </defs>
        <rect width={map.w} height={map.h} fill={`url(#${id})`} mask={`url(#${id}-mask)`} opacity={look.glow ? 0.13 : 0.08} />
        {map.rail && <path d={path(map.rail)} fill="none" stroke={theme.palette.text.secondary} strokeWidth={1} opacity={0.55} />}
        {map.ways.map((w) => {
          const n = nodes.find((x) => x.id === w.from)
          const to = nodes.find((x) => x.id === w.to)
          const worst = [n, to].map((x) => stateOfTone(x?.tone, x?.word)).find((s) => s === 'down' || s === 'noNews')
          return line(path(w.kind === 'bus' && w.at.length > 2 ? w.at.slice(0, 2) : w.at), w.kind === 'direct' ? (worst ? colorOf(look, worst) : theme.palette.text.secondary) : colorOf(look, worst ?? 'fine'), w.live, w.kind === 'direct' ? 1 : 1.5, `${w.from}>${w.to}`)
        })}
        {bus && line(path(map.bus), busColor, busUp, 2.5, 'bus')}
      </svg>
      <canvas ref={canvas} aria-hidden style={{ position: 'absolute', left: 0, top: 0, width: map.w, height: map.h, pointerEvents: 'none' }} />
      {bus && <Part n={bus} at={map.hub} look={look} hub onOpen={p.handles('select') ? () => select(bus.id) : undefined} />}
      {nodes.map((n) => map.boxes[n.id] && <Part key={n.id} n={n} at={map.boxes[n.id]} look={look} onOpen={p.handles('select') ? () => select(n.id) : undefined} />)}
    </Box>
  )
}

function Part({ n, at, look, hub, onOpen }: { n: MapNode; at: Rect; look: Look; hub?: boolean; onOpen?: () => void }) {
  const state = stateOfTone(n.tone, n.word)
  const color = colorOf(look, state)
  const lit = state === 'fine' || state === 'slow'
  const cut = hub ? 16 : 10
  return (
    <ButtonBase disabled={!onOpen} onClick={onOpen} aria-label={[n.label, n.word, n.caption, n.more].filter(Boolean).join(', ')} title={state === 'fine' ? undefined : n.caption}
      sx={{ position: 'absolute', left: at.x, top: at.y, width: at.w, height: at.h, display: 'block', textAlign: 'left', '&:hover path.edge, &:focus-visible path.edge': { opacity: 1 } }}>
      <svg width={at.w} height={at.h} aria-hidden style={{ position: 'absolute', inset: 0, overflow: 'visible' }}>
        <path d={outline(at.w, at.h, cut)} fill={look.ground} />
        <path d={outline(at.w, at.h, cut)} fill={alpha(color, state === 'down' ? 0.1 : lit ? (hub ? 0.14 : 0.07) : 0.03)} />
        <g fill="none" stroke={color} strokeLinejoin="round">
          {look.glow > 0 && lit && <path d={outline(at.w, at.h, cut)} strokeWidth={hub ? 10 : 7} opacity={0.09} />}
          <path className="edge" d={outline(at.w, at.h, cut)} strokeWidth={state === 'down' ? 2 : hub ? 1.5 : 1} opacity={state === 'fine' && !hub ? 0.6 : 0.95} strokeDasharray={state === 'noNews' ? '5 4' : undefined} />
          <path d={brackets(at.w, at.h, cut, 22)} strokeWidth={2} />
        </g>
      </svg>
      <Box sx={{ position: 'relative', height: '100%', px: 1.5, display: 'flex', alignItems: 'center', gap: 1.25, minWidth: 0, justifyContent: hub ? 'center' : undefined }}>
        {n.icon && <NamedIcon name={n.icon} sx={{ fontSize: hub ? 26 : 22, color }} />}
        <Box sx={{ minWidth: 0 }}>
          <Box sx={{ fontSize: hub ? 15 : 13.5, fontWeight: 600, lineHeight: 1.3, letterSpacing: hub ? '0.08em' : undefined, whiteSpace: 'nowrap', overflow: 'hidden', textOverflow: 'ellipsis' }}>
            {n.label}
            {state !== 'fine' && <Box component="span" sx={{ color, ml: 0.75, fontSize: 12 }}>{n.word}</Box>}
          </Box>
          {[n.caption, n.more].filter((t, i) => t || !i).map((text, i) => (
            <Box key={i} sx={{ fontSize: 12, lineHeight: 1.35, color: 'text.secondary', fontVariantNumeric: 'tabular-nums', whiteSpace: 'nowrap', overflow: 'hidden', textOverflow: 'ellipsis' }}>{text}</Box>
          ))}
        </Box>
      </Box>
    </ButtonBase>
  )
}
