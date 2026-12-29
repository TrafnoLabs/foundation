// The land under an area (forge 394g-2), the browser's copy of the server's
// (backend/features/game/ground): how high it is at each corner of the
// area's cells, the water in it, the ground under a building made level,
// where somebody can walk, and the strokes that shape it. Every sum is done
// the same way in both: Land.test.ts reads the Go tests' numbers. Heights
// are whole tenths of a metre; an area without land is flat.

export interface Land {
  water?: number // how high it stands; none when left out
  // the corners of the cells: a row from west to east for each line between
  // cells from north to south; past the last it goes on as it is there
  heights: number[][]
}

export const MOST = 2000 // how high or deep land may be
export const STEEP = 0.8 // a rise of so many metres in one is not walked
export const WADE = 5 // how deep somebody walks into water

export interface CellRect {
  x: number
  z: number
  w: number
  d: number
}

// The land of an area of w by d cells, a height for each corner; flat for none
export function fitted(l: Land | undefined, w: number, d: number): Land {
  const heights = Array.from({ length: d + 1 }, (_, z) => {
    const row = l?.heights.length ? l.heights[Math.min(z, l.heights.length - 1)] : [0]
    return Array.from({ length: w + 1 }, (_, x) => row[Math.min(x, row.length - 1)])
  })
  return l?.water === undefined ? { heights } : { water: l.water, heights }
}

const clamp = (v: number, most: number) => Math.min(most, Math.max(0, v))

// Land as it is walked on: under each of level it is made as high as it is
// there on average, and those that touch stand on one level
export class LandGround {
  readonly w: number
  readonly d: number
  readonly cell: number // metres
  readonly water: number | undefined
  private readonly h: number[]

  constructor(l: Land | undefined, w: number, d: number, cell: number, level: readonly CellRect[] = []) {
    const fit = fitted(l, w, d)
    this.w = w
    this.d = d
    this.cell = cell
    this.h = fit.heights.flat()
    this.water = fit.water
    if (l) this.level(level)
  }

  private level(rects: readonly CellRect[]): void {
    const group = this.h.map(() => 0) // which corners go together: 0 for none
    const of: number[][] = []
    for (const r of rects) {
      const mine = of.length + 1
      const corners: number[] = []
      for (let z = Math.max(0, r.z); z <= Math.min(this.d, r.z + r.d); z++) {
        for (let x = Math.max(0, r.x); x <= Math.min(this.w, r.x + r.w); x++) {
          const i = z * (this.w + 1) + x
          const was = group[i]
          if (was === mine) continue
          if (was) {
            // it touches another, which joins this
            for (const j of of[was - 1]) group[j] = mine
            corners.push(...of[was - 1])
            of[was - 1] = []
            continue
          }
          group[i] = mine
          corners.push(i)
        }
      }
      of.push(corners)
    }
    for (const corners of of) {
      const n = corners.length
      if (!n) continue
      const sum = corners.reduce((a, i) => a + this.h[i], 0)
      const mean = Math.floor((2 * sum + n) / (2 * n))
      for (const i of corners) this.h[i] = mean
    }
  }

  // How high a corner of the cells is, in tenths of a metre
  corner(x: number, z: number): number {
    return this.h[clamp(z, this.d) * (this.w + 1) + clamp(x, this.w)]
  }

  // The lowest and the highest corner, in metres
  range(): [number, number] {
    let low = Infinity
    let high = -Infinity
    for (const h of this.h) {
      low = Math.min(low, h)
      high = Math.max(high, h)
    }
    return [low / 10, high / 10]
  }

  // The corners under something, to tell whether its ground is as it was
  under(r: CellRect): string {
    const out: number[] = []
    for (let z = r.z; z <= r.z + r.d; z++) for (let x = r.x; x <= r.x + r.w; x++) out.push(this.corner(x, z))
    return out.join()
  }

  // The height at a point in metres, with how much higher the land is over
  // the length of a cell to the east and to the south, in tenths of a metre.
  // A cell is two triangles, parted from its north-west corner to its
  // south-east one.
  private slope(x: number, z: number): [number, number, number] {
    let fx = clamp(x / this.cell, this.w)
    let fz = clamp(z / this.cell, this.d)
    const i = Math.min(this.w - 1, Math.floor(fx))
    const j = Math.min(this.d - 1, Math.floor(fz))
    fx -= i
    fz -= j
    const nw = this.corner(i, j)
    const se = this.corner(i + 1, j + 1)
    let east: number
    let south: number
    if (fx >= fz) {
      const ne = this.corner(i + 1, j)
      east = ne - nw
      south = se - ne
    } else {
      const sw = this.corner(i, j + 1)
      east = se - sw
      south = sw - nw
    }
    return [(nw + east * fx + south * fz) / 10, east, south]
  }

  // How high the ground is at a point, in metres
  at(x: number, z: number): number {
    return this.slope(x, z)[0]
  }

  // Whether somebody can be on the ground at a point: it is not too steep,
  // and not too deep under water
  walk(x: number, z: number): boolean {
    const [h, east, south] = this.slope(x, z)
    return this.climbs(east, south) && (this.water === undefined || h * 10 >= this.water - WADE)
  }

  private climbs(east: number, south: number): boolean {
    const most = STEEP * 10 * this.cell
    return east * east + south * south <= most * most
  }

  // Which of the points, by their place in the list, nobody can walk to over
  // the land from where most of them are. It knows the land alone: what
  // stands in the way is not in it.
  apart(points: readonly { x: number; z: number }[]): number[] {
    const cols = Math.ceil(this.w * this.cell)
    const rows = Math.ceil(this.d * this.cell)
    const part = new Int32Array(cols * rows) // 0 not yet looked at, -1 not walked
    const cellOf = (p: { x: number; z: number }) => clamp(Math.floor(p.z), rows - 1) * cols + clamp(Math.floor(p.x), cols - 1)
    const can = (i: number) => {
      if (part[i] === 0 && !this.walk((i % cols) + 0.5, Math.floor(i / cols) + 0.5)) part[i] = -1
      return part[i] !== -1
    }
    const count = [0] // of the points in each part
    for (const p of points) {
      const start = cellOf(p)
      if (!can(start)) continue
      if (part[start] === 0) {
        const n = count.push(0) - 1
        part[start] = n
        const next = [start]
        while (next.length) {
          const i = next.pop()!
          const c = i % cols
          const to = [c + 1 < cols ? i + 1 : -1, c > 0 ? i - 1 : -1, i + cols, i - cols]
          for (const j of to) {
            if (j < 0 || j >= part.length || !can(j) || part[j] !== 0) continue
            part[j] = n
            next.push(j)
          }
        }
      }
      count[part[start]]++
    }
    const most = count.indexOf(Math.max(...count))
    return points.flatMap((p, i) => (part[cellOf(p)] < 1 || part[cellOf(p)] !== most ? [i] : []))
  }

  // The two triangles of a cell, each its three corners in metres [x, y, z],
  // and whether it is too steep to walk
  triangles(i: number, j: number): { at: [number, number, number][]; steep: boolean }[] {
    const p = (x: number, z: number): [number, number, number] => [x * this.cell, this.corner(x, z) / 10, z * this.cell]
    const [nw, ne, sw, se] = [p(i, j), p(i + 1, j), p(i, j + 1), p(i + 1, j + 1)]
    const rise = (a: number[], b: number[]) => (b[1] - a[1]) * 10
    return [
      { at: [nw, se, ne], steep: !this.climbs(rise(nw, ne), rise(ne, se)) },
      { at: [nw, sw, se], steep: !this.climbs(rise(sw, se), rise(nw, sw)) },
    ]
  }

  // Lays a flat shape on the land: a convex outline of points [x, z] in
  // metres becomes triangles that lie on the land's own, up over it
  drape(outline: readonly [number, number][], up: number): number[] {
    const out: number[] = []
    const xs = outline.map((p) => p[0])
    const zs = outline.map((p) => p[1])
    const first = (v: number, most: number) => clamp(Math.floor(v / this.cell), most - 1)
    for (let j = first(Math.min(...zs), this.d); j <= first(Math.max(...zs) - 1e-9, this.d); j++) {
      for (let i = first(Math.min(...xs), this.w); i <= first(Math.max(...xs) - 1e-9, this.w); i++) {
        for (const { at } of this.triangles(i, j)) {
          let poly = outline.map((p) => [p[0], p[1]] as [number, number])
          for (let k = 0; k < 3 && poly.length > 2; k++) {
            const a = at[k]
            const b = at[(k + 1) % 3]
            // on which side of the triangle's edge: its corners run anticlockwise from above
            const side = (p: [number, number]) => (b[2] - a[2]) * (p[0] - a[0]) - (b[0] - a[0]) * (p[1] - a[2])
            poly = cut(poly, side)
          }
          if (poly.length < 3) continue
          const [a, b, c] = at
          const det = (b[0] - a[0]) * (c[2] - a[2]) - (c[0] - a[0]) * (b[2] - a[2])
          const high = ([x, z]: [number, number]) => {
            const u = ((x - a[0]) * (c[2] - a[2]) - (c[0] - a[0]) * (z - a[2])) / det
            const v = ((b[0] - a[0]) * (z - a[2]) - (x - a[0]) * (b[2] - a[2])) / det
            return a[1] + (b[1] - a[1]) * u + (c[1] - a[1]) * v + up
          }
          for (let k = 1; k + 1 < poly.length; k++) {
            const tri = [poly[0], poly[k], poly[k + 1]]
            const area = (tri[1][0] - tri[0][0]) * (tri[2][1] - tri[0][1]) - (tri[2][0] - tri[0][0]) * (tri[1][1] - tri[0][1])
            if (Math.abs(area) < 1e-9) continue
            if (area > 0) tri.reverse() // seen from above
            for (const p of tri) out.push(p[0], high(p), p[1])
          }
        }
      }
    }
    return out
  }

  // Where a ray meets the ground, or null where it never does
  hit(from: readonly [number, number, number], dir: readonly [number, number, number]): [number, number, number] | null {
    const [low, high] = this.range()
    const over = (t: number) => from[1] + dir[1] * t - this.at(from[0] + dir[0] * t, from[2] + dir[2] * t)
    if (dir[1] >= -1e-6 || over(0) < 0) return null
    let t = Math.max(0, (high - from[1]) / dir[1])
    const end = (low - 0.1 - from[1]) / dir[1]
    const step = this.cell / 8 / Math.max(1e-6, Math.hypot(dir[0], dir[2]))
    let was = t
    while (t < end && over(t) > 0) {
      was = t
      t = Math.min(end, t + step)
    }
    for (let k = 0; k < 20; k++) {
      const mid = (was + t) / 2
      if (over(mid) > 0) was = mid
      else t = mid
    }
    return [from[0] + dir[0] * t, from[1] + dir[1] * t, from[2] + dir[2] * t]
  }
}

// The part of a convex outline where side is not below nothing
function cut(poly: [number, number][], side: (p: [number, number]) => number): [number, number][] {
  const out: [number, number][] = []
  poly.forEach((p, i) => {
    const q = poly[(i + 1) % poly.length]
    const a = side(p)
    const b = side(q)
    if (a >= 0) out.push(p)
    if (a > 0 !== b > 0 && a !== 0 && b !== 0) {
      const t = a / (a - b)
      out.push([p[0] + (q[0] - p[0]) * t, p[1] + (q[1] - p[1]) * t])
    }
  })
  return out
}

export type LandTool = 'raise' | 'lower' | 'smooth' | 'level'

// What the land is shaped with: how far it reaches, in cells, and how much a
// dab does: metres, or for smooth and level a share of the way
export interface Brush {
  tool: LandTool
  reach: number
  by: number
}

// One drag of a tool over the land: where it went, in cells
export interface Stroke extends Brush {
  at: [number, number][]
}

export const MOST_DABS = 500

const round = (v: number) => Math.floor(v + 0.5)

// Does a stroke to land that has a height for each corner (fitted): its dabs
// from the one so far, so that a drag can be drawn as it goes, with the
// height it levels to. Gives that height.
export function shape(l: Land, s: Stroke, from = 0, to?: number): number {
  const d = l.heights.length
  const w = l.heights[0].length
  to ??= l.heights[clamp(round(s.at[0][1]), d - 1)][clamp(round(s.at[0][0]), w - 1)]
  for (const at of s.at.slice(from)) {
    const was = s.tool === 'smooth' ? l.heights.map((row) => [...row]) : []
    for (let z = Math.max(0, Math.ceil(at[1] - s.reach)); z < d && z <= at[1] + s.reach; z++) {
      for (let x = Math.max(0, Math.ceil(at[0] - s.reach)); x < w && x <= at[0] + s.reach; x++) {
        const dx = x - at[0]
        const dz = z - at[1]
        const far = (dx * dx + dz * dz) / (s.reach * s.reach)
        if (far >= 1) continue
        const much = (1 - far) * (1 - far) // 1 in the middle, 0 at the edge
        let h = l.heights[z][x]
        if (s.tool === 'raise') h += round(s.by * 10 * much)
        else if (s.tool === 'lower') h -= round(s.by * 10 * much)
        else if (s.tool === 'smooth') {
          let sum = 0
          let n = 0
          for (let j = Math.max(0, z - 1); j <= Math.min(d - 1, z + 1); j++) {
            for (let i = Math.max(0, x - 1); i <= Math.min(w - 1, x + 1); i++) {
              sum += was[j][i]
              n++
            }
          }
          h += round((sum / n - h) * s.by * much)
        } else h += round((to - h) * s.by * Math.min(1, 2 * much))
        l.heights[z][x] = Math.min(MOST, Math.max(-MOST, h))
      }
    }
  }
  return to
}
