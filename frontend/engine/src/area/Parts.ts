import * as THREE from 'three/webgpu'
import type { Cover } from './GroundMap.ts'
import type { Lies } from './LandMesh.ts'
import { mulberry32 } from '../voxel/Noise.ts'
import type { SurfaceName } from '../render/Surfaces.ts'
import type { Made } from './Weld.ts'

// Placeholder piece models made in code (models as code: forge plan
// 300 › 11): low poly, flat shaded, one colour per part, in the art style's
// palette. Each model fills its unturned
// footprint, w × d cells of `cell` metres, centred on the origin with x east,
// z south and y up; the viewport turns and places it.

export const palette = {
  grass: 0x66783c,
  grassDark: 0x566833,
  dirt: 0x8a7150,
  earth: 0x9a8160,
  stone: 0x9a958c,
  stoneDark: 0x77726a,
  stoneBlack: 0x4a4748,
  tar: 0x2b2725,
  sailDark: 0x3d3b42,
  sailBrown: 0x8a5b3e,
  sail: 0xd9cfb8,
  iron: 0x26282b,
  thatch: 0x94784a,
  roofSlate: 0x5a5853,
  timber: 0x74503a,
  wood: 0x7b5a3a,
  beam: 0x46362a,
  bark: 0x5a4030,
  leaf: 0x5f7a38,
  leafDark: 0x486a3a,
  barley: 0xc7a54a,
  ripe: 0xa98638,
  furrow: 0x6d5236,
  window: 0xffb347,
  water: 0x3b5d7a,
  plank: 0x8c6a48,
  plankDark: 0x6f523a,
  plaster: 0xcdbfa6,
  fire: 0xff7a1a,
  cloth: 0x7d3b32,
  wool: 0xb9ad94,
  crock: 0xa86a4a,
  dusk: 0x6d86b0,
  milk: 0xf2efe6,
  tile: 0x875744,
  cobble: 0x857f76,
  glass: 0x5d6b73,
  daubWarm: 0xd3b88e,
  daubWhite: 0xddd6c6,
  daubRose: 0xc49a80,
  awning: 0x8c3a32,
  awningBlue: 0x3f5a72,
}

// The ground where no piece lays another
export const MEADOW = 0x60713a

// What each color of the palette is made of; one that is not here is plain
const made: Partial<Record<keyof typeof palette, SurfaceName>> = {
  grass: 'grass',
  grassDark: 'grass',
  dirt: 'earth',
  earth: 'earth',
  furrow: 'earth',
  stone: 'stone',
  stoneDark: 'stone',
  stoneBlack: 'stone',
  tar: 'boards',
  sailDark: 'cloth',
  sailBrown: 'cloth',
  sail: 'cloth',
  thatch: 'thatch',
  roofSlate: 'slate',
  timber: 'boards',
  wood: 'wood',
  beam: 'wood',
  plank: 'boards',
  plankDark: 'wood',
  bark: 'bark',
  leaf: 'leaves',
  leafDark: 'leaves',
  barley: 'straw',
  plaster: 'plaster',
  tile: 'slate',
  cobble: 'cobbles',
  daubWarm: 'plaster',
  daubWhite: 'plaster',
  daubRose: 'plaster',
  awning: 'cloth',
  awningBlue: 'cloth',
  cloth: 'cloth',
  wool: 'cloth',
}
const surfaceOf = new Map<number, SurfaceName>(Object.entries(made).map(([name, s]) => [palette[name as keyof typeof palette], s]))

// What the ground is where a color lies: grown over, bare earth, or cobbles.
// Earth is between the two, so that what is trodden lies about cobbles in grass.
const bare = new Set<number>([palette.dirt, palette.earth, palette.furrow])
export const coverOf = (color: number): Cover => (color === palette.cobble ? 'cobbles' : bare.has(color) ? 'earth' : 'grown')

const color = new THREE.Color()
const size = new THREE.Vector3()

// What a mesh of a piece is made of: as it says itself, or by its color. A
// beam is one piece of wood, where a wall of the same is boards.
export function madeOf(m: THREE.Mesh): Made {
  if (m.userData.made) return m.userData.made as Made
  const surface = surfaceOf.get(color.copy((m.material as THREE.MeshStandardNodeMaterial).color).getHex()) ?? 'plain'
  if (surface !== 'boards' && surface !== 'stone') return { surface }
  m.geometry.computeBoundingBox()
  m.geometry.boundingBox!.getSize(size)
  const sides = [size.x, size.y, size.z].sort((a, b) => b - a)
  if (surface === 'stone') return { surface: sides[1] < 0.5 ? 'plain' : 'stone' }
  return { surface: sides[1] < 0.5 ? 'wood' : 'boards' }
}

export function makes<T extends THREE.Object3D>(m: T, as: Made): T {
  m.userData.made = as
  return m
}

const materials = new Map<string, THREE.MeshStandardNodeMaterial>()

// One shared material per colour (and glow), so pieces batch well
export function material(color: number, emissive = 0): THREE.MeshStandardNodeMaterial {
  const k = `${color}:${emissive}`
  let m = materials.get(k)
  if (!m) {
    m = new THREE.MeshStandardNodeMaterial({ color, roughness: 0.9, metalness: 0, flatShading: true })
    if (emissive) {
      m.emissive = new THREE.Color(color)
      m.emissiveIntensity = emissive
    }
    materials.set(k, m)
  }
  return m
}

export function box(w: number, h: number, d: number, color: number, x: number, y: number, z: number, emissive = 0): THREE.Mesh {
  const m = new THREE.Mesh(new THREE.BoxGeometry(w, h, d), material(color, emissive))
  m.position.set(x, y + h / 2, z)
  m.castShadow = h > 0.2
  m.receiveShadow = true
  return m
}

// Says how a part lies on land that is not flat
export function lies<T extends THREE.Object3D>(m: T, how: Lies): T {
  m.userData.lies = how
  return m
}

// A long part, which follows the slopes it goes over
export function long(w: number, h: number, d: number, color: number, x: number, y: number, z: number): THREE.Mesh {
  return lies(box(w, h, d, color, x, y, z), { how: 'long', w, h, d })
}

// A gable roof: a triangular prism along x, its ridge h above its base
export function gable(w: number, h: number, d: number, color: number, x: number, y: number, z: number): THREE.Mesh {
  const hw = w / 2
  const hd = d / 2
  // prettier-ignore
  const v = new Float32Array([
    -hw, 0, -hd,  hw, h, 0,  hw, 0, -hd,   -hw, 0, -hd,  -hw, h, 0,  hw, h, 0, // north slope
    -hw, 0, hd,   hw, h, 0,  -hw, h, 0,    -hw, 0, hd,   hw, 0, hd,  hw, h, 0, // south slope
    -hw, 0, -hd, -hw, 0, hd, -hw, h, 0, // west gable
    hw, 0, -hd,   hw, h, 0,  hw, 0, hd, // east gable
    -hw, 0, -hd,  hw, 0, -hd, hw, 0, hd,   -hw, 0, -hd,  hw, 0, hd,  -hw, 0, hd, // under it
  ])
  const g = new THREE.BufferGeometry()
  g.setAttribute('position', new THREE.BufferAttribute(v, 3))
  g.computeVertexNormals()
  const m = new THREE.Mesh(g, material(color))
  m.position.set(x, y, z)
  m.castShadow = true
  m.receiveShadow = true
  return m
}

// A roof over walls w × d, its ridge h above them along x: two slopes as thick
// as what they are laid of, which stand out over the walls, a cap on the ridge,
// boards along the edges, and the wall going on up under it at both ends
export function roof(w: number, h: number, d: number, color: number, wall: number, x: number, y: number, z: number, thick = 0.35): THREE.Group {
  const g = new THREE.Group()
  const [over, ends] = [0.6, 0.55]
  const slope = Math.atan2(h, d / 2)
  const out = d / 2 + over
  const length = out / Math.cos(slope)
  g.add(gable(w, h, d, wall, 0, 0, 0))
  for (const side of [-1, 1]) {
    const lay = (long: number, high: number, deep: number, c: number, at: number, up: number) => {
      const m = box(long, high, deep, c, 0, 0, 0)
      m.castShadow = true
      m.rotation.x = side * slope
      // up from the middle of the slope, and along the ridge
      m.position.set(at, h - (out / 2) * Math.tan(slope) + up * Math.cos(slope), side * (out / 2 + up * Math.sin(slope)))
      g.add(m)
    }
    lay(w + 2 * ends, thick, length, color, 0, thick / 2)
    for (const end of [-1, 1]) lay(0.14, thick + 0.16, length, palette.beam, end * (w / 2 + ends), thick / 2 - 0.05)
  }
  g.add(box(w + 2 * ends, 0.24, 0.6, color, 0, h + thick / Math.cos(slope) - 0.24, 0))
  g.position.set(x, y, z)
  return g
}

// What lies so close on a wall that nobody misses its shadow
export function flush<T extends THREE.Object3D>(g: T): T {
  g.traverse((o) => (o.castShadow = false))
  return g
}

// The timbers of a half-timbered wall, on its plaster: posts where it says
// (metres from its middle), beams along its foot, its top and between, and a
// brace in each bay that is left closed
export function timbers(w: number, h: number, posts: readonly number[], braced: readonly number[], rail = h * 0.5): THREE.Group {
  const g = new THREE.Group()
  const beam = (bw: number, bh: number, x: number, y: number) => g.add(box(bw, bh, 0.16, palette.beam, x, y, 0))
  for (const y of [0, h - 0.28]) beam(w, 0.28, 0, y)
  for (const x of posts) beam(0.28, h, x, 0)
  for (const i of braced) {
    const [a, b] = [posts[i], posts[i + 1]]
    beam(b - a, 0.2, (a + b) / 2, rail - 0.1)
    // crossed below the rail, and one leaning above it
    for (const [low, high, ways] of [[0.2, rail, [1, -1]], [rail, h - 0.2, [i % 2 ? 1 : -1]]] as const) {
      for (const way of ways) {
        const m = box(Math.hypot(b - a, high - low) - 0.1, 0.18, 0.13, palette.beam, (a + b) / 2, 0, 0)
        m.position.y = (low + high) / 2
        m.rotation.z = way * Math.atan2(high - low, b - a)
        g.add(m)
      }
    }
  }
  return flush(g)
}

// Something made for a wall that looks south, stood in one that looks another way
export function facing<T extends THREE.Object3D>(o: T, x: number, y: number, z: number, turn = 0): T {
  o.position.set(x, y, z)
  o.rotation.y = turn
  return o
}

// A window in a wall that looks south (or, turned, another way): panes in a
// frame with a cross, a sill and, if there is room, two shutters
export function casement(x: number, y: number, z: number, turn = 0, lit = true, shutters = true): THREE.Group {
  const g = new THREE.Group()
  g.add(lit ? box(1.1, 1.1, 0.1, palette.window, 0, 0, 0, 1.6) : box(1.1, 1.1, 0.1, palette.glass, 0, 0, 0))
  g.add(box(0.08, 1.1, 0.14, palette.beam, 0, 0, 0.02), box(1.1, 0.08, 0.14, palette.beam, 0, 0.5, 0.02))
  for (const side of [-1, 1]) {
    g.add(box(0.14, 1.3, 0.2, palette.beam, side * 0.6, -0.1, 0.02))
    if (shutters) g.add(box(0.56, 1.24, 0.1, palette.plankDark, side * 0.98, -0.07, 0.02))
  }
  g.add(box(1.34, 0.16, 0.22, palette.beam, 0, 1.1, 0.02), box(1.5, 0.14, 0.36, palette.beam, 0, -0.2, 0.08))
  g.position.set(x, y, z)
  g.rotation.y = turn
  return flush(g)
}

export function ground(W: number, D: number, color = palette.grass): THREE.Mesh {
  const m = box(W, 0.3, D, color, 0, -0.3, 0)
  m.castShadow = false
  return lies(m, { how: 'slab', color })
}

// A road strip from (x1, z1) to (x2, z2), axis-aligned
export function strip(x1: number, z1: number, x2: number, z2: number, width: number, color = palette.dirt): THREE.Mesh {
  const w = Math.abs(x2 - x1) + width
  const d = Math.abs(z2 - z1) + width
  const x = (x1 + x2) / 2
  const z = (z1 + z2) / 2
  const m = box(w, 0.06, d, color, x, 0, z)
  m.castShadow = false
  // prettier-ignore
  return lies(m, { how: 'flat', color, outline: [[x - w / 2, z - d / 2], [x + w / 2, z - d / 2], [x + w / 2, z + d / 2], [x - w / 2, z + d / 2]] })
}

// A stream of chance of its own for how something looks: it takes so many
// numbers from where the piece's come from, whatever it needs, so that a new
// look leaves the trees of every area already laid out where they stand
export function apart(rand: () => number, takes: number): () => number {
  let seed = 0
  for (let i = 0; i < takes; i++) seed = (seed * 31 + Math.floor(rand() * 2 ** 31)) >>> 0
  return mulberry32(seed)
}

// What a character cannot walk through, as rectangles [minX, minZ, maxX,
// maxZ] in the model's own (unturned) metres (userData.blockers)
export function blockers(g: THREE.Group, rects: [number, number, number, number][]): void {
  g.userData.blockers = [...((g.userData.blockers as [number, number, number, number][] | undefined) ?? []), ...rects]
}

// Windows and doors are lit from inside: emissive, and the viewport adds a
// point light where a model names one (userData.lights)
export function lights(g: THREE.Group, points: [number, number, number][]): void {
  g.userData.lights = points
}

// Where a character stands to go through a model's door, in the
// model's own metres (userData.door): the viewport walks there, then
// travels to the area the door leads to; arriving from that area, the
// character starts there
export function door(g: THREE.Group, x: number, z: number): void {
  g.userData.door = [x, z]
}
