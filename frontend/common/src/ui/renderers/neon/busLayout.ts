// mui.busMap's pure part (forge 72c-1): where the bus, the boxes on it and
// the lines between them go, wide and on a phone, and how many pulses a
// rate is. Tested by busLayout.test.ts.

export interface MapNode {
  id: string
  label: string
  caption: string
  more: string // a second line under the caption
  icon?: string
  side: string // front, top, under: above the bus; bottom: below; side: beside it
  tone: string
  word: string
  rate: number
}

export interface Rect {
  x: number
  y: number
  w: number
  h: number
}

export type Pt = [number, number]

export interface Way {
  from: string
  to: string
  at: Pt[] // its corners
  rate: number
  live: boolean
  kind: 'bus' | 'direct'
}

export interface Layout {
  w: number
  h: number
  boxes: Record<string, Rect>
  bus: Pt[] // the line itself
  hub: Rect // the bus's own box
  rail: Pt[] | null // the thin line to what every part reaches beside the bus
  ways: Way[]
}

const str = (v: unknown) => (v === undefined || v === null ? '' : String(v))

export function mapNodes(v: unknown): MapNode[] {
  if (!Array.isArray(v)) return []
  const seen = new Set<string>()
  const out: MapNode[] = []
  for (const r of v) {
    const id = str(r?.id)
    if (!id || seen.has(id)) continue
    seen.add(id)
    out.push({ id, label: str(r.label) || id, caption: str(r.caption), more: str(r.more), icon: str(r.icon) || undefined, side: str(r.side) || 'bottom', tone: str(r.tone) || 'default', word: str(r.word), rate: Number(r.rate) > 0 ? Number(r.rate) : 0 })
  }
  return out
}

const above = ['front', 'top', 'under']
const alive = (n?: MapNode) => !!n && n.tone !== 'error' && n.word !== 'No news'

export function layoutOf(w: number, nodes: MapNode[], links: { from: string; to: string; rate: number }[], busUp: boolean, compact: boolean, height = 0): Layout {
  return compact ? tallMap(w, nodes, links, busUp) : wideMap(w, nodes, links, busUp, height)
}

function wideMap(w: number, nodes: MapNode[], links: { from: string; to: string; rate: number }[], busUp: boolean, height: number): Layout {
  const H = 62
  const top = above.flatMap((s) => nodes.filter((n) => n.side === s))
  const bottom = nodes.filter((n) => !above.includes(n.side) && n.side !== 'side')
  const side = nodes.filter((n) => n.side === 'side')
  const most = Math.max(top.length, bottom.length, 1)
  const sideW = side.length ? Math.min(180, w * 0.2) : 0
  const room = w - (sideW ? sideW + 44 : 0)
  const boxW = Math.min(210, (room - (most - 1) * 30) / most)
  // The rows stand as far apart as the height allows
  const apart = Math.max(74, (height - 2 * H - 8) / 2)
  const y = { top: 4, bus: 4 + H + apart, bottom: 4 + H + 2 * apart }
  const h = (bottom.length ? y.bottom + H : y.bus + 34) + 4
  const boxes: Record<string, Rect> = {}
  const row = (all: MapNode[], at: number) => {
    const space = (room - all.length * boxW) / (all.length + 1)
    all.forEach((n, i) => (boxes[n.id] = { x: space + i * (boxW + space), y: at, w: boxW, h: H }))
  }
  row(top, y.top)
  row(bottom, y.bottom)
  side.forEach((n, i) => (boxes[n.id] = { x: w - sideW, y: y.bus - H / 2 + (i - (side.length - 1) / 2) * (H + 16), w: sideW, h: H }))
  const hubW = Math.min(230, room * 0.34)
  const hub = { x: room / 2 - hubW / 2, y: y.bus - 27, w: hubW, h: 54 }
  const ways: Way[] = []
  for (const n of [...top, ...bottom]) {
    if (n.side === 'front' || n.side === 'under') continue
    const b = boxes[n.id]
    // Off the hub's own box, a stem would be hidden behind it
    let x = b.x + b.w / 2
    if (x > hub.x - 12 && x < hub.x + hub.w + 12) x = room / 2
    const start: Pt = [x, n.side === 'top' ? b.y + b.h : b.y]
    const edge = x < room / 2 ? hub.x : hub.x + hub.w
    ways.push({ from: n.id, to: 'bus', kind: 'bus', rate: n.rate, live: alive(n) && busUp, at: x === room / 2 ? [start, [x, n.side === 'top' ? hub.y : hub.y + hub.h]] : [start, [x, y.bus], [edge, y.bus]] })
  }
  for (const l of links) {
    const a = boxes[l.from]
    const b = boxes[l.to]
    if (!a || !b) continue
    const left = a.x < b.x
    ways.push({ from: l.from, to: l.to, kind: 'direct', rate: l.rate, live: alive(nodes.find((n) => n.id === l.from)) && alive(nodes.find((n) => n.id === l.to)), at: [[left ? a.x + a.w : a.x, a.y + a.h / 2], [left ? b.x : b.x + b.w, b.y + b.h / 2]] })
  }
  const first = side[0] && boxes[side[0].id]
  return { w, h, boxes, hub, ways, bus: [[4, y.bus], [room - 4, y.bus]], rail: first ? [[4, y.bus + 9], [room + 10, y.bus + 9], [room + 10, first.y + first.h / 2], [first.x, first.y + first.h / 2]] : null }
}

// On a phone: the bus runs down the left, a box a row
function tallMap(w: number, nodes: MapNode[], links: { from: string; to: string; rate: number }[], busUp: boolean): Layout {
  const H = nodes.some((n) => n.more) ? 62 : 52
  const x = 40
  const boxes: Record<string, Rect> = {}
  const order = [...above, 'bottom', 'side']
  const all = order.flatMap((s) => nodes.filter((n) => n.side === s))
  const hub = { x: 0, y: 2, w, h: 48 }
  all.forEach((n, i) => (boxes[n.id] = { x, y: hub.h + 18 + i * (H + 12), w: w - x - 1, h: H }))
  const joined = all.filter((n) => n.side !== 'front' && n.side !== 'under' && n.side !== 'side')
  const end = joined.length ? boxes[joined[joined.length - 1].id].y + H / 2 : hub.h
  const ways: Way[] = joined.map((n) => ({ from: n.id, to: 'bus', kind: 'bus', rate: n.rate, live: alive(n) && busUp, at: [[x, boxes[n.id].y + H / 2], [14, boxes[n.id].y + H / 2], [14, hub.y + hub.h]] }))
  for (const l of links) {
    const a = boxes[l.from]
    const b = boxes[l.to]
    if (a && b) ways.push({ from: l.from, to: l.to, kind: 'direct', rate: l.rate, live: alive(nodes.find((n) => n.id === l.from)) && alive(nodes.find((n) => n.id === l.to)), at: [[x + 24, Math.min(a.y, b.y) + H], [x + 24, Math.max(a.y, b.y)]] })
  }
  return { w, h: hub.h + 18 + all.length * (H + 12), boxes, hub, ways, bus: [[14, hub.y + hub.h], [14, end]], rail: null }
}

export function lengthOf(at: Pt[]): number {
  let n = 0
  for (let i = 1; i < at.length; i++) n += Math.abs(at[i][0] - at[i - 1][0]) + Math.abs(at[i][1] - at[i - 1][1])
  return n
}

// The place a distance along a way
export function along(at: Pt[], d: number): Pt {
  for (let i = 1; i < at.length; i++) {
    const [a, b] = [at[i - 1], at[i]]
    const n = Math.abs(b[0] - a[0]) + Math.abs(b[1] - a[1])
    if (d <= n) return n === 0 ? b : [a[0] + ((b[0] - a[0]) * d) / n, a[1] + ((b[1] - a[1]) * d) / n]
    d -= n
  }
  return at[at.length - 1]
}

// Pulses a second for a rate: more for more, ten times as many messages
// being about one and a half pulses more, so a busy line is seen to be busier and
// none is a blur
export function pulsesFor(rate: number): number {
  return rate > 0 ? Math.min(6, 0.35 + 1.4 * Math.log10(1 + rate)) : 0
}
