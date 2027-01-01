// What an area's ground is, seen from above (forge 395a): the colour of what
// each piece lays and whether it is grown over or bare, in one small picture
// whose borders the shader makes ragged (area/Look.ts).

export interface Laid {
  color: number
  outline: readonly (readonly [number, number])[] // metres, a convex shape
  over: number // what is laid later lies on top: slabs, then roads
}

// What covers the ground where a colour lies
export type Cover = 'grown' | 'earth' | 'cobbles'
const COVER: Record<Cover, number> = { grown: 0, earth: 128, cobbles: 255 }

export interface GroundMap {
  w: number
  d: number
  x0: number
  z0: number
  width: number // metres
  depth: number
  texels: Uint8Array // r g b, and 0 grown over, 128 bare earth, 255 cobbles
  paved: boolean // whether there are any cobbles
}

const MOST = 1024 // texels across

export function groundMap(width: number, depth: number, margin: number, meadow: number, laid: readonly Laid[], cover: (color: number) => Cover): GroundMap {
  const [W, D] = [width + 2 * margin, depth + 2 * margin]
  const per = Math.min(4, MOST / Math.max(W, D)) // texels a metre
  const w = Math.ceil(W * per)
  const d = Math.ceil(D * per)
  const texels = new Uint8Array(w * d * 4)
  const paint = (c: number): [number, number, number, number] => [(c >> 16) & 255, (c >> 8) & 255, c & 255, COVER[cover(c)]]
  const base = paint(meadow)
  for (let n = 0; n < w * d; n++) texels.set(base, n * 4)
  for (const l of [...laid].sort((a, b) => a.over - b.over)) {
    const tint = paint(l.color)
    const xs = l.outline.map((p) => p[0])
    const zs = l.outline.map((p) => p[1])
    const i0 = Math.max(0, Math.floor((Math.min(...xs) + margin) * per))
    const i1 = Math.min(w - 1, Math.ceil((Math.max(...xs) + margin) * per))
    const j0 = Math.max(0, Math.floor((Math.min(...zs) + margin) * per))
    const j1 = Math.min(d - 1, Math.ceil((Math.max(...zs) + margin) * per))
    for (let j = j0; j <= j1; j++) for (let i = i0; i <= i1; i++) if (holds(l.outline, (i + 0.5) / per - margin, (j + 0.5) / per - margin)) texels.set(tint, (j * w + i) * 4)
  }
  return { w, d, x0: -margin, z0: -margin, width: w / per, depth: d / per, texels, paved: laid.some((l) => cover(l.color) === 'cobbles') }
}

// Whether a convex shape holds a point, its corners in either turn
export function holds(o: Laid['outline'], x: number, z: number): boolean {
  let side = 0
  for (let i = 0; i < o.length; i++) {
    const [a, b] = [o[i], o[(i + 1) % o.length]]
    const s = (b[0] - a[0]) * (z - a[1]) - (b[1] - a[1]) * (x - a[0])
    if (Math.abs(s) < 1e-9) continue
    if (side && Math.sign(s) !== side) return false
    side = Math.sign(s)
  }
  return true
}
