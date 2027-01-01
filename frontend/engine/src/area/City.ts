import * as THREE from 'three/webgpu'
import { box, casement, door, facing, flush, ground, lies, long, material, palette, roof } from './Parts.ts'
import { roomModel } from './Rooms.ts'
import { barrel, crate, lantern, pick, round, sign, type Built, type Rand } from './Town.ts'

// The pieces of a walled city, beside a town's houses: a wall with towers and
// a gate, a castle, a temple, canals with their bridges, a quay and a ship,
// stores and halls of stone, and what stands in a square. All of stone and
// boards in the palette's colours, made by chance from the piece's own stream.

const WALL = 6.4 // metres high to its walk
const THICK = 2.2

// Several parts that stand as one where the land slopes
function one(...parts: THREE.Object3D[]): THREE.Group {
  const g = new THREE.Group()
  g.add(...parts)
  return g
}

// A roof that comes to a point, over a square or a round tower
function spire(r: number, h: number, color: number, x: number, y: number, z: number, sides = 4): THREE.Mesh {
  const m = new THREE.Mesh(new THREE.ConeGeometry(r, h, sides), material(color))
  m.position.set(x, y + h / 2, z)
  if (sides === 4) m.rotation.y = Math.PI / 4
  m.castShadow = m.receiveShadow = true
  return m
}

// The teeth along the top of a wall, from one end to the other
function teeth(g: THREE.Object3D, x1: number, z1: number, x2: number, z2: number, y: number, color = palette.stone): void {
  const n = Math.max(1, Math.round(Math.hypot(x2 - x1, z2 - z1) / 1.6))
  for (let i = 0; i < n; i++) {
    const t = (i + 0.5) / n
    g.add(box(x1 === x2 ? 0.5 : 0.85, 0.8, z1 === z2 ? 0.5 : 0.85, color, x1 + (x2 - x1) * t, y, z1 + (z2 - z1) * t))
  }
}

// A stretch of the wall from (x1, z1) to (x2, z2), which follows the land:
// its teeth on the side that `out` says, 1 for north or east
function curtain(g: THREE.Group, b: Built, x1: number, z1: number, x2: number, z2: number, out = -1): void {
  const along = z1 === z2
  const [w, d] = along ? [Math.abs(x2 - x1), THICK] : [THICK, Math.abs(z2 - z1)]
  const [x, z] = [(x1 + x2) / 2, (z1 + z2) / 2]
  g.add(long(w, WALL, d, palette.stone, x, 0, z), long(w + (along ? 0 : 0.3), 0.3, d + (along ? 0.3 : 0), palette.stoneDark, x, WALL, z))
  const side = (out * (THICK - 0.5)) / 2
  if (along) teeth(g, x1, z + side, x2, z + side, WALL + 0.3)
  else teeth(g, x + side, z1, x + side, z2, WALL + 0.3)
  b.blockers.push([x - w / 2, z - d / 2, x + w / 2, z + d / 2])
}

// A square tower with teeth round its top, and a roof if it has one
function tower(b: Built, x: number, z: number, w: number, h: number, cap: number | null, color = palette.stone): THREE.Group {
  const t = one(box(w, h, w, color, 0, 0, 0), box(w + 0.5, 0.5, w + 0.5, palette.stoneDark, 0, h, 0), box(w + 0.3, 0.6, w + 0.3, palette.stoneDark, 0, 0, 0))
  const e = w / 2
  for (const s of [-1, 1]) {
    teeth(t, -e, s * e, e, s * e, h + 0.5, color)
    teeth(t, s * e, -e + 0.9, s * e, e - 0.9, h + 0.5, color)
    t.add(flush(box(0.28, 1.3, 0.1, palette.beam, 0, h * 0.62, s * (e + 0.02))), flush(box(0.1, 1.3, 0.28, palette.beam, s * (e + 0.02), h * 0.62, 0)))
  }
  if (cap !== null) t.add(spire(w * 0.62, w * 0.75, cap, 0, h + 0.5, 0))
  t.position.set(x, 0, z)
  b.blockers.push([x - e, z - e, x + e, z + e])
  return t
}

// A round one, with a pointed roof
function turret(b: Built, x: number, z: number, r: number, h: number, cap: number): THREE.Group {
  const t = one(round(r, h, palette.stone, 0, 0, 0, r * 1.08, 10), round(r + 0.3, 0.5, palette.stoneDark, 0, h, 0, r + 0.1, 10), spire(r + 0.5, r * 1.9, cap, 0, h + 0.5, 0, 10))
  for (let i = 0; i < 4; i++) t.add(flush(facing(box(0.26, 1.2, 0.1, palette.beam, 0, 0, 0), Math.sin((i * Math.PI) / 2) * (r + 0.02), h * 0.7, Math.cos((i * Math.PI) / 2) * (r + 0.02), (i * Math.PI) / 2)))
  t.position.set(x, 0, z)
  b.blockers.push([x - r, z - r, x + r, z + r])
  return t
}

// A tall narrow window of a hall or a temple, lit
const slit = (x: number, y: number, z: number, turn: number, h = 2.6, lit = true): THREE.Object3D => flush(facing(one(box(0.7, h, 0.1, lit ? palette.window : palette.glass, 0, 0, 0, lit ? 1.5 : 0), box(0.9, 0.16, 0.16, palette.stoneDark, 0, -0.16, 0.02), box(0.9, 0.16, 0.16, palette.stoneDark, 0, h, 0.02)), x, y, z, turn))

// A canal's water between its kerbs, from (x1, z1) to (x2, z2)
function channel(g: THREE.Group, b: Built, x1: number, z1: number, x2: number, z2: number): void {
  const [w, d] = [Math.abs(x2 - x1), Math.abs(z2 - z1)]
  const m = box(w, 0.08, d, palette.water, (x1 + x2) / 2, 0.04, (z1 + z2) / 2)
  m.castShadow = false
  g.add(m)
  b.blockers.push([Math.min(x1, x2) - 0.3, Math.min(z1, z2) - 0.3, Math.max(x1, x2) + 0.3, Math.max(z1, z2) + 0.3])
}
const kerb = (x1: number, z1: number, x2: number, z2: number) => box(Math.abs(x2 - x1) + 0.4, 0.36, Math.abs(z2 - z1) + 0.4, palette.stoneDark, (x1 + x2) / 2, 0, (z1 + z2) / 2)

// A vat or a pit, with what stands in it
function vat(g: THREE.Group, b: Built, x: number, z: number, r: number, h: number, wall: number, holds: number): void {
  g.add(round(r, h, wall, x, 0, z, r * 1.05, 9), round(r - 0.14, 0.04, holds, x, h, z, r - 0.14, 9))
  b.blockers.push([x - r, z - r, x + r, z + r])
}

// Cloth or hides hung on a line between two posts
function hung(g: THREE.Group, rand: Rand, x: number, z: number, wide: number, colors: readonly number[], high = 2.3): void {
  for (const s of [-1, 1]) g.add(box(0.14, high + 0.2, 0.14, palette.beam, x + (s * wide) / 2, 0, z))
  g.add(flush(box(wide, 0.04, 0.04, palette.beam, x, high, z)))
  const n = Math.floor(wide / 0.95)
  for (let i = 0; i < n; i++) {
    const long = 1 + rand() * 0.8
    g.add(flush(box(0.8, long, 0.05, pick(rand, colors), x + (i - (n - 1) / 2) * 0.95, high - long, z)))
  }
}

// A kettle of pitch over its fire, as shipwrights keep going on a quay
function kettle(g: THREE.Group, b: Built, x: number, z: number): void {
  for (let i = 0; i < 3; i++) g.add(box(0.4, 0.45, 0.4, palette.stoneDark, x + Math.sin(i * 2.1) * 0.75, 0, z + Math.cos(i * 2.1) * 0.75))
  g.add(box(0.8, 0.22, 0.8, palette.fire, x, 0.02, z, 2.2), round(0.78, 0.85, palette.iron, x, 0.45, z, 0.5, 9), round(0.66, 0.04, palette.tar, x, 1.3, z, 0.66, 9), box(0.08, 0.08, 1.5, palette.wood, x + 0.2, 1.36, z + 0.5))
  b.blockers.push([x - 0.9, z - 0.9, x + 0.9, z + 0.9])
  b.lights.push([x, 0.7, z + 0.9])
  b.smoke.push([x, 1.6, z])
}

// A ship by her measures: how long, how broad and how high her side is, her
// castles fore and aft, her colours, and her masts (where along her from -0.5
// at the bow, how tall, how many yards)
interface Ship {
  long: number
  beam: number
  high: number
  fore: number
  aft: number
  hull: number
  trim: number
  sail: number
  masts: [number, number, number][]
  set?: boolean // her sail is set, not furled
  lit?: boolean // lanterns at her bow and stern, and windows in her stern
  small?: boolean // an open boat
}

// How broad she is along her length, from bow to stern
const LINES = [0.05, 0.4, 0.7, 0.89, 0.98, 1, 1, 0.97, 0.92, 0.84, 0.74]

// A skin over stations along z: at each [z, half its breadth below, how high
// that is, half its breadth above, how high], on both sides, with a top if it
// has one and its ends closed. Seen from both sides.
function skin(st: readonly (readonly [number, number, number, number, number])[], color: number, top = false, ends = true): THREE.Mesh {
  const v: number[] = []
  const quad = (a: number[], b: number[], c: number[], d: number[]) => v.push(...a, ...b, ...c, ...a, ...c, ...d, ...c, ...b, ...a, ...d, ...c, ...a)
  for (let i = 0; i + 1 < st.length; i++) {
    const [z1, a1, l1, b1, h1] = st[i]
    const [z2, a2, l2, b2, h2] = st[i + 1]
    for (const s of [-1, 1]) quad([s * a1, l1, z1], [s * b1, h1, z1], [s * b2, h2, z2], [s * a2, l2, z2])
    if (top) quad([-b1, h1, z1], [b1, h1, z1], [b2, h2, z2], [-b2, h2, z2])
  }
  if (ends) for (const [z, a, l, b, h] of [st[0], st[st.length - 1]]) quad([-a, l, z], [a, l, z], [b, h, z], [-b, h, z])
  const g = new THREE.BufferGeometry()
  g.setAttribute('position', new THREE.Float32BufferAttribute(v, 3))
  g.computeVertexNormals()
  const m = new THREE.Mesh(g, material(color))
  m.castShadow = m.receiveShadow = true
  return m
}

// Her hull and what is built on it; bare, without what is carried on deck
function hull(of: Ship, bare = false): THREE.Group {
  const s = new THREE.Group()
  const n = LINES.length - 1
  const half = of.beam / 2
  const z = (i: number) => (i / n - 0.5) * of.long
  // she rises to her ends
  const deck = (i: number) => of.high + 0.55 * (2 * (i / n) - 1) ** 2 * (of.small ? 0.5 : 1)
  const rail = of.small ? 0.28 : 0.75
  const all = LINES.map((_, i) => i)
  // from her keel out to the turn of her side, up to her deck, and her rail over it
  s.add(skin(all.map((i) => [z(i), 0.1, 0, half * LINES[i] * 0.8, of.high * 0.4]), of.hull))
  s.add(skin(all.map((i) => [z(i), half * LINES[i] * 0.8, of.high * 0.4, half * LINES[i], deck(i)]), of.hull))
  s.add(skin(all.map((i) => [z(i), half * LINES[i] - 0.1, deck(i) - 0.12, half * LINES[i] - 0.1, deck(i) - 0.1]), palette.plank, true, false))
  s.add(skin(all.map((i) => [z(i), half * LINES[i], deck(i), half * LINES[i], deck(i) + rail]), of.hull, false, true))
  s.add(flush(skin(all.map((i) => [z(i), half * LINES[i] + 0.03, deck(i) - 0.55, half * LINES[i] + 0.03, deck(i) - 0.2]), of.trim, false, false)))
  s.add(flush(skin(all.map((i) => [z(i), half * LINES[i] + 0.04, deck(i) + rail - 0.02, half * LINES[i] + 0.04, deck(i) + rail + 0.1]), palette.beam, false, false)))
  // a castle over some of her stations: its walls, its deck and its rail
  const castle = (from: number, to: number, up: number) => {
    const part = all.slice(from, to + 1)
    s.add(skin(part.map((i) => [z(i), half * LINES[i], deck(i), half * LINES[i] + 0.12, deck(i) + up]), of.hull, true))
    s.add(skin(part.map((i) => [z(i), half * LINES[i] + 0.1, deck(i) + up + 0.02, half * LINES[i] + 0.1, deck(i) + up + 0.04]), palette.plank, true, false))
    s.add(skin(part.map((i) => [z(i), half * LINES[i] + 0.12, deck(i) + up, half * LINES[i] + 0.12, deck(i) + up + 0.7]), of.hull))
    s.add(flush(skin(part.map((i) => [z(i), half * LINES[i] + 0.16, deck(i) + up - 0.45, half * LINES[i] + 0.16, deck(i) + up - 0.15]), of.trim, false, false)))
  }
  if (of.fore) castle(0, 2, of.fore)
  if (of.aft) castle(n - 3, n, of.aft)
  // her stem and her rudder
  s.add(box(0.26, deck(0) + of.fore + 1.2, 0.4, of.hull, 0, 0, z(0) - 0.1), box(0.2, of.high, 0.7, of.hull, 0, 0, z(n) + 0.3))
  if (of.small) {
    for (const i of [3, 6, 8]) s.add(box(of.beam * LINES[i] - 0.2, 0.08, 0.4, palette.plank, 0, of.high - 0.25, z(i)))
    return s
  }
  if (bare) return s
  const flat = of.high + 0.02
  // a hatch, and what is carried
  s.add(box(of.beam * 0.4, 0.3, 2.6, palette.plankDark, 0, flat, z(4) + 0.6), flush(box(of.beam * 0.4 + 0.2, 0.08, 0.2, palette.beam, 0, flat + 0.3, z(4) + 0.6)))
  for (let i = 0; i < 3; i++) s.add(round(0.34, 0.9, palette.plank, -of.beam * 0.28 + i * 0.75, flat, z(6) - 0.6 + (i % 2) * 0.5, 0.34, 7))
  s.add(box(0.9, 0.9, 0.9, palette.plank, of.beam * 0.26, flat, z(6)), box(0.7, 0.7, 0.7, palette.plank, of.beam * 0.24, flat + 0.9, z(6) + 0.1))
  // a boat turned over on her deck
  if (of.long > 20) s.add(box(1.3, 0.5, 3.4, palette.plank, -of.beam * 0.2, flat, z(3)), box(0.9, 0.2, 2.8, palette.plankDark, -of.beam * 0.2, flat + 0.5, z(3)))
  // the door under her after castle, and the tiller over it
  if (of.aft > 1) s.add(flush(box(0.9, 1.7, 0.1, palette.plankDark, 0, deck(n - 3), z(n - 3) - 0.05)), flush(box(1.2, 0.14, 0.14, palette.beam, 0, deck(n - 3) + 1.75, z(n - 3) - 0.06)), box(0.14, 0.14, 2.6, palette.beam, 0, deck(n) + of.aft + 0.9, z(n) - 1))
  if (of.lit) {
    const stern = z(n) + 0.04
    const wide = of.beam * LINES[n]
    for (const x of [-1, 0, 1]) s.add(flush(box(wide * 0.2, 0.7, 0.08, palette.window, x * wide * 0.28, deck(n) + of.aft * 0.3, stern, 1.6)))
    s.add(box(0.1, 1.5, 0.1, palette.beam, 0, deck(n) + of.aft + 0.7, stern - 0.2), box(0.4, 0.5, 0.4, palette.window, 0, deck(n) + of.aft + 2.2, stern - 0.2, 1.9), box(0.3, 0.4, 0.3, palette.window, 0, deck(0) + of.fore + 1.2, z(0) - 0.1, 1.9))
  }
  return s
}

// Her masts, yards and sails, and the ropes that stay them
function rigged(s: THREE.Group, of: Ship): void {
  const deck = of.high
  for (const [along, tall, yards] of of.masts) {
    const z = along * of.long
    s.add(round(0.16, tall, palette.beam, 0, deck, z, of.small ? 0.16 : 0.26, 6))
    for (let y = 0; y < yards; y++) {
      const up = deck + tall * (yards === 1 ? 0.8 : 0.5 + y * 0.36)
      const wide = of.beam * (of.small ? 1.5 : 1.55 - y * 0.42)
      s.add(box(wide, 0.13, 0.13, palette.beam, 0, up, z + 0.2))
      if (of.set) {
        const cloth = box(wide - 0.3, tall * 0.55, 0.06, of.sail, 0, up - tall * 0.55, z + 0.3)
        cloth.rotation.x = -0.06
        s.add(cloth)
      } else {
        // furled to the yard, tied at a few places
        s.add(box(wide - 0.4, 0.34, 0.36, of.sail, 0, up - 0.36, z + 0.2))
        for (let i = -2; i <= 2; i++) s.add(flush(box(0.05, 0.38, 0.4, palette.beam, (i * (wide - 0.8)) / 4.4, up - 0.38, z + 0.2)))
      }
    }
    if (tall > 12) s.add(round(0.7, 0.5, of.hull, 0, deck + tall * 0.72, z, 0.55, 8))
    s.add(flush(box(0.05, 0.45, 1.5, of.trim, 0, deck + tall - 0.5, z + 0.9)))
    // two ropes a side down to the rail
    const reach = of.beam * 0.44
    const top = tall * 0.68
    for (const side of [-1, 1]) {
      for (const back of [0.5, 1.5]) {
        const rope = box(0.05, Math.hypot(reach, top, back), 0.05, palette.beam, 0, 0, 0)
        rope.position.set((side * reach) / 2, deck + top / 2, z + back / 2)
        rope.rotation.set(Math.atan2(back, top), 0, side * Math.atan2(reach, top), 'ZXY')
        s.add(flush(rope))
      }
    }
  }
  if (!of.small) {
    const sprit = box(0.16, 0.16, of.long * 0.2, palette.beam, 0, of.high + of.fore + 1, -of.long / 2 - of.long * 0.07)
    sprit.rotation.x = 0.32
    s.add(sprit)
  } else {
    // nets and a basket of the catch
    s.add(box(1.2, 0.3, 1.5, palette.wool, 0, of.high - 0.5, of.long * 0.28), box(0.6, 0.4, 0.6, palette.thatch, 0.3, of.high - 0.5, -of.long * 0.28), box(0.1, 0.1, 2.6, palette.wood, -0.7, of.high - 0.1, 0.4))
  }
}

// A ship at her mooring: she floats, a board goes from her side to the shore
// on the west, and her door is at its foot
function ship(g: THREE.Group, b: Built, of: Ship, W: number): void {
  const s = hull(of)
  rigged(s, of)
  // as deep in the water as a third of her side
  const draught = of.high * 0.42
  s.position.y = -draught
  g.add(lies(s, { how: 'afloat' }))
  const shore = -W / 2 - 0.7
  const side = -of.beam / 2 + 0.3
  const z = of.long * 0.1
  const board = box(side - shore, 0.1, of.small ? 0.6 : 1.1, palette.plank, (shore + side) / 2, 0, z)
  const deck = of.high - draught + (of.small ? -0.3 : 0.75)
  board.userData.lies = { how: 'gangway', shore: [shore, z], deck: [side, deck] }
  board.position.y = deck / 2
  board.rotation.z = Math.atan2(deck, side - shore)
  board.scale.x = Math.hypot(side - shore, deck) / (side - shore)
  g.add(board)
  // tied fore and aft to the shore
  for (const end of [-0.36, 0.36]) g.add(lies(flush(box(-W / 2 - side + 0.4, 0.05, 0.05, palette.beam, (-W / 2 + side) / 2, of.high - draught - 0.2, end * of.long)), { how: 'afloat' }))
  b.blockers.push([-of.beam / 2, -of.long / 2, of.beam / 2, of.long / 2])
  if (of.lit) b.lights.push([0, of.high + of.aft + 1.6 - draught, of.long / 2])
  if (!of.small) door(g, shore + 0.1, z)
}

// The model of a city's piece, or false when it is none
export function cityModel(g: THREE.Group, b: Built, model: string, W: number, D: number, rand: Rand): boolean {
  const paved = () => g.add(ground(W, D, palette.cobble))
  const front = D / 2
  switch (model) {
    case 'wall':
      // from west to east, its teeth to the north
      g.add(ground(W, D))
      curtain(g, b, -W / 2, 0, W / 2, 0)
      break
    case 'walltower':
      g.add(ground(W, D))
      curtain(g, b, -W / 2, 0, -2, 0)
      curtain(g, b, 2, 0, W / 2, 0)
      g.add(tower(b, 0, -0.5, 5.2, WALL + 3.4, rand() < 0.5 ? palette.roofSlate : null))
      break
    case 'wallcorner':
      // the wall comes from the north and goes on east
      g.add(ground(W, D))
      curtain(g, b, 0, -D / 2, 0, -2, -1)
      curtain(g, b, 2, 0, W / 2, 0, 1)
      g.add(turret(b, 0, 0, 3, WALL + 4, palette.roofSlate))
      break
    case 'citygate': {
      // the way goes through from north to south, under the wall's walk
      paved()
      g.userData.street = true
      for (const s of [-1, 1]) {
        g.add(tower(b, s * 3.5, 0, 3, WALL + 3.6, null))
        lantern(g, b, s * 1.5, 2.6, 2.5)
      }
      // the wall's walk goes on over the way, between the towers
      g.add(one(box(4, 2.6, 2.8, palette.stone, 0, 4.2, 0), box(4, 0.3, 3.1, palette.stoneDark, 0, 6.8, 0), box(4, 0.5, 0.3, palette.beam, 0, 3.7, -1.3)))
      teeth(g, -2, -1.3, 2, -1.3, 7.1)
      teeth(g, -2, 1.3, 2, 1.3, 7.1)
      for (const x of [-1.5, -0.75, 0, 0.75, 1.5]) g.add(flush(box(0.12, 0.9, 0.12, palette.beam, x, 3.3, -1.3)))
      g.add(flush(box(1.1, 1.5, 0.08, palette.awning, 0, 4.9, 1.44)))
      break
    }
    case 'ruin': {
      // a round tower half fallen, a lean-to against its foot
      paved()
      const r = 2.7
      const t = one(round(r, 3.6, palette.stone, 0, 0, 0, r * 1.1, 10))
      for (let i = 0; i < 9; i++) {
        const a = (i / 9) * Math.PI * 2
        const up = Math.max(0, 7.5 - i * 1.15 - rand() * 0.8)
        if (up > 0.3) t.add(facing(box(1.95, up, 0.8, i % 2 ? palette.stone : palette.stoneDark, 0, 0, 0), Math.sin(a) * (r - 0.45), 3.6 + up / 2, Math.cos(a) * (r - 0.45), a))
      }
      t.position.set(-1.2, 0, -1.4)
      g.add(t)
      b.blockers.push([-1.2 - r, -1.4 - r, -1.2 + r, -1.4 + r])
      for (let i = 0; i < 7; i++) {
        const s = 0.4 + rand() * 0.7
        const m = box(s * 1.4, s * 0.7, s, palette.stone, 1.2 + rand() * 3.2, 0, -4.3 + rand() * 3.4)
        m.rotation.y = rand() * 3
        g.add(m)
      }
      // somebody lives against it
      g.add(box(3.6, 2.4, 2.6, palette.plaster, 2.3, 0, 1.7), box(1, 1.9, 0.12, palette.plankDark, 2.9, 0, 3.02))
      const lean = box(4.1, 0.16, 3.3, palette.thatch, 2.4, 2.6, 1.8)
      lean.rotation.z = -0.3
      g.add(lean)
      b.blockers.push([0.5, 0.4, 4.1, 3])
      sign(g, 0.9, 1.9, 3, palette.timber, 0.6)
      door(g, 2.9, 3.9)
      lantern(g, b, 4, 1.8, 3)
      break
    }
    case 'keep': {
      // walls with a tower at each corner, a gate on the south, and inside
      // them a hall and the tower over it
      paved()
      const e = W / 2 - 3.4
      for (const s of [-1, 1]) {
        curtain(g, b, -e, s * e, e, s * e, s)
        curtain(g, b, s * e, -e, s * e, e, s)
      }
      g.add(turret(b, -e, -e, 3.1, WALL + 7.5, palette.roofSlate), turret(b, e, -e, 3.1, WALL + 4, palette.roofSlate), turret(b, -e, e, 3.1, WALL + 4, palette.roofSlate), turret(b, e, e, 3.1, WALL + 4, palette.roofSlate))
      // the gate, shut
      for (const s of [-1, 1]) {
        g.add(tower(b, s * 3.6, e + 0.6, 3.2, WALL + 2.6, null))
        lantern(g, b, s * 1.55, 2.6, e + 2.1)
      }
      g.add(box(4, 4.4, 0.3, palette.plankDark, 0, 0, e + 1.2), flush(box(0.16, 4.4, 0.34, palette.beam, 0, 0, e + 1.22)), box(4.4, 2.2, 2.6, palette.stone, 0, 4.4, e + 0.6))
      for (const y of [1.1, 3.2]) g.add(flush(box(4, 0.2, 0.34, palette.beam, 0, y, e + 1.22)))
      // the hall, its ridge from west to east, and the great tower behind it
      const hall = [W - 17, 8.5, 9.5]
      g.add(box(hall[0], hall[1], hall[2], palette.stone, 1.5, 0, -1), roof(hall[0], 4.6, hall[2], palette.roofSlate, palette.stone, 1.5, hall[1], -1, 0.24))
      for (let i = 0; i < 4; i++) g.add(slit(1.5 + (i - 1.5) * 3, 3.2, 3.8, 0, 3.2))
      g.add(tower(b, 4.5, -8, 6.4, 19, palette.roofSlate))
      // its flag
      g.add(box(0.12, 4, 0.12, palette.beam, 4.5, 24.2, -8), flush(box(1.9, 1.1, 0.05, palette.awning, 5.5, 26.9, -8)))
      b.blockers.push([-e, -e, e, e])
      g.add(box(7, 0.16, 1.6, palette.stoneDark, 0, 0, e + 2.2))
      door(g, 0, front - 0.7)
      break
    }
    case 'temple': {
      // a nave from north to south and a tower with a spire before it
      paved()
      const [w, deep, h] = [9.4, D - 9, 7.2]
      const mid = -D / 2 + 1.4 + deep / 2
      g.add(box(w, h, deep, palette.stone, 0, 0, mid), box(w + 0.4, 0.7, deep + 0.4, palette.stoneDark, 0, 0, mid), facing(roof(deep, 5.4, w, palette.roofSlate, palette.stone, 0, 0, 0, 0.24), 0, h, mid, Math.PI / 2))
      const n = Math.floor(deep / 3.2)
      for (const s of [-1, 1]) {
        for (let i = 0; i < n; i++) {
          const z = mid + (i - (n - 1) / 2) * 3.2
          g.add(slit(s * (w / 2 + 0.03), 2.2, z, (s * Math.PI) / 2, 3.4), box(0.7, h - 0.8, 0.8, palette.stoneDark, s * (w / 2 + 0.35), 0, z + 1.6))
        }
      }
      const z = mid + deep / 2 + 2.4
      const t = tower(b, 0, z, 5.4, 15, null)
      t.add(spire(3.6, 8.5, palette.roofSlate, 0, 15.5, 0), box(0.14, 1.6, 0.14, palette.barley, 0, 24, 0), box(0.9, 0.14, 0.14, palette.barley, 0, 24.9, 0))
      // where the bell hangs, open on every side
      for (let i = 0; i < 4; i++) t.add(flush(facing(one(box(1.5, 2.4, 0.1, palette.beam, 0, 0, 0), box(0.7, 0.8, 0.12, palette.barley, 0, 0.9, 0.02, 0.4)), Math.sin((i * Math.PI) / 2) * 2.72, 11.4, Math.cos((i * Math.PI) / 2) * 2.72, (i * Math.PI) / 2)))
      t.add(flush(box(1.9, 3, 0.12, palette.plankDark, 0, 0.3, 2.74)), flush(box(2.3, 0.3, 0.2, palette.stoneDark, 0, 3.3, 2.74)), flush(box(1, 1.6, 0.1, palette.window, 0, 5.6, 2.72, 1.5)))
      g.add(t, box(4.4, 0.16, 1.4, palette.stoneDark, 0, 0, z + 3.3), box(3.6, 0.3, 0.8, palette.stoneDark, 0, 0, z + 3))
      for (const s of [-1, 1]) lantern(g, b, s * 1.6, 2.4, z + 2.72)
      door(g, 0, z + 3.9)
      b.blockers.push([-w / 2, mid - deep / 2, w / 2, mid + deep / 2])
      break
    }
    case 'well':
      paved()
      g.userData.street = true
      g.add(round(1.15, 0.9, palette.stone, 0, 0, 0, 1.25, 9), round(0.9, 0.04, palette.water, 0, 0.7, 0, 0.9, 9))
      for (const s of [-1, 1]) g.add(box(0.16, 2.5, 0.16, palette.beam, s * 1.1, 0, 0))
      g.add(box(2.5, 0.14, 0.14, palette.beam, 0, 1.9, 0), facing(roof(1.4, 0.7, 2.7, palette.tile, palette.beam, 0, 0, 0, 0.12), 0, 2.5, 0, Math.PI / 2), box(0.3, 0.34, 0.3, palette.plank, 0.2, 1.05, 0.3), box(1.9, 0.14, 1.9, palette.stoneDark, 0, 0, 0))
      b.blockers.push([-1.3, -1.3, 1.3, 1.3])
      break
    case 'statue': {
      // somebody in stone on a plinth, weathered
      paved()
      g.userData.street = true
      const head = new THREE.Mesh(new THREE.IcosahedronGeometry(0.3, 0), material(palette.stone))
      head.position.set(0, 4.25, 0)
      head.castShadow = true
      const arm = box(0.24, 1.1, 0.24, palette.stone, 0.5, 3.1, 0.25)
      arm.rotation.x = -0.9
      g.add(box(2.2, 0.3, 2.2, palette.stoneDark, 0, 0, 0), box(1.5, 1.7, 1.5, palette.stone, 0, 0.3, 0), box(1.8, 0.2, 1.8, palette.stoneDark, 0, 2, 0), box(0.8, 1.8, 0.5, palette.stone, 0, 2.2, 0), box(1, 0.5, 0.6, palette.stone, 0, 3.5, 0), head, arm, flush(box(0.5, 0.06, 0.5, palette.barley, 0, 4.5, 0)))
      b.blockers.push([-1.1, -1.1, 1.1, 1.1])
      break
    }
    case 'lamp':
      paved()
      g.userData.street = true
      g.add(box(0.5, 0.4, 0.5, palette.stoneDark, 0, 0, 0), box(0.16, 3.4, 0.16, palette.beam, 0, 0.4, 0), box(0.36, 0.5, 0.36, palette.window, 0, 3.8, 0, 1.9), spire(0.36, 0.3, palette.beam, 0, 4.3, 0))
      b.lights.push([0, 3.6, 0.4])
      b.blockers.push([-0.3, -0.3, 0.3, 0.3])
      break
    case 'canal':
    case 'canalbridge': {
      // water from north to south between two quays
      paved()
      g.userData.street = true
      const bridge = model === 'canalbridge'
      for (const s of [-1, 1]) g.add(kerb(s * 2.4, -front, s * 2.4, bridge ? -2 : front))
      if (bridge) {
        for (const s of [-1, 1]) g.add(kerb(s * 2.4, 2, s * 2.4, front), box(6.6, 0.95, 0.34, palette.stone, 0, 0, s * 1.85), box(0.5, 1.2, 0.5, palette.stoneDark, -3.3, 0, s * 1.85), box(0.5, 1.2, 0.5, palette.stoneDark, 3.3, 0, s * 1.85))
        channel(g, b, -2.2, -front, 2.2, -2.3)
        channel(g, b, -2.2, 2.3, 2.2, front)
        const deck = box(5.2, 0.16, 3.6, palette.stone, 0, 0, 0)
        deck.castShadow = false
        g.add(deck, flush(box(4.4, 0.1, 0.5, palette.water, 0, 0.02, -2.1)), flush(box(4.4, 0.1, 0.5, palette.water, 0, 0.02, 2.1)))
        lantern(g, b, 3.3, 1.3, 1.9)
      } else {
        channel(g, b, -2.2, -front, 2.2, front)
        g.add(box(0.2, 0.8, 0.2, palette.beam, 2.75, 0, rand() * 6 - 3))
        if (rand() < 0.45) {
          // a boat tied up
          const z = rand() * 4 - 2
          const side = rand() < 0.5 ? -1 : 1
          g.add(one(box(1.2, 0.42, 3, palette.plankDark, side * 1.5, 0.08, z), box(0.9, 0.44, 0.7, palette.plankDark, side * 1.5, 0.08, z - 1.8), box(1, 0.08, 0.3, palette.plank, side * 1.5, 0.42, z + 0.4), box(0.5, 0.3, 0.5, pick(rand, [palette.crock, palette.wool, palette.barley]), side * 1.5, 0.42, z - 0.6)))
        }
      }
      if (rand() < 0.5) barrel(g, -3.6, rand() * 6 - 3, 0.9)
      break
    }
    case 'canalbend':
      // water from the north that turns east
      paved()
      g.userData.street = true
      channel(g, b, -2.2, -front, 2.2, 2.2)
      channel(g, b, 2.2, -2.2, W / 2, 2.2)
      g.add(kerb(-2.4, -front, -2.4, 2.4), kerb(-2.4, 2.4, W / 2, 2.4), kerb(2.4, -front, 2.4, -2.4), kerb(2.4, -2.4, W / 2, -2.4))
      crate(g, -3.7, 3.8, 0.8, rand())
      break
    case 'bridge': {
      // a street from north to south over water, on land made level under it
      paved()
      g.userData.street = true
      for (const s of [-1, 1]) {
        g.add(box(0.5, 1.05, D, palette.stone, s * (W / 2 - 0.25), 0, 0), box(0.7, 0.16, D, palette.stoneDark, s * (W / 2 - 0.25), 1.05, 0))
        for (const z of [-front + 0.4, 0, front - 0.4]) g.add(box(0.8, 1.5, 0.8, palette.stoneDark, s * (W / 2 - 0.3), 0, z))
        b.blockers.push([s * (W / 2 - 0.25) - 0.3, -front, s * (W / 2 - 0.25) + 0.3, front])
      }
      g.add(box(0.36, 0.5, 0.36, palette.window, W / 2 - 0.3, 1.5, 0, 1.9))
      b.lights.push([W / 2 - 0.9, 1.8, 0])
      break
    }
    case 'quay': {
      // stone to the water's edge on the north, and what is landed there
      paved()
      g.userData.street = true
      g.add(box(W, 0.3, 0.9, palette.stoneDark, 0, 0, -front + 0.45))
      for (const x of [-3.4, 0, 3.4]) g.add(round(0.24, 0.75, palette.beam, x, 0.3, -front + 0.45, 0.28, 6))
      const what = Math.floor(rand() * 4)
      if (what === 0) {
        // a crane
        const jib = box(0.2, 0.2, 4.6, palette.beam, 2.6, 4.6, -2.2)
        jib.rotation.x = 0.35
        g.add(box(0.34, 5, 0.34, palette.beam, 2.6, 0, -0.6), jib, flush(box(0.05, 3, 0.05, palette.beam, 2.6, 2.3, -4)), box(0.8, 0.8, 0.8, palette.plank, 2.6, 1.5, -4), box(1.4, 0.3, 1.4, palette.stoneDark, 2.6, 0, -0.6))
        b.blockers.push([2, -1.2, 3.2, 0])
      } else if (what === 1) {
        for (const [x, z] of [[-3, -1.5], [-2.1, -1.1], [-2.6, -0.3]] as const) barrel(g, x, z, 0.9 + rand() * 0.2)
        b.blockers.push([-3.5, -2, -1.6, 0.2])
      } else if (what === 2) {
        kettle(g, b, -2.4, -1.4)
      }
      // a gull on a post
      if (rand() < 0.6) g.add(box(0.2, 0.2, 0.34, palette.milk, pick(rand, [-3.4, 0, 3.4]), 1.05, -front + 0.45))
      crate(g, -0.6 + rand() * 2, 1.5 + rand(), 0.9, rand())
      if (rand() < 0.6) crate(g, 0.2 + rand() * 2, 2.6, 0.7, rand())
      // a net hung to dry
      if (rand() < 0.5) hung(g, rand, -2.8, 3.6, 2.9, [palette.wool, palette.thatch], 1.9)
      break
    }
    case 'warship':
    case 'carrack':
    case 'brig':
    case 'cog':
    case 'fishingboat': {
      // tied up with her bow to the north and the shore on her west
      g.add(ground(W, D, palette.water))
      const build: Record<string, Ship> = {
        // long, low and black, three masts, her sails furled dark
        warship: { long: D - 6, beam: 5.6, high: 3.3, fore: 1.1, aft: 2.3, hull: palette.tar, trim: palette.awning, sail: palette.sailDark, masts: [[-0.27, 12.5, 2], [0.03, 16, 2], [0.3, 11, 1]], lit: true },
        // a trader with high castles and a round belly
        carrack: { long: D - 7, beam: 6.8, high: 3.9, fore: 2.6, aft: 3.6, hull: palette.plankDark, trim: palette.awningBlue, sail: palette.sail, masts: [[-0.28, 11, 1], [0.02, 15, 2], [0.32, 9.5, 1]], lit: true },
        brig: { long: D - 4, beam: 5, high: 2.9, fore: 0.9, aft: 1.9, hull: palette.timber, trim: palette.barley, sail: palette.sail, masts: [[-0.2, 11.5, 2], [0.17, 12.5, 2]], lit: true },
        // one mast and one square sail, broad for her length
        cog: { long: D - 7, beam: 5.4, high: 3, fore: 1.2, aft: 2, hull: palette.plank, trim: palette.cloth, sail: palette.sail, masts: [[0, 11, 1]] },
        fishingboat: { long: D - 2.6, beam: 2.7, high: 1.5, fore: 0, aft: 0, hull: pick(rand, [palette.plankDark, palette.timber, palette.plank]), trim: pick(rand, [palette.awningBlue, palette.awning, palette.leaf]), sail: palette.sailBrown, masts: [[-0.08, 6, 1]], set: true, small: true },
      }
      ship(g, b, build[model], W)
      break
    }
    case 'slipway': {
      // a hull hauled out to be scraped and tarred, her bow to the north
      g.add(ground(W, D, palette.earth))
      const s = hull({ long: D - 5, beam: 5, high: 3, fore: 0, aft: 0, hull: palette.plankDark, trim: palette.tar, sail: 0, masts: [] }, true)
      s.position.y = 1.1
      g.add(s)
      // the cradle under her and the props at her sides
      for (const z of [-5, -1.5, 2, 5.5]) g.add(box(5.6, 1.1, 0.5, palette.beam, 0, 0, z))
      for (const side of [-1, 1]) {
        g.add(box(0.3, 0.3, D - 6, palette.beam, side * 1.6, 0.05, 0))
        for (const z of [-4, 0, 4]) {
          const prop = box(0.2, 3.6, 0.2, palette.wood, side * 3.7, 0, z)
          prop.rotation.z = side * 0.42
          g.add(prop)
        }
      }
      // a stage to work from, and the tar
      g.add(box(1.1, 0.1, 6, palette.plank, 4.1, 2.2, 1), box(0.14, 2.2, 0.14, palette.wood, 4.5, 0, -1.8), box(0.14, 2.2, 0.14, palette.wood, 4.5, 0, 3.8), box(0.1, 2.4, 0.5, palette.wood, 4.2, 0, 4.3))
      kettle(g, b, -3.9, 7.2)
      barrel(g, -3.6, 5.2, 0.9)
      for (let i = 0; i < 4; i++) g.add(box(0.3, 0.08, 4.2, palette.plank, 3.4 + i * 0.32, 0.08 * i, -6.8))
      b.blockers.push([-2.7, -D / 2 + 2, 2.7, D / 2 - 2.5])
      break
    }
    case 'warehouse': {
      // a store of boards on a foot of stone, a hoist over its doors
      paved()
      const [w, h, deep] = [W - 2.6, 6.6, D - 2.8]
      const z = front - 1.5
      const mid = z - deep / 2
      g.add(box(w, 1.2, deep, palette.stone, 0, 0, mid), box(w - 0.1, h - 1.2, deep - 0.1, palette.timber, 0, 1.2, mid), roof(w, 3.3, deep, rand() < 0.5 ? palette.tile : palette.roofSlate, palette.timber, 0, h, mid, 0.22))
      for (const x of [-w / 2 + 0.15, -w / 6, w / 6, w / 2 - 0.15]) g.add(flush(box(0.3, h - 1.2, 0.14, palette.beam, x, 1.2, z + 0.02)))
      g.add(flush(box(w, 0.3, 0.14, palette.beam, 0, 3.9, z + 0.02)), flush(box(3.2, 3.2, 0.14, palette.plankDark, -w / 3, 0.1, z + 0.04)), flush(box(0.14, 3.2, 0.18, palette.beam, -w / 3, 0.1, z + 0.05)), flush(box(1.7, 1.9, 0.14, palette.plankDark, w / 3, 4.3, z + 0.04)))
      g.add(box(0.2, 0.2, 2, palette.beam, w / 3, 6.4, z + 0.9), flush(box(0.05, 3.6, 0.05, palette.beam, w / 3, 2.8, z + 1.7)), box(0.9, 0.9, 0.9, palette.plank, w / 3, 1.9, z + 1.7))
      lantern(g, b, -w / 3 + 2.1, 2.2, z + 0.02)
      for (const [x, zz] of [[1, 0.5], [1.9, 0.75], [1.4, 1.2]] as const) barrel(g, x, z + zz, 0.9 + rand() * 0.3)
      crate(g, w / 3 + 1.6, z + 0.7, 1, rand() * 0.4)
      door(g, -w / 3, z + 0.9)
      b.blockers.push([-w / 2, mid - deep / 2, w / 2, z])
      break
    }
    case 'hall': {
      // a long hall of dark stone, few windows and a heavy door
      paved()
      const [w, h, deep] = [W - 2.4, 5.8, D - 2.8]
      const z = front - 1.5
      const mid = z - deep / 2
      g.add(box(w, h, deep, palette.stoneBlack, 0, 0, mid), box(w + 0.3, 0.7, deep + 0.3, palette.stoneDark, 0, 0, mid), roof(w, 3, deep, palette.roofSlate, palette.stoneBlack, 0, h, mid, 0.22))
      const n = Math.floor(w / 3.4)
      for (let i = 0; i < n; i++) {
        const x = (i - (n - 1) / 2) * 3.4
        if (Math.abs(x) > 1.4) g.add(slit(x, 2.6, z + 0.03, 0, 1.5, rand() < 0.5))
      }
      g.add(flush(box(1.8, 2.7, 0.14, palette.plankDark, 0, 0.1, z + 0.04)), flush(box(2.3, 0.34, 0.2, palette.stoneDark, 0, 2.8, z + 0.04)), box(2.6, 0.16, 0.9, palette.stoneDark, 0, 0, z + 0.45))
      for (const y of [0.8, 1.9]) g.add(flush(box(1.8, 0.14, 0.18, palette.beam, 0, y, z + 0.05)))
      for (const s of [-1, 1]) lantern(g, b, s * 1.6, 2.1, z + 0.02)
      g.add(box(1.1, 2.2, 1.1, palette.stoneBlack, w / 2 - 1.4, h + 1, mid), box(1.3, 0.2, 1.3, palette.stoneDark, w / 2 - 1.4, h + 3.2, mid))
      g.userData.smoke = [[w / 2 - 1.4, h + 3.7, mid]]
      door(g, 0, z + 0.9)
      b.blockers.push([-w / 2, mid - deep / 2, w / 2, z])
      break
    }
    case 'stable': {
      // a lean-to open to the south, stalls under it, a trough in its yard
      g.add(ground(W, D, palette.earth))
      const back = -front + 1.2
      g.add(box(W - 1.6, 3.4, 0.3, palette.plank, 0, 0, back), box(0.3, 3, 3.4, palette.plank, -W / 2 + 0.95, 0, back + 1.7), box(0.3, 3, 3.4, palette.plank, W / 2 - 0.95, 0, back + 1.7))
      const top = box(W - 1, 0.28, 4.6, palette.thatch, 0, 2.95, back + 1.9)
      top.rotation.x = 0.2
      g.add(top)
      for (const x of [-2.7, 0, 2.7]) g.add(box(0.22, 2.5, 0.22, palette.beam, x, 0, back + 3.6), box(0.14, 1.3, 3, palette.plankDark, x, 0, back + 1.8))
      g.add(box(1.5, 0.7, 1.1, palette.barley, -3.2, 0, back + 0.9), box(1.1, 0.5, 0.9, palette.barley, -1.8, 0, back + 0.8), box(2.4, 0.5, 0.7, palette.plankDark, 2, 0, 1.6), flush(box(2.1, 0.04, 0.4, palette.water, 2, 0.5, 1.6)))
      g.add(long(W - 1.6, 0.12, 0.12, palette.wood, 0, 1, front - 0.8), box(0.16, 1.2, 0.16, palette.wood, -W / 2 + 0.8, 0, front - 0.8), box(0.16, 1.2, 0.16, palette.wood, W / 2 - 3.4, 0, front - 0.8))
      b.blockers.push([-W / 2 + 0.8, back - 0.2, W / 2 - 0.8, back + 3.5], [0.7, 1.2, 3.3, 2])
      break
    }
    case 'dyeworks': {
      // vats of three colours, and the cloth hung to dry
      paved()
      g.userData.street = true
      const dyes = [palette.awning, palette.awningBlue, palette.barley]
      dyes.forEach((c, i) => vat(g, b, -2.9 + i * 2.9, -2.6, 1.15, 0.95, palette.plank, c))
      hung(g, rand, -1.6, 1.2, 5.6, dyes, 2.6)
      hung(g, rand, 1.2, 3.1, 5.6, dyes, 2.6)
      g.add(box(0.12, 2.2, 0.12, palette.beam, -4, 0, -3.6), box(1, 0.5, 0.7, palette.plankDark, 3.9, 0, 0.2))
      barrel(g, -4, 0.2)
      break
    }
    case 'tannery': {
      // pits in trodden earth, and hides on their frames
      g.add(ground(W, D, palette.earth))
      for (const [x, z] of [[-2.8, -2.6], [0.2, -3], [3, -2.2], [-1.4, 0]] as const) vat(g, b, x, z, 1.2, 0.3, palette.stoneDark, palette.furrow)
      hung(g, rand, 2.2, 1.6, 3.9, [palette.wool, palette.crock, palette.plank], 2.1)
      for (const x of [-3.4, -1.6]) {
        const f = one(box(1.5, 1.7, 0.08, palette.wool, 0, 0.2, 0), box(0.1, 2.1, 0.1, palette.beam, -0.8, 0, 0), box(0.1, 2.1, 0.1, palette.beam, 0.8, 0, 0), box(1.7, 0.1, 0.1, palette.beam, 0, 2, 0))
        f.position.set(x, 0, 3.3)
        f.rotation.x = -0.25
        g.add(f)
      }
      barrel(g, 4, 3.6)
      barrel(g, 3.3, 4.1, 0.8)
      break
    }
    case 'mansion': {
      // a great house of stone: a walk behind pillars on the street, two
      // floors of rooms over it
      paved()
      const [w, deep] = [W - 2.2, D - 2.6]
      const z = front - 1.3
      const mid = z - deep / 2
      const daub = pick(rand, [palette.daubWhite, palette.plaster, palette.daubWarm])
      g.add(box(w, 3.6, deep - 2.2, palette.stone, 0, 0, mid - 1.1), box(w, 0.4, deep, palette.stoneDark, 0, 3.6, mid), box(w, 5.4, deep, daub, 0, 4, mid), box(w + 0.3, 0.3, deep + 0.3, palette.stoneDark, 0, 9.4, mid), roof(w, 3.4, deep, palette.roofSlate, daub, 0, 9.7, mid, 0.22))
      const n = Math.round(w / 2.9)
      for (let i = 0; i <= n; i++) {
        const x = (i / n - 0.5) * (w - 0.6)
        g.add(box(0.6, 3.6, 0.6, palette.stone, x, 0, z - 0.3), box(0.8, 0.3, 0.8, palette.stoneDark, x, 0, z - 0.3))
        if (i % 2 === 0) lantern(g, b, x, 2.5, z)
        if (i < n) for (const f of [0, 1]) g.add(casement((i + 0.5 - n / 2) * ((w - 0.6) / n), 4.9 + f * 2.6, z + 0.03, 0, rand() < 0.7, true))
      }
      g.add(flush(box(1.5, 2.5, 0.12, palette.timber, 0, 0.1, z - 2.14)), box(1.1, 2.6, 1.1, palette.stone, -w / 3, 11.4, mid), box(1.1, 2.6, 1.1, palette.stone, w / 3, 11.4, mid))
      g.userData.smoke = [[-w / 3, 14.4, mid]]
      door(g, 0, z - 1.2)
      b.blockers.push([-w / 2, mid - deep / 2, w / 2, z - 2.2])
      break
    }
    default:
      return roomModel(g, model, W, D, rand)
  }
  return true
}

