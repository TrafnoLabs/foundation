import type { Lore, Loreful } from './Lore.ts'
import type { MapDef, MapPoint } from './Package.ts'

// A map of a game's world (forge 394g-1): its land read, the ways over it
// and the drawing of it, all alike wherever it is shown. Pure: the page that
// shows it is MapPage.ts.

// The grid the land is written down on, and the height of the water's edge
// on it (backend/features/game/story/Map.go)
export const MAP_W = 96
export const MAP_H = 72
export const TALL = MAP_H / MAP_W
const SEA = 64
const CELLS = MAP_W * MAP_H

export interface Land {
  height: Float64Array // 1 about the highest mountain's, 0 and under it water
  lake: Uint8Array
  wood: Uint8Array
}

// The land of a map; null for one that has none
export function landOf(m: MapDef): Land | null {
  if (!m.land) return null
  const land = bytes(m.land)
  if (land.length !== CELLS) return null
  const bits = (s?: string) => {
    const b = s ? bytes(s) : new Uint8Array(0)
    return Uint8Array.from({ length: CELLS }, (_, i) => ((b[i >> 3] ?? 0) >> (7 - (i & 7))) & 1)
  }
  return { height: Float64Array.from(land, (v) => (v <= SEA ? (v - SEA) / SEA : (v - SEA) / (255 - SEA))), lake: bits(m.lakes), wood: bits(m.woods) }
}

function bytes(base64: string): Uint8Array {
  return Uint8Array.from(atob(base64), (c) => c.charCodeAt(0))
}

// --- Ways over land ---

export type By = 'foot' | 'horse'

export interface Trip {
  days: number
  path: MapPoint[]
}

const WINDING = 1.25 // a way with no road, for each step in a straight line
const QUAY = 2 // cells of water a way may begin or end with: a place by the water may lie in one

// Finds the shortest ways over a map's land, as Story Desk does
// (backend/features/manuscript/worldmap/travel.go)
export class Ways {
  private readonly m: MapDef
  private readonly cost = new Float64Array(CELLS) // of a step over each cell; 0 cannot be crossed
  private readonly from = new Map<number, { far: Float64Array; came: Int32Array }>()

  constructor(m: MapDef) {
    this.m = m
    const land = landOf(m)
    for (let i = 0; i < CELLS; i++) {
      const wet = !!land && (land.height[i] <= 0 || !!land.lake[i])
      this.cost[i] = wet ? 0 : WINDING + 2.2 * Math.max(0, (land?.height[i] ?? 0) - 0.32) + (land?.wood[i] ? 0.15 : 0)
    }
    for (const l of m.lines ?? []) {
      if (l.line !== 'road') continue // over water it is a bridge, a causeway or a ferry
      for (const p of along(l.points, 0.4 / MAP_W)) this.cost[cellOf(p)] = 1
    }
  }

  // Null when there is no way over land
  trip(a: MapPoint, b: MapPoint, by: By): Trip | null {
    const start = cellOf(a)
    const end = cellOf(b)
    const { far, came } = this.spread(start)
    let last = end
    let least = far[end]
    if (!isFinite(least)) {
      for (let c = 0; c < CELLS; c++) {
        const d = near(c, end) ? far[c] + WINDING * Math.hypot((c % MAP_W) - (end % MAP_W), Math.floor(c / MAP_W) - Math.floor(end / MAP_W)) : Infinity
        if (d < least) [last, least] = [c, d]
      }
    }
    if (!isFinite(least)) return null
    const path: MapPoint[] = [b]
    for (let c = last; c !== start && c >= 0; c = came[c]) if (c !== end) path.push(middle(c))
    path.push(a)
    // steps in eight directions make a way about 4 in a hundred too long
    const km = Math.max((least / MAP_W) * 0.96, Math.hypot(a[0] - b[0], a[1] - b[1])) * this.m.width
    return { days: km / this.m.speeds[by], path: path.reverse() }
  }

  private spread(start: number): { far: Float64Array; came: Int32Array } {
    const known = this.from.get(start)
    if (known) return known
    const far = new Float64Array(CELLS).fill(Infinity)
    const came = new Int32Array(CELLS).fill(-1)
    const open = new Heap()
    far[start] = 0
    open.push(start, 0)
    for (let c = open.pop(); c; c = open.pop()) {
      if (c.at > far[c.cell]) continue
      const x = c.cell % MAP_W
      const y = Math.floor(c.cell / MAP_W)
      for (let dy = -1; dy <= 1; dy++) {
        for (let dx = -1; dx <= 1; dx++) {
          const [nx, ny] = [x + dx, y + dy]
          if ((!dx && !dy) || nx < 0 || ny < 0 || nx >= MAP_W || ny >= MAP_H) continue
          const n = ny * MAP_W + nx
          const k = this.cost[n] || (near(n, start) ? WINDING : 0)
          if (!k) continue
          const d = far[c.cell] + k * Math.hypot(dx, dy)
          if (d < far[n]) {
            far[n] = d
            came[n] = c.cell
            open.push(n, d)
          }
        }
      }
    }
    const out = { far, came }
    this.from.set(start, out)
    return out
  }
}

function near(c: number, about: number): boolean {
  return Math.max(Math.abs((c % MAP_W) - (about % MAP_W)), Math.abs(Math.floor(c / MAP_W) - Math.floor(about / MAP_W))) <= QUAY
}

function cellOf([x, y]: MapPoint): number {
  return Math.min(MAP_H - 1, Math.max(0, Math.floor(y * MAP_W))) * MAP_W + Math.min(MAP_W - 1, Math.max(0, Math.floor(x * MAP_W)))
}

function middle(c: number): MapPoint {
  return [((c % MAP_W) + 0.5) / MAP_W, (Math.floor(c / MAP_W) + 0.5) / MAP_W]
}

// The points of a line, none further from the next than step
function along(line: readonly MapPoint[], step: number): MapPoint[] {
  return line.flatMap((p, i) => {
    const q = line[i + 1]
    if (!q) return [p]
    const n = Math.max(1, Math.ceil(Math.hypot(q[0] - p[0], q[1] - p[1]) / step))
    return Array.from({ length: n }, (_, k): MapPoint => [p[0] + ((q[0] - p[0]) * k) / n, p[1] + ((q[1] - p[1]) * k) / n])
  })
}

class Heap {
  private readonly a: { cell: number; at: number }[] = []

  push(cell: number, at: number): void {
    const { a } = this
    let i = a.push({ cell, at }) - 1
    while (i > 0) {
      const up = (i - 1) >> 1
      if (a[up].at <= a[i].at) break
      ;[a[up], a[i]] = [a[i], a[up]]
      i = up
    }
  }

  pop(): { cell: number; at: number } | undefined {
    const { a } = this
    const top = a[0]
    const last = a.pop()
    if (!last || !a.length) return top
    a[0] = last
    for (let i = 0; ; ) {
      let least = i
      for (const k of [2 * i + 1, 2 * i + 2]) if (k < a.length && a[k].at < a[least].at) least = k
      if (least === i) return top
      ;[a[least], a[i]] = [a[i], a[least]]
      i = least
    }
  }
}

// --- Where the player is on it ---

export interface MapPin {
  id: string // of the lore
  title: string
  at: MapPoint
}

// The maps a player has, the one of the smallest place they are in first,
// with the places they know of on each
export function mapsKnown(pack: Loreful, lore: Lore, area?: string): { map: MapDef; pins: MapPin[]; here: MapPin | null }[] {
  return Object.values(pack.maps ?? {})
    .filter((m) => !m.of || lore.get(m.of))
    .map((map) => {
      const pins = Object.entries(map.pins ?? {}).flatMap(([id, p]) => {
        const l = lore.get(id)
        return l ? [{ id, title: l.title, at: p.at }] : []
      })
      const at = area && pinOf(pack, map, area)
      return { map, pins, here: pins.find((p) => p.id === at) ?? null }
    })
    .filter((m) => m.pins.length)
    .sort((a, b) => Number(!!b.here) - Number(!!a.here) || Number(!!b.here && !!b.map.of) - Number(!!a.here && !!a.map.of) || Number(!!a.map.of) - Number(!!b.map.of) || a.map.title.localeCompare(b.map.title))
}

// The pin an area of the story is at, by its lore
export function pinOf(pack: Loreful, m: MapDef, area: string): string | null {
  const is = (id: string) => {
    const l = pack.lore?.[id]
    return !!l && (!!l.areas?.includes(area) || !!l.places?.some((p) => pack.places?.[p]?.area === area))
  }
  const ids = Object.keys(m.pins ?? {}).filter(is)
  return ids.find((id) => pack.lore?.[id].kind === 'place') ?? ids[0] ?? null
}

// The places come to, one after another, of the areas come to
export function wayOn(pack: Loreful, m: MapDef, areas: readonly string[]): string[] {
  const out: string[] = []
  for (const a of areas) {
    const p = pinOf(pack, m, a)
    if (p && p !== out.at(-1)) out.push(p)
  }
  return out
}

// How long it takes from one area to another by the map that says so, for
// somebody who holds these items; 0 when none does
export function journey(pack: Loreful, ways: (m: MapDef) => Ways, from: string | undefined, to: string, items: Readonly<Record<string, number>>): number {
  if (!from) return 0
  for (const m of Object.values(pack.maps ?? {}).sort((a, b) => Number(!!b.of) - Number(!!a.of))) {
    const a = m.journeys && pinOf(pack, m, from)
    const b = a && pinOf(pack, m, to)
    if (!a || !b) continue
    return a === b ? 0 : (ways(m).trip(m.pins![a].at, m.pins![b].at, m.horse && items[m.horse] ? 'horse' : 'foot')?.days ?? 0)
  }
  return 0
}

// --- Drawing ---

interface Ink {
  sea: string
  land: string
  edge: string
  river: string
  hill?: string
  shade?: string
  tree?: string
  road: string
  border: string
  text: string
  halo: string
  lake?: string
  tint?: readonly string[]
}

// As Story Desk draws them (worldmap/draw.go)
const INKS: Readonly<Record<string, Ink>> = {
  parchment: { sea: '#cfd8c8', land: '#f1e4c3', edge: '#6b4f2e', river: '#6f8f9c', hill: '#6b4f2e', shade: '#d9c397', tree: '#7d8a55', road: '#9a5b34', border: '#9c3d2e', text: '#3b2a17', halo: '#f1e4c3', tint: ['#eadab3', '#e1cc9f'] },
  ink: { sea: '#ffffff', lake: '#e2e2e2', land: '#ffffff', edge: '#000000', river: '#000000', hill: '#000000', shade: '#ffffff', tree: '#000000', road: '#000000', border: '#000000', text: '#000000', halo: '#ffffff' },
  plain: { sea: '#dbe7ee', land: '#fbfaf5', edge: '#5b6b73', river: '#7fa3b8', road: '#8a8a8a', border: '#a0524a', text: '#22303a', halo: '#fbfaf5', tint: ['#efeadc', '#e2dac5', '#d3c7ab'] },
}

export interface Drawing {
  pins?: readonly MapPin[]
  here?: string | null // the pin the player is at
  way?: readonly (readonly MapPoint[])[] // travelled, one stretch after another
  picture?: string // the address of the map's own picture
  words?: { here: string; north: string }
}

const PAPER = 1000 // units across
const LETTERS = 24

// The map as an SVG that stands alone. Every pin is a group with its id.
export function drawMap(m: MapDef, d: Drawing = {}): string {
  const ink = INKS[m.style] ?? INKS.parchment
  const out: string[] = [
    `<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 ${PAPER} ${PAPER * TALL}" font-family="Georgia, 'Times New Roman', serif" role="img" aria-label="${esc(m.title)}">`,
  ]
  const pins = d.pins ?? []
  const land = landOf(m)
  if (d.picture) out.push(`<rect width="100%" height="100%" fill="${ink.land}"/><image href="${esc(d.picture)}" width="${PAPER}" height="${PAPER * TALL}" preserveAspectRatio="xMidYMid meet"/>`)
  else if (land) drawLand(out, ink, m, land, pins)
  else out.push(`<rect width="100%" height="100%" fill="${ink.land}"/>`)
  for (const l of m.lines ?? []) {
    if (l.line === 'river' && land && !d.picture && !l.name) continue // drawn with the land
    const look = l.line === 'border' ? `stroke="${ink.border}" stroke-width="2.5" stroke-dasharray="10 5 2 5"` : l.line === 'river' ? `stroke="${ink.river}" stroke-width="2.6"` : `stroke="${ink.road}" stroke-width="2.4" stroke-dasharray="7 5"`
    if (!d.picture) out.push(`<path d="${curve(l.points)}" fill="none" stroke-linecap="round" stroke-linejoin="round" ${look}/>`)
    if (l.name && !d.picture) out.push(lineName(ink, l.line, l.name, l.points))
  }
  for (const r of d.picture ? [] : (m.regions ?? [])) {
    const size = Math.min(0.05, Math.max(0.014, r.size / (Math.max(1, [...r.name].length) * 0.95))) * PAPER
    out.push(`<text x="${n(r.at[0])}" y="${n(r.at[1])}" font-size="${size.toFixed(1)}" letter-spacing="${(size * 0.3).toFixed(1)}" text-anchor="middle" fill="${ink.text}" fill-opacity=".7" stroke="${ink.halo}" stroke-width="4" stroke-opacity=".7" paint-order="stroke">${esc(r.name.toUpperCase())}</text>`)
  }
  for (const w of d.way ?? []) if (w.length > 1) out.push(`<path data-way="" d="${curve(w)}" fill="none" stroke="${ink.halo}" stroke-width="7" stroke-opacity=".8" stroke-linecap="round"/><path d="${curve(w)}" fill="none" stroke="#b3321e" stroke-width="3.4" stroke-dasharray="1 8" stroke-linecap="round"/>`)
  for (const l of labels(pins)) {
    const [x, y] = [l.at[0] * PAPER, l.at[1] * PAPER]
    const here = l.id === d.here
    const mark = here
      ? `<path d="M${n(l.at[0])} ${y.toFixed(1)}l-11 -26a12 12 0 1 1 22 0z" fill="#b3321e" stroke="${ink.halo}" stroke-width="2"/><circle cx="${x.toFixed(1)}" cy="${(y - 30).toFixed(1)}" r="4" fill="${ink.halo}"/>`
      : `<circle cx="${x.toFixed(1)}" cy="${y.toFixed(1)}" r="5" fill="${ink.text}" stroke="${ink.halo}" stroke-width="2"/>`
    out.push(
      `<g data-pin="${esc(l.id)}"><title>${esc(here && d.words ? `${l.title}: ${d.words.here}` : l.title)}</title><circle cx="${x.toFixed(1)}" cy="${y.toFixed(1)}" r="22" fill="transparent"/>${mark}<text x="${l.x.toFixed(1)}" y="${l.y.toFixed(1)}" font-size="${LETTERS}" text-anchor="${l.side}" fill="${ink.text}" stroke="${ink.halo}" stroke-width="5" stroke-linejoin="round" paint-order="stroke">${esc(l.title)}</text></g>`,
    )
  }
  if (!d.picture) frame(out, ink, m, d.words?.north ?? 'N')
  out.push('</svg>')
  return out.join('')
}

function drawLand(out: string[], ink: Ink, m: MapDef, land: Land, pins: readonly MapPin[]): void {
  out.push(`<rect width="100%" height="100%" fill="${ink.sea}"/>`)
  out.push(`<path d="${outline(land.height, 1e-9)}" fill="${ink.land}" fill-rule="evenodd" stroke="${ink.edge}" stroke-width="2.2" stroke-linejoin="round"/>`)
  ink.tint?.forEach((t, i) => out.push(`<path d="${outline(land.height, 0.24 + 0.16 * i)}" fill="${t}" fill-rule="evenodd"/>`))
  const lakes = outline(Float64Array.from(land.lake, (l) => (l ? 1 : -1)), 0)
  if (lakes) out.push(`<path d="${lakes}" fill="${ink.lake ?? ink.sea}" fill-rule="evenodd" stroke="${ink.edge}" stroke-width="1.6"/>`)
  const taken = new Set<number>()
  const mark = (p: MapPoint, r: number) => {
    const c = cellOf(p)
    for (let y = -r; y <= r; y++) for (let x = -r; x <= r; x++) taken.add(c + y * MAP_W + x)
  }
  for (const l of m.lines ?? []) {
    if (l.line === 'river' && !l.name) out.push(`<path d="${curve(l.points)}" fill="none" stroke="${ink.river}" stroke-width="2" stroke-linecap="round" stroke-linejoin="round"/>`)
    for (const p of along(l.points, 0.5 / MAP_W)) mark(p, 0)
  }
  for (const p of pins) mark(p.at, 1)
  if (!ink.hill || !ink.tree) return
  const roll = dice(99)
  const every = 0.026
  for (let gy = every / 2; gy < TALL; gy += every) {
    for (let gx = every / 2; gx < 1; gx += every) {
      const p: MapPoint = [gx + every * 0.8 * (roll() - 0.5), gy + every * 0.8 * (roll() - 0.5)]
      const size = 0.8 + 0.3 * roll()
      const lean = roll()
      const c = cellOf(p)
      const h = land.height[c]
      if (taken.has(c) || land.lake[c] || h <= 0.02) continue
      const [x, y] = [p[0] * PAPER, p[1] * PAPER]
      const f = (v: number) => v.toFixed(1)
      if (h > 0.4) {
        const [t, s, peak] = [15 * size * (0.7 + h), 10 * size * (0.8 + 0.5 * h), x + (lean - 0.5) * 4]
        out.push(`<path d="M${f(peak)} ${f(y - t)}L${f(x + s)} ${f(y)}L${f(x + s * 0.2)} ${f(y)}Z" fill="${ink.shade}"/><path d="M${f(x - s)} ${f(y)}L${f(peak)} ${f(y - t)}L${f(x + s)} ${f(y)}" fill="none" stroke="${ink.hill}" stroke-width="1.4" stroke-linejoin="round"/>`)
      } else if (h > 0.25) {
        const s = 8 * size
        out.push(`<path d="M${f(x - s)} ${f(y)}q${f(s)} ${f(-s * 1.5)} ${f(2 * s)} 0" fill="none" stroke="${ink.hill}" stroke-width="1.3" stroke-linecap="round"/>`)
      } else if (land.wood[c]) {
        const s = 4.4 * size
        for (const [ox, oy] of [
          [-7, 2],
          [6, 5],
          [0, -5],
        ]) {
          out.push(`<circle cx="${f(x + ox)}" cy="${f(y + oy)}" r="${f(s * 0.85)}" fill="${ink.tree}" fill-opacity=".55" stroke="${ink.tree}" stroke-width=".8"/>`)
        }
      }
    }
  }
}

function dice(seed: number): () => number {
  let s = seed >>> 0
  return () => {
    s = (s + 0x6d2b79f5) >>> 0
    let t = Math.imul(s ^ (s >>> 15), 1 | s)
    t = (t + Math.imul(t ^ (t >>> 7), 61 | t)) ^ t
    return ((t ^ (t >>> 14)) >>> 0) / 4294967296
  }
}

// The scale, and which way is north
function frame(out: string[], ink: Ink, m: MapDef, north: string): void {
  let km = m.width * 0.2
  const step = 10 ** Math.floor(Math.log10(km))
  km = [5, 2, 1].map((k) => k * step).find((k) => k <= km) ?? km
  const long = (km / m.width) * PAPER
  const y = PAPER * TALL - 24
  out.push(
    `<path d="M24 ${y - 6}v6h${long.toFixed(1)}v-6" fill="none" stroke="${ink.text}" stroke-width="2"/><text x="${(24 + long / 2).toFixed(1)}" y="${y - 6}" font-size="17" text-anchor="middle" fill="${ink.text}" stroke="${ink.halo}" stroke-width="4" paint-order="stroke">${km < 1 ? `${Math.round(km * 1000)} m` : `${Number(km.toFixed(1))} km`}</text>`,
    `<path d="M${PAPER - 34} ${y - 32}l8 30l-8 -7l-8 7z" fill="${ink.text}" stroke="${ink.halo}" stroke-width="1.5"/><text x="${PAPER - 34}" y="${y - 38}" font-size="18" text-anchor="middle" fill="${ink.text}">${esc(north)}</text>`,
  )
}

function lineName(ink: Ink, line: string, name: string, points: readonly MapPoint[]): string {
  const path = along(points, 0.01)
  const i = path.length >> 1
  const [p, q, r] = [path[i], path[Math.max(0, i - 3)], path[Math.min(path.length - 1, i + 3)]]
  let turn = (Math.atan2(r[1] - q[1], r[0] - q[0]) * 180) / Math.PI
  if (turn > 90) turn -= 180
  else if (turn < -90) turn += 180
  return `<text transform="translate(${xy(p)}) rotate(${Math.round(turn)})" dy="-6" font-size="17" font-style="italic" text-anchor="middle" fill="${line === 'river' ? ink.river : ink.text}" stroke="${ink.halo}" stroke-width="4" paint-order="stroke">${esc(name)}</text>`
}

// Where each name goes: where it covers no other, or as little as there is
function labels(pins: readonly MapPin[]): (MapPin & { x: number; y: number; side: string })[] {
  type Box = [number, number, number, number]
  const over = (a: Box, b: Box) => Math.max(0, Math.min(a[2], b[2]) - Math.max(a[0], b[0])) * Math.max(0, Math.min(a[3], b[3]) - Math.max(a[1], b[1]))
  const taken = pins.map((p): Box => [p.at[0] * PAPER - 8, p.at[1] * PAPER - 8, p.at[0] * PAPER + 8, p.at[1] * PAPER + 8])
  return pins.map((p, i) => {
    const wide = 0.52 * LETTERS * [...p.title].length
    const [x, y] = [p.at[0] * PAPER, p.at[1] * PAPER]
    const tries: [number, number, string][] = [
      [x + 12, y + 7, 'start'],
      [x - 12, y + 7, 'end'],
      [x, y - 13, 'middle'],
      [x, y + 28, 'middle'],
      [x + 10, y - 8, 'start'],
      [x + 10, y + 24, 'start'],
      [x - 10, y - 8, 'end'],
      [x - 10, y + 24, 'end'],
    ]
    let best: { box: Box; bad: number; t: [number, number, string] } | null = null
    tries.forEach((t, k) => {
      const x0 = t[2] === 'end' ? t[0] - wide : t[2] === 'middle' ? t[0] - wide / 2 : t[0]
      const box: Box = [x0, t[1] - LETTERS * 0.8, x0 + wide, t[1] + LETTERS * 0.25]
      let bad = k + 50 * (Math.max(0, -box[0]) + Math.max(0, box[2] - PAPER) + Math.max(0, -box[1]) + Math.max(0, box[3] - PAPER * TALL))
      taken.forEach((o, j) => (bad += j === i ? 0 : over(box, o)))
      if (!best || bad < best.bad) best = { box, bad, t }
    })
    const { box, t } = best!
    taken.push(box)
    return { ...p, x: t[0], y: t[1], side: t[2] }
  })
}

function n(v: number): string {
  return (v * PAPER).toFixed(1)
}

function xy(p: MapPoint): string {
  return `${n(p[0])} ${n(p[1])}`
}

const mid = (a: MapPoint, b: MapPoint): MapPoint => [(a[0] + b[0]) / 2, (a[1] + b[1]) / 2]

function curve(p: readonly MapPoint[], closed = false): string {
  if (closed) return `M${xy(mid(p[p.length - 1], p[0]))}${p.map((q, i) => `Q${xy(q)} ${xy(mid(q, p[(i + 1) % p.length]))}`).join('')}Z`
  return `M${xy(p[0])}${p.slice(1, -1).map((q, i) => `Q${xy(q)} ${xy(mid(q, p[i + 2]))}`).join('')}L${xy(p[p.length - 1])}`
}

export function esc(s: string): string {
  return s.replace(/[&<>"']/g, (c) => `&#${c.charCodeAt(0)};`)
}

// The line around every part of the grid above a level, as a path: between
// each four cells, which of their sides it crosses
const JOINS: Readonly<Record<number, readonly [number, number][]>> = {
  // sides: 0 top, 1 right, 2 bottom, 3 left; what is above the level on the right
  1: [[0, 3]],
  2: [[1, 0]],
  3: [[1, 3]],
  4: [[2, 1]],
  5: [
    [0, 3],
    [2, 1],
  ],
  6: [[2, 0]],
  7: [[2, 3]],
  8: [[3, 2]],
  9: [[0, 2]],
  10: [
    [1, 0],
    [3, 2],
  ],
  11: [[1, 2]],
  12: [[3, 1]],
  13: [[0, 1]],
  14: [[3, 0]],
}

function outline(v: Float64Array, level: number): string {
  const W = MAP_W + 2
  const H = MAP_H + 2
  // just off the map there is nothing, so that every line closes there
  const get = (x: number, y: number) => (x === 0 || y === 0 || x === W - 1 || y === H - 1 ? level - 1 : v[(y - 1) * MAP_W + x - 1])
  const next = new Map<number, number>()
  const key = (x: number, y: number, down: number) => (y * W + x) * 2 + down
  for (let y = 0; y < H - 1; y++) {
    for (let x = 0; x < W - 1; x++) {
      const is = Number(get(x, y) > level) | (Number(get(x + 1, y) > level) << 1) | (Number(get(x + 1, y + 1) > level) << 2) | (Number(get(x, y + 1) > level) << 3)
      const sides = [key(x, y, 0), key(x + 1, y, 1), key(x, y + 1, 0), key(x, y, 1)]
      for (const [a, b] of JOINS[is] ?? []) next.set(sides[a], sides[b])
    }
  }
  const spot = (k: number): MapPoint => {
    const down = k & 1
    const [x, y] = [(k >> 1) % W, Math.floor((k >> 1) / W)]
    const [x2, y2] = [x + 1 - down, y + down]
    const [a, b] = [get(x, y), get(x2, y2)]
    const off = x === 0 || y === 0 || x2 === W - 1 || y2 === H - 1
    const t = off || a === b ? 0.5 : Math.min(0.95, Math.max(0.05, (level - a) / (b - a)))
    return [(x + t * (1 - down) - 0.5) / MAP_W, (y + t * down - 0.5) / MAP_W]
  }
  let out = ''
  for (const start of next.keys()) {
    const ring: MapPoint[] = []
    for (let k: number | undefined = start; k !== undefined && next.has(k); ) {
      const to: number | undefined = next.get(k)
      next.delete(k)
      ring.push(spot(k))
      k = to
    }
    if (ring.length >= 3) out += curve(ring, true)
  }
  return out
}
