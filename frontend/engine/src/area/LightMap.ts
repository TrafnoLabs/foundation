import * as THREE from 'three/webgpu'

// What the light of an area is worked out from once, when it is laid out or
// changed (forge 395a): a picture from above of how high things stand, and
// from it how deep in a corner each place is and which lamps reach it. Walls
// stop a lamp's light, which a light worked out for each pixel would not.

export interface Lamp {
  x: number
  y: number
  z: number
  color: readonly [number, number, number] // linear, times its strength
  reach: number // metres
}

export interface LightMap {
  w: number
  d: number
  cell: number // metres a texel is wide
  x0: number
  z0: number
  light: Float32Array // r g b, and how high things stand about
  from: Float32Array // to the lamps, east and south, and their height
}

// How high things stand, from above: the ground, and triangles laid on it
export class Heights {
  readonly w: number
  readonly d: number
  readonly cell: number
  readonly x0: number
  readonly z0: number
  readonly ground: Float32Array
  readonly top: Float32Array // of what light does not pass
  readonly all: Float32Array // trees too

  constructor(width: number, depth: number, cell: number, margin: number, ground: (x: number, z: number) => number) {
    this.cell = cell
    this.x0 = this.z0 = -margin
    this.w = Math.ceil((width + 2 * margin) / cell)
    this.d = Math.ceil((depth + 2 * margin) / cell)
    this.ground = new Float32Array(this.w * this.d)
    for (let j = 0; j < this.d; j++) for (let i = 0; i < this.w; i++) this.ground[j * this.w + i] = ground(Math.min(width, Math.max(0, this.x(i))), Math.min(depth, Math.max(0, this.z(j))))
    this.top = this.ground.slice()
    this.all = this.ground.slice()
  }

  x(i: number): number {
    return this.x0 + (i + 0.5) * this.cell
  }

  z(j: number): number {
    return this.z0 + (j + 0.5) * this.cell
  }

  // Lays triangles on, nine numbers for each; loose ones let light by
  lay(at: ArrayLike<number>, loose = false, from = 0, to = at.length): void {
    for (let k = from; k < to; k += 9) {
      const [ax, ay, az, bx, by, bz, cx, cy, cz] = [0, 1, 2, 3, 4, 5, 6, 7, 8].map((n) => at[k + n])
      const area = (bx - ax) * (cz - az) - (cx - ax) * (bz - az)
      if (Math.abs(area) < 1e-9) continue
      const i0 = Math.max(0, Math.ceil((Math.min(ax, bx, cx) - this.x0) / this.cell - 0.5))
      const i1 = Math.min(this.w - 1, Math.floor((Math.max(ax, bx, cx) - this.x0) / this.cell - 0.5))
      const j0 = Math.max(0, Math.ceil((Math.min(az, bz, cz) - this.z0) / this.cell - 0.5))
      const j1 = Math.min(this.d - 1, Math.floor((Math.max(az, bz, cz) - this.z0) / this.cell - 0.5))
      for (let j = j0; j <= j1; j++) {
        for (let i = i0; i <= i1; i++) {
          const [x, z] = [this.x(i), this.z(j)]
          const u = ((x - ax) * (cz - az) - (cx - ax) * (z - az)) / area
          const v = ((bx - ax) * (z - az) - (x - ax) * (bz - az)) / area
          if (u < 0 || v < 0 || u + v > 1) continue
          const y = ay + (by - ay) * u + (cy - ay) * v
          const n = j * this.w + i
          if (y > this.all[n]) this.all[n] = y
          if (!loose && y > this.top[n]) this.top[n] = y
        }
      }
    }
  }
}

const TALL = 3.4 // metres over the ground past which a thing darkens no more
const CORNER = 1.5 // metres a corner's dark reaches

// bounced: the share of a lamp's light that comes round what is in its way, as
// it does between the walls of a room
export function lightMap(h: Heights, lamps: readonly Lamp[], bounced = 0): LightMap {
  const { w, d, cell } = h
  const light = new Float32Array(w * d * 4)
  const from = new Float32Array(w * d * 4)
  const about = new Float32Array(w * d)
  for (let n = 0; n < about.length; n++) about[n] = Math.min(h.all[n], h.ground[n] + TALL)
  soften(about, w, d, Math.max(1, Math.round(CORNER / cell)))
  for (let n = 0; n < about.length; n++) light[n * 4 + 3] = about[n]
  const weight = new Float32Array(w * d)
  for (const l of lamps) {
    const i0 = Math.max(0, Math.floor((l.x - l.reach - h.x0) / cell))
    const i1 = Math.min(w - 1, Math.ceil((l.x + l.reach - h.x0) / cell))
    const j0 = Math.max(0, Math.floor((l.z - l.reach - h.z0) / cell))
    const j1 = Math.min(d - 1, Math.ceil((l.z + l.reach - h.z0) / cell))
    for (let j = j0; j <= j1; j++) {
      for (let i = i0; i <= i1; i++) {
        const n = j * w + i
        const [x, z] = [h.x(i), h.z(j)]
        const [dx, dz] = [l.x - x, l.z - z]
        const dy = l.y - h.top[n]
        const far2 = dx * dx + dz * dz + dy * dy
        const edge = 1 - far2 / (l.reach * l.reach)
        if (edge <= 0) continue
        const seen = bounced + (1 - bounced) * reaches(h, x, h.top[n] + 0.2, z, l)
        if (seen <= 0) continue
        const much = (seen * edge * edge) / (far2 + 1.5)
        for (let k = 0; k < 3; k++) light[n * 4 + k] += l.color[k] * much
        // the nearest lamp is the one a face is turned to
        const by = much * much
        weight[n] += by
        from[n * 4] += dx * by
        from[n * 4 + 1] += dz * by
        from[n * 4 + 2] += l.y * by
      }
    }
  }
  for (let n = 0; n < weight.length; n++) if (weight[n] > 0) for (let k = 0; k < 3; k++) from[n * 4 + k] /= weight[n]
  // where no lamp reaches, the next place's directions, or the edge of a
  // shadow would be lit from nowhere
  for (let n = 0; n < weight.length; n++) {
    if (weight[n] > 0) continue
    for (const m of [n - 1, n + 1, n - w, n + w]) {
      if (!(weight[m] > 0)) continue
      for (let k = 0; k < 3; k++) from[n * 4 + k] = from[m * 4 + k]
      break
    }
  }
  return { w, d, cell, x0: h.x0, z0: h.z0, light, from }
}

// How much of a lamp is seen from a place, 0 to 1. What stands close to the
// lamp, its post or its window, does not hide it.
function reaches(h: Heights, x: number, y: number, z: number, l: Lamp): number {
  const far = Math.hypot(l.x - x, l.z - z)
  const n = Math.ceil(far / h.cell)
  let seen = 1
  for (let k = 1; k < n; k++) {
    const t = k / n
    if (far * (1 - t) < 0.9) break
    const i = Math.floor((x + (l.x - x) * t - h.x0) / h.cell)
    const j = Math.floor((z + (l.z - z) * t - h.z0) / h.cell)
    if (i < 0 || j < 0 || i >= h.w || j >= h.d) continue
    const over = h.top[j * h.w + i] - (y + (l.y - y) * t)
    if (over > 0) seen = Math.min(seen, 1 - over * 2.5)
    if (seen <= 0) return 0
  }
  return seen
}

// Evens a picture out over a radius, twice, so its edges are soft
function soften(a: Float32Array, w: number, d: number, r: number): void {
  const b = new Float32Array(a.length)
  const line = (from: Float32Array, to: Float32Array, n: number, step: number, lines: number, next: number) => {
    for (let l = 0; l < lines; l++) {
      const at = (i: number) => from[l * next + Math.min(n - 1, Math.max(0, i)) * step]
      let sum = 0
      for (let i = -r; i <= r; i++) sum += at(i)
      for (let i = 0; i < n; i++) {
        to[l * next + i * step] = sum / (2 * r + 1)
        sum += at(i + r + 1) - at(i - r)
      }
    }
  }
  for (let k = 0; k < 2; k++) {
    line(a, b, w, 1, d, w)
    line(b, a, d, w, w, 1)
  }
}

// A picture of numbers for the graphics card
export function numbers(a: Float32Array, w: number, d: number): THREE.DataTexture {
  const half = new Uint16Array(a.length)
  for (let i = 0; i < a.length; i++) half[i] = THREE.DataUtils.toHalfFloat(a[i])
  const t = new THREE.DataTexture(half, w, d, THREE.RGBAFormat, THREE.HalfFloatType)
  t.magFilter = t.minFilter = THREE.LinearFilter
  t.needsUpdate = true
  return t
}
