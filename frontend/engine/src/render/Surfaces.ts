import * as THREE from 'three/webgpu'
import { mulberry32 } from '../voxel/Noise.ts'

// What things are made of, as it is seen (forge 395a): grass, stone, thatch.
// Each surface is a small tile made in code from a height, with the light on
// that height painted in, so that a flat wall of two triangles shows its
// stones. All of them are layers of one texture, which lets a whole area be
// drawn with one material. A tile holds how much lighter or darker than its
// colour a place is (128 is as it is), and its height beside it.

export const SIZE = 256

export interface Surface {
  metres: number // that a tile is wide
  grain?: boolean // runs along the longest side of what it is on
  relief?: number // how strongly the light on its heights is painted in (2.2)
  draw(t: Tile): void
}

// A tile being made: heights and shades, both over 0 to 1
export class Tile {
  readonly height = new Float32Array(SIZE * SIZE)
  readonly shade = new Float32Array(SIZE * SIZE).fill(1)
  // how much warmer (or, below 0, cooler) than its colour
  readonly warm = new Float32Array(SIZE * SIZE)
  readonly rand: () => number

  constructor(seed: number) {
    this.rand = mulberry32(seed)
  }

  each(f: (i: number, u: number, v: number) => void): void {
    for (let y = 0; y < SIZE; y++) for (let x = 0; x < SIZE; x++) f(y * SIZE + x, x / SIZE, y / SIZE)
  }

  // Cloudy noise over 0 to 1 that goes on over the tile's edges; cells of it
  // across and down, halved octave by octave
  noise(across: number, down = across, octaves = 4): Float32Array {
    const out = new Float32Array(SIZE * SIZE)
    let [amp, sum] = [1, 0]
    for (let o = 0; o < octaves && Math.max(across, down) <= SIZE / 2; o++) {
      const grid = Float32Array.from({ length: across * down }, () => this.rand())
      this.each((i, u, v) => {
        const [x, y] = [u * across, v * down]
        const [x0, y0] = [Math.floor(x), Math.floor(y)]
        const [tx, ty] = [smooth(x - x0), smooth(y - y0)]
        const at = (a: number, b: number) => grid[(b % down) * across + (a % across)]
        const top = at(x0, y0) + (at(x0 + 1, y0) - at(x0, y0)) * tx
        const low = at(x0, y0 + 1) + (at(x0 + 1, y0 + 1) - at(x0, y0 + 1)) * tx
        out[i] += amp * (top + (low - top) * ty)
      })
      sum += amp
      amp *= 0.55
      across *= 2
      down *= 2
    }
    for (let i = 0; i < out.length; i++) out[i] = Math.min(1, Math.max(0, (out[i] / sum - 0.5) * 1.5 + 0.5))
    return out
  }

  // Lays a stroke: a line that swells in its middle and stands over what it crosses
  stroke(x: number, y: number, dx: number, dy: number, wide: number, high: number, shade: number, warm = 0): void {
    const n = Math.ceil(Math.hypot(dx, dy) * SIZE * 1.5)
    for (let k = 0; k <= n; k++) {
      const t = k / n
      const w = wide * Math.sin(Math.PI * Math.min(0.95, 0.15 + t * 0.85))
      const r = Math.max(0.5, w * SIZE)
      const [cx, cy] = [(x + dx * t) * SIZE, (y + dy * t) * SIZE]
      for (let b = Math.floor(cy - r); b <= cy + r; b++) {
        for (let a = Math.floor(cx - r); a <= cx + r; a++) {
          const d = Math.hypot(a - cx, b - cy) / r
          if (d > 1) continue
          const i = wrap(b) * SIZE + wrap(a)
          const h = high * (0.6 + 0.4 * t) * (1 - d * d * 0.5)
          if (h < this.height[i]) continue
          this.height[i] = h
          this.shade[i] = shade * (0.8 + 0.3 * t)
          this.warm[i] = warm
        }
      }
    }
  }

  // The tile's texels: the light comes from over its upper left
  texels(depth: number): Uint8Array {
    const out = new Uint8Array(SIZE * SIZE * 4)
    const h = this.height
    let mean = 0
    const lit = new Float32Array(h.length)
    this.each((i, u, v) => {
      const [x, y] = [Math.round(u * SIZE), Math.round(v * SIZE)]
      const dx = h[y * SIZE + wrap(x + 1)] - h[y * SIZE + wrap(x - 1)]
      const dy = h[wrap(y + 1) * SIZE + x] - h[wrap(y - 1) * SIZE + x]
      lit[i] = this.shade[i] * (1 + Math.max(-0.5, Math.min(0.6, (dx * 0.5 - dy) * depth)))
      mean += lit[i] / h.length
    })
    for (let i = 0; i < h.length; i++) {
      const s = (lit[i] / mean) * 128
      out[i * 4] = byte(s * (1 + this.warm[i] * 0.5))
      out[i * 4 + 1] = byte(s * (1 + this.warm[i] * 0.12))
      out[i * 4 + 2] = byte(s * (1 - this.warm[i] * 0.5))
      out[i * 4 + 3] = byte(h[i] * 255)
    }
    return out
  }
}

const byte = (v: number) => Math.max(0, Math.min(255, Math.round(v)))
const wrap = (v: number) => ((v % SIZE) + SIZE) % SIZE
const smooth = (t: number) => t * t * (3 - 2 * t)
const step = (a: number, b: number, v: number) => smooth(Math.max(0, Math.min(1, (v - a) / (b - a))))

// Blocks in rows, each row shifted, with worn corners: stones, boards, slates
function blocks(t: Tile, rows: number, across: number, o: { gap: number; worn: number; uneven: number; slope?: number }): void {
  const rough = t.noise(12)
  const wob = t.noise(6, 6, 3)
  const offs = Array.from({ length: rows }, (_, r) => (r % 2) / 2 / across + (t.rand() - 0.5) * (0.3 / across))
  const tone = Array.from({ length: rows * across }, () => [t.rand(), t.rand()])
  // where one block ends and the next begins differs from row to row
  const cuts = Array.from({ length: rows * across }, () => (t.rand() - 0.5) * o.uneven)
  t.each((i, u, v) => {
    const y = (v + (wob[i] - 0.5) * o.worn * 0.06) * rows
    const r = ((Math.floor(y) % rows) + rows) % rows
    const fy = y - Math.floor(y)
    const x = (((u + offs[r] + (wob[i] - 0.5) * o.worn * 0.06) % 1) + 1) % 1 * across
    let c = Math.floor(x)
    const cut = (k: number) => (((k % across) + across) % across === 0 ? 0 : cuts[r * across + (((k % across) + across) % across)])
    if (x < c + cut(c)) c--
    else if (x >= c + 1 + cut(c + 1)) c++
    const [from, to] = [c + cut(c), c + 1 + cut(c + 1)]
    const k = r * across + (((c % across) + across) % across)
    const ex = Math.min(x - from, to - x) / across
    const ey = Math.min(fy, 1 - fy) / rows
    const edge = step(0, o.gap, Math.min(ex, ey))
    const [a, b] = tone[k]
    t.height[i] = edge * (0.55 + a * 0.2 + rough[i] * 0.25) * (o.slope ? 1 - o.slope * (1 - fy) : 1)
    t.shade[i] = (0.5 + 0.5 * edge) * (0.84 + a * 0.3) * (0.88 + rough[i] * 0.24)
    t.warm[i] = (b - 0.5) * 0.3
  })
}

// Lines along the tile, as in wood
function grain(t: Tile, deep: number): void {
  const fine = t.noise(3, 48, 3)
  const wide = t.noise(2, 12, 3)
  t.each((i) => {
    t.shade[i] *= 1 - deep * 0.5 + deep * (fine[i] * 0.55 + wide[i] * 0.45)
    t.height[i] = Math.min(1, t.height[i] * 0.85 + fine[i] * 0.12)
  })
}

const SURFACES = {
  // No surface in particular: a little uneven, so nothing is quite flat
  plain: {
    metres: 4,
    draw(t) {
      const n = t.noise(5, 5, 5)
      t.each((i) => {
        t.height[i] = n[i]
        t.shade[i] = 0.9 + n[i] * 0.2
      })
    },
  },
  grass: {
    metres: 5,
    relief: 0.7,
    draw(t) {
      // fine patches alone: broad ones would be seen to come again every five metres
      const n = t.noise(14, 14, 3)
      t.each((i) => {
        t.height[i] = n[i] * 0.25
        t.shade[i] = 0.78 + n[i] * 0.1
      })
      for (let i = 0; i < 5200; i++) {
        const [x, y] = [t.rand(), t.rand()]
        const thick = n[Math.floor(y * SIZE) * SIZE + Math.floor(x * SIZE)]
        if (t.rand() > 0.25 + thick) continue
        t.stroke(x, y, (t.rand() - 0.5) * 0.03, -0.02 - t.rand() * 0.03, 0.0035, 0.3 + thick * 0.4 + t.rand() * 0.3, 0.8 + thick * 0.25 + t.rand() * 0.22, (t.rand() - 0.35) * 0.35)
      }
    },
  },
  earth: {
    metres: 5,
    draw(t) {
      const n = t.noise(4, 4, 6)
      const fine = t.noise(32, 32, 3)
      t.each((i) => {
        t.height[i] = n[i] * 0.55 + fine[i] * 0.2
        t.shade[i] = 0.82 + n[i] * 0.26 + fine[i] * 0.1
      })
      for (let i = 0; i < 260; i++) {
        const big = t.rand() ** 3
        const [x, y, a] = [t.rand(), t.rand(), t.rand() * 6.28]
        t.stroke(x, y, Math.cos(a) * 0.008, Math.sin(a) * 0.006, 0.003 + big * 0.009, 0.6 + big * 0.4, 1 + t.rand() * 0.25, -0.2)
      }
    },
  },
  stone: { metres: 4, draw: (t) => blocks(t, 7, 5, { gap: 0.016, worn: 1, uneven: 0.5 }) },
  rock: {
    metres: 6,
    draw(t) {
      const n = t.noise(3, 5, 6)
      const m = t.noise(6, 12, 4)
      t.each((i) => {
        const ledge = Math.abs(n[i] - 0.5) * 2
        t.height[i] = ledge * 0.6 + m[i] * 0.4
        t.shade[i] = 0.78 + ledge * 0.2 + m[i] * 0.22
      })
    },
  },
  boards: {
    metres: 2,
    grain: true,
    draw(t) {
      blocks(t, 8, 1, { gap: 0.007, worn: 0.1, uneven: 0 })
      grain(t, 0.34)
    },
  },
  wood: {
    metres: 2,
    grain: true,
    draw(t) {
      t.height.fill(0.5)
      grain(t, 0.45)
    },
  },
  bark: {
    metres: 2,
    draw(t) {
      const n = t.noise(20, 3, 3)
      t.each((i) => {
        t.height[i] = n[i]
        t.shade[i] = 0.7 + n[i] * 0.5
      })
    },
  },
  thatch: {
    metres: 3,
    relief: 1,
    draw(t) {
      t.each((i) => (t.shade[i] = 0.55))
      // laid in courses from the eaves up, each over the one below it
      for (let row = 5; row >= 0; row--) {
        for (let i = 0; i < 620; i++) {
          const y = (row + t.rand() * 0.3) / 6
          t.stroke(t.rand(), y, (t.rand() - 0.5) * 0.03, 0.14 + t.rand() * 0.06, 0.0045, 0.35 + t.rand() * 0.5, 0.72 + t.rand() * 0.4, (t.rand() - 0.4) * 0.4)
        }
      }
      const n = t.noise(4)
      t.each((i, _, v) => {
        t.shade[i] *= (0.8 + 0.3 * step(0, 0.35, (v * 6) % 1)) * (0.85 + n[i] * 0.3)
      })
    },
  },
  slate: { metres: 3, draw: (t) => blocks(t, 9, 7, { gap: 0.006, worn: 0.25, uneven: 0.25, slope: 0.6 }) },
  plaster: {
    metres: 4,
    draw(t) {
      const n = t.noise(3, 3, 6)
      const fine = t.noise(40, 40, 2)
      t.each((i) => {
        t.height[i] = n[i] * 0.5 + fine[i] * 0.12
        t.shade[i] = 0.86 + n[i] * 0.22
        t.warm[i] = (0.5 - n[i]) * 0.25
      })
    },
  },
  leaves: {
    metres: 3,
    relief: 0.75,
    draw(t) {
      t.each((i) => (t.shade[i] = 0.55))
      for (let i = 0; i < 2600; i++) {
        const a = t.rand() * 6.28
        const high = 0.2 + t.rand() * 0.8
        t.stroke(t.rand(), t.rand(), Math.cos(a) * 0.028, Math.sin(a) * 0.028, 0.0095, high, 0.6 + high * 0.55, (t.rand() - 0.4) * 0.4)
      }
    },
  },
  straw: {
    metres: 2,
    relief: 0.8,
    draw(t) {
      t.each((i) => (t.shade[i] = 0.5))
      for (let i = 0; i < 2600; i++) t.stroke(t.rand(), t.rand(), (t.rand() - 0.5) * 0.05, -0.1 - t.rand() * 0.14, 0.0045, 0.25 + t.rand() * 0.7, 0.72 + t.rand() * 0.5, (t.rand() - 0.5) * 0.35)
    },
  },
  cloth: {
    metres: 1,
    draw(t) {
      const n = t.noise(5)
      t.each((i, u, v) => {
        const weave = Math.sin(u * 64 * Math.PI) * Math.sin(v * 64 * Math.PI)
        t.height[i] = 0.5 + weave * 0.12 + n[i] * 0.2
        t.shade[i] = 0.86 + n[i] * 0.24
      })
    },
  },
  snow: {
    metres: 7,
    draw(t) {
      const n = t.noise(3, 3, 4)
      const fine = t.noise(64, 64, 1)
      t.each((i) => {
        t.height[i] = n[i]
        t.shade[i] = 0.93 + n[i] * 0.1 + fine[i] * 0.03
        t.warm[i] = (n[i] - 0.5) * 0.12
      })
    },
  },
  cobbles: { metres: 3, draw: (t) => blocks(t, 10, 9, { gap: 0.012, worn: 2.2, uneven: 0.35 }) },
} satisfies Record<string, Surface>

export type SurfaceName = keyof typeof SURFACES
export const surfaces: Readonly<Record<SurfaceName, Surface>> = SURFACES
export const surfaceNames = Object.keys(SURFACES) as SurfaceName[]
export const layerOf = (s: SurfaceName): number => surfaceNames.indexOf(s)

export function tileOf(name: SurfaceName): Uint8Array {
  const t = new Tile(layerOf(name) * 977 + 11)
  const s = surfaces[name]
  s.draw(t)
  return t.texels(s.relief ?? 2.2)
}

let all: THREE.DataArrayTexture | null = null

// All the surfaces, made when the first area is drawn and kept
export function surfaceTexture(): THREE.DataArrayTexture {
  if (all) return all
  const data = new Uint8Array(SIZE * SIZE * 4 * surfaceNames.length)
  surfaceNames.forEach((n, i) => data.set(tileOf(n), i * SIZE * SIZE * 4))
  const t = new THREE.DataArrayTexture(data, SIZE, SIZE, surfaceNames.length)
  t.format = THREE.RGBAFormat
  t.wrapS = t.wrapT = THREE.RepeatWrapping
  t.magFilter = THREE.LinearFilter
  t.minFilter = THREE.LinearMipmapLinearFilter
  t.generateMipmaps = true
  t.anisotropy = 2
  t.needsUpdate = true
  return (all = t)
}
