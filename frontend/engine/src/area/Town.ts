import * as THREE from 'three/webgpu'
import { cityModel } from './City.ts'
import { blockers, box, casement, door, facing, flush, ground, lights, makes, material, palette, roof, strip, timbers } from './Parts.ts'

// The pieces of a town: half-timbered houses of two and three floors, each
// floor standing out a little over the one below, close enough together that
// what is left between them is alleys; cobbled streets, a market, an inn. A
// house is made by chance from its own stream, so no two are alike.

export type Rand = () => number
export const pick = <T>(rand: Rand, of: readonly T[]): T => of[Math.floor(rand() * of.length)]

const DAUB = [palette.plaster, palette.daubWarm, palette.daubWhite, palette.daubRose, palette.plaster]
const ROOFS = [palette.tile, palette.tile, palette.roofSlate, palette.thatch]
const GROUND = 3.1 // metres high, the floor on the street
const UPPER = 2.7 // and each over it
const JETTY = 0.38 // how far one stands out over the one below

export interface House {
  x: number // the middle of its front
  front: number // where its front stands, and it goes back from there
  w: number
  deep: number
  floors: number
  ridge: 'street' | 'along' // which way the roof's ridge goes: to the street, or along it
  roof: number
  shop?: boolean
  from?: number // the floor it begins on, over a way through
  sides?: 'both' | 'left' | 'right' | 'none' // that can be seen
  smoke?: boolean
}

// Everything added up over the houses of one piece
export interface Built {
  blockers: [number, number, number, number][]
  lights: [number, number, number][]
  smoke: [number, number, number][]
}

// A cylinder that stands on the ground
export function round(r: number, h: number, color: number, x: number, y: number, z: number, low = r, sides = 8): THREE.Mesh {
  const m = new THREE.Mesh(new THREE.CylinderGeometry(r, low, h, sides), material(color))
  m.position.set(x, y + h / 2, z)
  m.castShadow = m.receiveShadow = true
  return m
}

export function barrel(g: THREE.Group, x: number, z: number, h = 1): void {
  g.add(makes(round(0.36, h, palette.plank, x, 0, z), { surface: 'wood' }), round(0.39, 0.08, palette.beam, x, h * 0.25, z), round(0.39, 0.08, palette.beam, x, h * 0.7, z))
}

export function crate(g: THREE.Group, x: number, z: number, s: number, turn: number, y = 0): void {
  const m = box(s, s, s, palette.plank, x, y, z)
  m.rotation.y = turn
  g.add(m)
}

// A lamp on a bracket
export function lantern(g: THREE.Group, b: Built, x: number, y: number, z: number): void {
  g.add(box(0.08, 0.08, 0.7, palette.beam, x, y + 0.5, z + 0.3), box(0.26, 0.36, 0.26, palette.window, x, y, z + 0.55, 1.8), box(0.34, 0.08, 0.34, palette.beam, x, y + 0.36, z + 0.55))
  b.lights.push([x, y + 0.1, z + 0.75])
}

// A board that hangs out over the street
export function sign(g: THREE.Group, x: number, y: number, z: number, color: number, s = 0.8): void {
  g.add(box(0.1, 0.1, s + 0.6, palette.beam, x, y + s + 0.1, z + (s + 0.6) / 2), box(0.1, s, s, color, x, y, z + 0.35 + s / 2), box(0.14, s * 0.4, s * 0.4, palette.daubWhite, x, y + s * 0.3, z + 0.35 + s / 2))
}

// Makes one, and says where along the street its door is
export function house(g: THREE.Group, b: Built, rand: Rand, h: House): number {
  const daub = pick(rand, DAUB)
  const first = h.from ?? 0
  const back = h.front - h.deep
  const bays = Math.max(2, Math.round(h.w / 2.3))
  const posts = Array.from({ length: bays + 1 }, (_, i) => (i / bays - 0.5) * (h.w - 0.28))
  const middle = (i: number) => (posts[i] + posts[i + 1]) / 2
  const sides = h.sides ?? 'both'
  const way = Math.floor(rand() * bays) // the bay of the door
  for (let f = first; f < h.floors; f++) {
    const y = f ? GROUND + (f - 1) * UPPER : 0
    const high = f ? UPPER : GROUND
    const front = h.front + f * JETTY
    const deep = front - back
    const mid = (front + back) / 2
    const stone = f === 0 && rand() < 0.45
    g.add(box(h.w, high, deep, stone ? palette.stone : daub, h.x, y, mid))
    if (f === 0) {
      if (!stone) g.add(box(h.w + 0.16, 0.5, deep + 0.16, palette.stone, h.x, 0, mid))
      b.blockers.push([h.x - h.w / 2, back, h.x + h.w / 2, front])
    } else if (f > first || first) {
      // the ends of the joists it stands on
      g.add(box(h.w + 0.1, 0.22, 0.24, palette.beam, h.x, y - 0.12, front))
      for (const x of posts) g.add(box(0.24, 0.26, 0.5, palette.beam, h.x + x, y - 0.3, front - 0.22))
    }
    // windows in every other bay, or in all, with braces in the rest
    const open = posts.slice(1).map((_, i) => (f === 0 && (i === way || h.shop) ? false : bays < 3 || rand() < 0.35 || (i + f) % 2 === (way % 2)))
    const low = f === 0 && !stone ? 0.5 : 0
    if (!stone) g.add(facing(timbers(h.w, high - low, posts, open.flatMap((o, i) => (o || (f === 0 && (i === way || h.shop)) ? [] : [i]))), h.x, y + low, front + 0.03))
    const sill = f ? 0.85 : 1.15
    open.forEach((o, i) => o && g.add(casement(h.x + middle(i), y + sill, front + 0.05, 0, rand() < 0.55, false)))
    // the sides and the back, plainer
    for (const side of [-1, 1]) {
      if (sides === 'none' || (sides === 'left' && side > 0) || (sides === 'right' && side < 0)) continue
      const turn = (side * Math.PI) / 2
      const x = h.x + side * (h.w / 2 + 0.03)
      const n = Math.max(2, Math.round(deep / 2.9))
      const at = Array.from({ length: n + 1 }, (_, i) => (i / n - 0.5) * (deep - 0.28))
      if (!stone) g.add(facing(timbers(deep, high - low, at, f ? [(f + way) % n] : []), x, y + low, mid, turn))
      if (rand() < 0.6) g.add(casement(x, y + sill, mid - side * ((at[1] + at[2]) / 2), turn, rand() < 0.4, false))
    }
    if (!stone) g.add(facing(timbers(h.w, high - low, [posts[0], 0, posts[bays]], f ? [f % 2] : []), h.x, y + low, back - 0.03, Math.PI))
  }

  // on the street: a door, and a shop's open front
  if (!first) {
    const x = h.x + middle(way)
    const color = pick(rand, [palette.timber, palette.plankDark, palette.awningBlue, palette.beam])
    g.add(box(1.2, 2.2, 0.12, color, x, 0.12, h.front + 0.08), box(1.6, 0.2, 0.26, palette.beam, x, 2.3, h.front + 0.08), box(1.6, 0.14, 0.6, palette.stoneDark, x, 0, h.front + 0.3))
    for (const s of [-1, 1]) g.add(box(0.2, 2.4, 0.24, palette.beam, x + s * 0.7, 0, h.front + 0.08))
    if (rand() < 0.7 || h.shop) lantern(g, b, x + (way ? -1.05 : 1.05), 1.9, h.front + 0.05)
    if (h.shop) {
      const cloth = pick(rand, [palette.awning, palette.awningBlue, palette.ripe])
      for (let i = 0; i < bays; i++) {
        if (i === way) continue
        const at = h.x + middle(i)
        const wide = h.w / bays - 0.35
        g.add(box(wide, 1.1, 0.1, palette.furrow, at, 1, h.front + 0.06), box(wide, 0.12, 0.8, palette.plank, at, 0.9, h.front + 0.4), box(wide, 0.5, 0.1, palette.plankDark, at, 0.45, h.front + 0.08))
        for (let k = 0; k < 4; k++) g.add(box(0.26, 0.16 + rand() * 0.14, 0.26, pick(rand, [palette.crock, palette.barley, palette.awning, palette.leaf, palette.milk]), at + (k / 3 - 0.5) * (wide - 0.4), 1.02, h.front + 0.4 + rand() * 0.2))
        const shade = box(wide + 0.3, 0.07, 1.3, cloth, at, 2.3, h.front + 0.65)
        shade.rotation.x = 0.35
        g.add(shade)
      }
      sign(g, h.x + posts[way ? way : way + 1], 2.5, h.front + 0.1, pick(rand, [palette.timber, palette.awningBlue, palette.awning]))
    }
  }

  // the roof
  const top = GROUND + (h.floors - 1) * UPPER
  const front = h.front + (h.floors - 1) * JETTY
  const deep = front - back
  const mid = (front + back) / 2
  const thick = h.roof === palette.thatch ? 0.36 : 0.2
  const rise = (h.ridge === 'street' ? h.w : deep) * (0.46 + rand() * 0.1)
  if (h.ridge === 'street') {
    g.add(facing(roof(deep, rise, h.w, h.roof, daub, 0, 0, 0, thick), h.x, top, mid, Math.PI / 2))
    const face = new THREE.Group()
    face.add(box(0.26, rise - 0.3, 0.14, palette.beam, -0.85, 0, 0), box(0.26, rise - 0.3, 0.14, palette.beam, 0.85, 0, 0), box(h.w * 0.5, 0.22, 0.14, palette.beam, 0, rise * 0.48, 0), box(h.w, 0.26, 0.14, palette.beam, 0, -0.1, 0))
    for (const s of [-1, 1]) {
      const m = box(0.18, rise * 0.62, 0.12, palette.beam, 0, 0, 0)
      m.position.set(s * h.w * 0.25, rise * 0.22, 0)
      m.rotation.z = s * 0.95
      face.add(m)
    }
    // the posts end under the slopes
    for (const m of face.children.slice(0, 2) as THREE.Mesh[]) {
      m.scale.y = Math.min(1, (rise * (1 - 1.7 / h.w) - 0.1) / (rise - 0.3))
      m.position.y = ((rise - 0.3) * m.scale.y) / 2
    }
    face.add(casement(0, rise * 0.1, 0.02, 0, rand() < 0.5, false))
    flush(face)
    g.add(facing(face, h.x, top, front + 0.03))
  } else {
    g.add(roof(h.w, rise, deep, h.roof, daub, h.x, top, mid, thick))
    // a window in the roof
    if (rand() < 0.75) {
      const [w, up] = [1.9, rise * 0.22]
      const at = h.x + (rand() - 0.5) * (h.w - 4)
      const z = front - deep * 0.16
      g.add(box(w, 1.5, 2, daub, at, top + up, z - 1), facing(roof(2.1, 0.9, w, h.roof, daub, 0, 0, 0, 0.14), at, top + up + 1.5, z - 1, Math.PI / 2), casement(at, top + up + 0.2, z + 0.03, 0, rand() < 0.5, false))
    }
  }
  const [cx, cz] = h.ridge === 'street' ? [h.x + (rand() < 0.5 ? -1 : 1) * h.w * 0.27, back + deep * 0.3] : [h.x + (rand() < 0.5 ? -1 : 1) * h.w * 0.32, mid - deep * 0.12]
  const stack = top + rise + 0.9
  g.add(box(0.95, stack - top, 0.95, palette.stoneDark, cx, top, cz), box(1.15, 0.2, 1.15, palette.stone, cx, stack, cz))
  if (h.smoke) b.smoke.push([cx, stack + 0.4, cz])
  return h.x + middle(way)
}

// The model of a town's piece, or false when it is none
export function townModel(g: THREE.Group, model: string, W: number, D: number, rand: Rand): boolean {
  const b: Built = { blockers: [], lights: [], smoke: [] }
  const ends = (): number => pick(rand, ROOFS)
  const front = D / 2 - 1.3
  const paved = () => g.add(ground(W, D, palette.cobble))
  switch (model) {
    case 'street':
      paved()
      g.userData.street = true
      break
    case 'townhouse':
    case 'tallhouse':
    case 'shop': {
      paved()
      const floors = model === 'tallhouse' ? 3 : model === 'shop' ? 2 + Math.floor(rand() * 2) : 2
      const way = house(g, b, rand, { x: 0, front, w: W - 2.9 + rand() * 0.5, deep: D - 2.6 - rand() * 0.8, floors, ridge: rand() < 0.65 ? 'street' : 'along', roof: ends(), shop: model === 'shop', smoke: rand() < 0.5 })
      // a shop is gone into
      if (model === 'shop') door(g, way, front + 0.9)
      // what stands in the alley beside it
      if (rand() < 0.6) barrel(g, W / 2 - 0.75, -1 + rand() * 2)
      if (rand() < 0.5) crate(g, -W / 2 + 0.7, -2 + rand() * 3, 0.7, rand())
      break
    }
    case 'row': {
      // three that stand wall to wall
      paved()
      const w = (W - 1.4) / 3
      for (let i = 0; i < 3; i++) house(g, b, rand, { x: (i - 1) * w, front: front - rand() * 0.3, w: w - 0.04, deep: D - 2.8, floors: 2 + Math.floor(rand() * 2), ridge: rand() < 0.6 ? 'street' : 'along', roof: ends(), shop: rand() < 0.4, sides: i === 0 ? 'left' : i === 2 ? 'right' : 'none', smoke: i === 1 })
      break
    }
    case 'archway': {
      // two with an alley between them, and rooms over it
      paved()
      const gap = 3.2
      const w = (W - 1.4 - gap) / 2
      for (const side of [-1, 1]) house(g, b, rand, { x: side * (gap + w) / 2, front, w, deep: D - 2.8, floors: 3, ridge: 'street', roof: ends(), shop: side > 0, smoke: side < 0 })
      house(g, b, rand, { x: 0, front: front - 0.7, w: gap, deep: D - 4.4, floors: 2, from: 1, ridge: 'along', roof: palette.tile, sides: 'none' })
      lantern(g, b, 0, 2, front - 0.9)
      break
    }
    case 'tavern': {
      paved()
      const way = house(g, b, rand, { x: -2.2, front: D / 2 - 4.5, w: W - 6, deep: D - 7, floors: 3, ridge: 'along', roof: palette.tile, smoke: true })
      house(g, b, rand, { x: W / 2 - 3.6, front: D / 2 - 1.6, w: 5.6, deep: D - 4.5, floors: 2, ridge: 'street', roof: palette.tile, smoke: true })
      sign(g, W / 2 - 6.6, 2.7, D / 2 - 1.5, palette.ripe, 1.3)
      // tables before it
      for (const x of [-7.5, -3.2]) {
        g.add(box(2.4, 0.12, 0.9, palette.plank, x, 0.8, D / 2 - 1.9), box(0.2, 0.8, 0.6, palette.beam, x - 0.9, 0, D / 2 - 1.9), box(0.2, 0.8, 0.6, palette.beam, x + 0.9, 0, D / 2 - 1.9))
        for (const s of [-1, 1]) g.add(box(2.2, 0.45, 0.3, palette.plankDark, x, 0, D / 2 - 1.9 + s * 0.85))
        b.blockers.push([x - 1.2, D / 2 - 3, x + 1.2, D / 2 - 0.8])
      }
      barrel(g, 1.2, D / 2 - 3.6, 1.1)
      barrel(g, 2, D / 2 - 3.8)
      door(g, way, D / 2 - 3.6)
      break
    }
    case 'alley': {
      // houses on both sides of a narrow way from north to south, washing
      // hung across it, and what people put out by their doors
      paved()
      g.userData.street = true
      const way = 3.4
      for (const side of [-1, 1]) {
        const own: Built = { blockers: [], lights: [], smoke: [] }
        const part = new THREE.Group()
        // made looking south, its front at 0, and turned to look at the other
        house(part, own, rand, { x: 0, front: 0, w: D, deep: (W - way) / 2 - 0.1, floors: 2 + Math.floor(rand() * 2), ridge: 'along', roof: ends(), sides: 'both', shop: rand() < 0.3, smoke: side > 0 })
        g.add(facing(part, (side * way) / 2, 0, 0, (-side * Math.PI) / 2))
        const turned = ([x, z]: [number, number]): [number, number] => [(side * way) / 2 - side * z, side * x]
        for (const [x1, z1, x2, z2] of own.blockers) {
          const [a, c] = [turned([x1, z1]), turned([x2, z2])]
          b.blockers.push([Math.min(a[0], c[0]), Math.min(a[1], c[1]), Math.max(a[0], c[0]), Math.max(a[1], c[1])])
        }
        for (const [from, to] of [[own.lights, b.lights], [own.smoke, b.smoke]]) {
          for (const [x, y, z] of from) {
            const [tx, tz] = turned([x, z])
            to.push([tx, y, tz])
          }
        }
      }
      const z = (rand() - 0.5) * 5
      const line = box(way, 0.03, 0.03, palette.beam, 0, 4.6, z)
      g.add(line)
      for (let i = 0; i < 4; i++) g.add(box(0.5, 0.7 + rand() * 0.3, 0.04, pick(rand, [palette.milk, palette.daubWhite, palette.awningBlue, palette.cloth]), (i - 1.5) * 0.66, 3.75, z))
      crate(g, -way / 2 + 0.5, -z * 0.6, 0.6, rand())
      barrel(g, way / 2 - 0.5, z * 0.7 + 1.5, 0.9)
      break
    }
    case 'market': {
      paved()
      g.userData.street = true
      for (const [x, cloth, turn] of [[-2.4, palette.awning, 0], [2.4, palette.awningBlue, Math.PI]] as const) {
        const s = new THREE.Group()
        for (const a of [-1.5, 1.5]) s.add(box(0.12, 2.5, 0.12, palette.beam, a, 0, 0.9), box(0.12, 2.9, 0.12, palette.beam, a, 0, -0.9))
        for (let i = 0; i < 6; i++) {
          const m = box(0.58, 0.06, 2.5, i % 2 ? palette.daubWhite : cloth, (i - 2.5) * 0.58, 0, 0)
          m.position.y = 2.72
          m.rotation.x = 0.21
          s.add(m)
        }
        s.add(box(3.1, 0.9, 1, palette.plankDark, 0, 0, 0.5))
        for (let i = 0; i < 9; i++) s.add(box(0.28, 0.14 + rand() * 0.16, 0.3, pick(rand, [palette.crock, palette.barley, palette.awning, palette.leaf, palette.milk, palette.ripe]), ((i % 5) - 2) * 0.6, 0.9, 0.3 + (i > 4 ? 0.4 : 0)))
        g.add(facing(s, x, 0, 0, turn))
        b.blockers.push([x - 1.6, -1.1, x + 1.6, 1.1])
      }
      barrel(g, 0, 0.6)
      crate(g, 0, -0.5, 0.8, 0.3)
      crate(g, 0.05, -0.45, 0.55, 0.8, 0.8)
      b.lights.push([0, 2.6, 0])
      g.add(box(0.24, 0.32, 0.24, palette.window, 0, 2.5, 0, 1.8), box(2, 0.08, 0.08, palette.beam, 0, 2.84, 0))
      break
    }
    case 'fountain': {
      paved()
      g.userData.street = true
      g.add(round(2.3, 0.35, palette.stoneDark, 0, 0, 0, 2.5, 10), round(2, 0.75, palette.stone, 0, 0.2, 0, 2, 10), round(1.72, 0.04, palette.water, 0, 0.93, 0, 1.72, 10))
      g.add(round(0.4, 2.2, palette.stone, 0, 0.5, 0, 0.55, 6), round(0.85, 0.25, palette.stoneDark, 0, 2.1, 0, 0.5, 8), round(0.16, 0.9, palette.stone, 0, 2.3, 0, 0.28, 6))
      b.blockers.push([-2.3, -2.3, 2.3, 2.3])
      break
    }
    case 'towngate': {
      // the road comes from the north, and is a street south of it
      g.add(ground(W, D))
      g.add(strip(0, -D / 2 + 2, 0, 0, 4))
      g.add(strip(0, 0, 0, D / 2 - 3, 6, palette.cobble))
      for (const side of [-1, 1]) {
        g.add(box(2.8, 6, 3.4, palette.stone, side * 3.6, 0, 0), box(3, 0.4, 3.6, palette.stoneDark, side * 3.6, 0, 0))
        b.blockers.push([side * 3.6 - 1.4, -1.7, side * 3.6 + 1.4, 1.7])
      }
      g.add(box(4.6, 0.5, 3, palette.beam, 0, 3.9, 0), box(10, 2.6, 3.8, palette.plaster, 0, 4.4, 0))
      for (const s of [-1, 1]) {
        g.add(facing(timbers(10, 2.6, [-4.86, -2.9, -1, 1, 2.9, 4.86], [0, 4]), 0, 4.4, s * 1.94, s > 0 ? 0 : Math.PI))
        for (const x of [-1.95, 1.95]) g.add(casement(x, 5, s * 1.97, s > 0 ? 0 : Math.PI, true, false))
        lantern(g, b, s * 2.05, 2.5, 1.6)
      }
      g.add(roof(10, 2.6, 3.8, palette.tile, palette.plaster, 0, 7, 0, 0.2))
      break
    }
    default:
      if (!cityModel(g, b, model, W, D, rand)) return false
  }
  if (b.blockers.length) blockers(g, b.blockers)
  if (b.lights.length) lights(g, b.lights)
  if (b.smoke.length) g.userData.smoke = b.smoke
  return true
}
