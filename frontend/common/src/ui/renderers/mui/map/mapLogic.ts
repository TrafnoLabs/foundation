// map.canvas's pure part (forge 81b-5): points, gestures as edits, and the
// view. A point is [x, y] in map widths from the upper left, as the server
// has it. Tested by mapLogic.test.ts.

export type Point = [number, number]

export interface Place {
  id: string
  title: string
  at: Point
  text: Point
  side: 'start' | 'middle' | 'end'
  mark: string
  inside?: string
}
export interface Line {
  id: string
  line: string
  points: Point[]
  label?: string
}
export interface Region {
  id: string
  name: string
  at: Point
}
export interface Stop {
  n: number
  at: Point
  label?: string
}
export interface Circle {
  at: Point
  radius: number
}
export type Edit = Record<string, unknown> & { kind: string }

export const brushes = ['land', 'sea', 'hills', 'plain', 'trees'] as const
export const lines = ['river', 'road', 'border'] as const
export type Tool = 'move' | (typeof brushes)[number] | (typeof lines)[number] | 'region' | 'keep' | 'measure'

// The server's: a map is drawn this many units wide, and one gesture has at
// most so many points
export const PAPER = 1600
const MOST_POINTS = 600

const isPoint = (p: unknown): p is Point => Array.isArray(p) && p.length === 2 && p.every((v) => typeof v === 'number' && Number.isFinite(v))
const list = (v: unknown): Record<string, unknown>[] => (Array.isArray(v) ? v.filter((x) => x !== null && typeof x === 'object') : [])

export const pointsOf = (v: unknown): Point[] => (Array.isArray(v) ? v.filter(isPoint) : [])
export const placesOf = (v: unknown): Place[] => list(v).filter((p) => isPoint(p.at) && typeof p.id === 'string').map((p) => ({ mark: 'dot', side: 'start', title: '', text: p.at, ...p }) as unknown as Place)
export const linesOf = (v: unknown): Line[] => list(v).filter((l) => typeof l.id === 'string').map((l) => ({ ...l, points: pointsOf(l.points) }) as unknown as Line)
export const regionsOf = (v: unknown): Region[] => list(v).filter((r) => isPoint(r.at) && typeof r.id === 'string') as unknown as Region[]
export const stopsOf = (v: unknown): Stop[] => list(v).filter((s) => isPoint(s.at)) as unknown as Stop[]
export const circlesOf = (v: unknown): Circle[] => list(v).filter((c) => isPoint(c.at) && typeof c.radius === 'number') as unknown as Circle[]

export const far = (a: Point, b: Point) => Math.hypot(a[0] - b[0], a[1] - b[1])

const round = (v: number) => Math.round(v * 10000) / 10000

// onMap keeps a point on the map.
export function onMap(p: Point, tall: number): Point {
  return [round(Math.min(1, Math.max(0, p[0]))), round(Math.min(tall, Math.max(0, p[1])))]
}

// thin leaves out the points of a drag that are closer than a gap to the
// one before, so a gesture is small however slowly it was made; its last
// point stays.
export function thin(points: Point[], gap: number): Point[] {
  const out: Point[] = []
  for (const p of points) if (!out.length || far(out[out.length - 1], p) >= gap) out.push(p)
  const last = points[points.length - 1]
  if (last && out[out.length - 1] !== last) {
    if (out.length > 1) out[out.length - 1] = last
    else out.push(last)
  }
  return out.length > MOST_POINTS ? thin(points, gap * 1.5) : out
}

// drawn is the edit that a drag with a tool makes; undefined when it makes
// none, such as a line that is only a dot.
export function drawn(tool: Tool, points: Point[], radius: number, name: string): Edit | undefined {
  if (!points.length) return undefined
  if ((brushes as readonly string[]).includes(tool)) return { kind: 'brush', brush: tool, points: thin(points, radius / 4), radius }
  if ((lines as readonly string[]).includes(tool)) {
    const line = thin(points, 0.006)
    if (line.length < 2 || length(line) < 0.01) return undefined
    return { kind: 'line', line: tool, points: line, ...(name.trim() ? { name: name.trim() } : {}) }
  }
  if (tool === 'region') return name.trim() ? { kind: 'region', name: name.trim(), at: points[points.length - 1] } : undefined
  return undefined
}

export function length(points: Point[]): number {
  return points.reduce((sum, p, i) => (i ? sum + far(points[i - 1], p) : 0), 0)
}

// kept is the circles marked to stay, after one is drawn from its middle
// out, or, with a press inside one, without it.
export function kept(circles: Circle[], from: Point, to: Point): Circle[] {
  const radius = round(far(from, to))
  if (radius >= 0.015) return [...circles, { at: from, radius }].slice(-20)
  return circles.filter((c) => far(c.at, from) > c.radius)
}

// scaleFor is how many km a map is across when a line on it is so long.
export function scaleFor(line: Point[], km: number): number | undefined {
  const widths = length(line)
  if (!(km > 0) || widths < 0.01) return undefined
  return Number((km / widths).toPrecision(3))
}

export function kmText(km: number): string {
  if (km < 1) return `${Math.round(km * 1000)} m`
  return `${km < 10 ? km.toFixed(1) : Math.round(km).toLocaleString('en-US')} km`
}

// View is the part of the map that is seen: how much larger than whole, and
// the corner of it, in widths of the frame.
export interface View {
  zoom: number
  x: number
  y: number
}
export const whole: View = { zoom: 1, x: 0, y: 0 }

export function clampView(v: View, tall: number): View {
  const zoom = Math.min(8, Math.max(1, v.zoom))
  return { zoom, x: Math.min(zoom - 1, Math.max(0, v.x)), y: Math.min((zoom - 1) * tall, Math.max(0, v.y)) }
}

// zoomed is the view after zooming with a point of the map staying where it
// is.
export function zoomed(v: View, by: number, at: Point, tall: number): View {
  const zoom = Math.min(8, Math.max(1, v.zoom * by))
  return clampView({ zoom, x: v.x + at[0] * (zoom - v.zoom), y: v.y + at[1] * (zoom - v.zoom) }, tall)
}

// withPicture puts the author's own picture into the map's SVG as a data
// address: a picture shown as an image loads nothing from outside itself.
export function withPicture(svg: string, picture: string, data: string): string {
  const escaped = picture.replaceAll('&', '&amp;')
  return svg.replaceAll(`href="${escaped}"`, `href="${data}"`)
}

export function fileName(title: string, ending: string): string {
  return `${title.replace(/[\\/:*?"<>|\s\u0000-\u001f]+/g, ' ').trim() || 'Map'}.${ending}`
}
