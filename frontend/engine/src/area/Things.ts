import * as THREE from 'three/webgpu'
import { mergeGeometries } from 'three/addons/utils/BufferGeometryUtils.js'
import { clone } from 'three/addons/utils/SkeletonUtils.js'
import { areaOf, distanceTo, outlineOf, type Point, type WalkGrid } from '../nav/WalkGrid.ts'
import { missing, type GameFiles } from '../story/Files.ts'
import { buildParts, type ModelDef } from '../story/Props.ts'
import type { Thing } from './PieceSet.ts'

// The game's own models standing in an area (forge 394g-4). A model is built
// once, its plain shapes made one, and each thing shows a copy of it. What a
// player goes round and what they walk on is worked out from the shapes:
// one that lies flat and low is walked on, one between the knee and the head
// is in the way, and one over the head is not.

const STEP = 0.61 // metres somebody steps up, and a hair
const OVER_WATER = 1.2 // how far over the water something walked on may lie
const HEAD = 1.9
const FLOOR = 1.5 // square metres a floor has at least
const MOST_LIGHTS = 24 // of all the things in an area
const MANY = 400 // corners, past which a shape is taken as the box round it

type Corners = readonly THREE.Vector3[]

// One shape of a thing where it stands
export interface Solid {
  outline: Point[] // from above
  low: number
  high: number
  flat: boolean // its top is level and all of it
}

export function solidOf(corners: Corners): Solid {
  const ys = corners.map((c) => c.y)
  const low = Math.min(...ys)
  const high = Math.max(...ys)
  const outline = outlineOf(corners.map(({ x, z }) => ({ x, z })))
  const all = areaOf(outline)
  const top = areaOf(outlineOf(corners.filter((c) => c.y > high - 0.05).map(({ x, z }) => ({ x, z }))))
  return { outline, low, high, flat: all >= FLOOR && top >= all * 0.9 }
}

const middleOf = (o: readonly Point[]): Point => ({ x: o.reduce((s, p) => s + p.x, 0) / o.length, z: o.reduce((s, p) => s + p.z, 0) / o.length })

// What of things is walked on and what is in the way, over a ground of some
// height with water at a level
export function footing(solids: readonly Solid[], ground: (x: number, z: number) => number, water = -Infinity): { floors: Solid[]; blocks: Solid[] } {
  const floors: Solid[] = []
  const blocks: Solid[] = []
  const under = (s: Solid) => {
    const m = middleOf(s.outline)
    return floorAt(floors, m.x, m.z, ground(m.x, m.z))
  }
  const rest: Solid[] = []
  for (const s of [...solids].sort((a, b) => a.high - b.high)) {
    if (s.flat && s.high <= Math.max(under(s) + STEP, water + OVER_WATER)) floors.push(s)
    else rest.push(s)
  }
  for (const s of rest) {
    const base = under(s)
    if (s.high > base + STEP && s.low < base + HEAD) blocks.push(s)
  }
  return { floors, blocks }
}

// How high somebody stands at a point: on the ground or on what lies over it
export function floorAt(floors: readonly Solid[], x: number, z: number, ground: number): number {
  let y = ground
  for (const f of floors) if (f.high > y && distanceTo(f.outline, { x, z }) === 0) y = f.high
  return y
}

interface Built {
  root: THREE.Group
  still: Corners[] // of the shapes that were made one
  loose: THREE.Object3D[] // the rest, some of which come later, from files
  lights: THREE.PointLight[]
}

interface Stood {
  key: string
  thing: Thing
  group: THREE.Group
  solids?: Solid[]
}

export class Things {
  readonly group = new THREE.Group()
  private readonly files: GameFiles
  private readonly later: () => void
  private models: Readonly<Record<string, ModelDef>> | null = null
  private keys = new Map<string, string>() // what each model is, to see it change
  private readonly built = new Map<string, Built>()
  private readonly stood = new Map<string, Stood>()
  private feet: ReturnType<typeof footing> | null = null
  private ground: (x: number, z: number) => number = () => 0
  private water: number | undefined
  private gone = false

  // later is called when files have come that something here is made of
  constructor(files: GameFiles, later: () => void) {
    this.files = files
    this.later = later
  }

  // The game's models; those that changed are built again
  setModels(models: Readonly<Record<string, ModelDef>>): void {
    this.models = models
    const keys = new Map(Object.values(models).map((m) => [m.id, JSON.stringify(m.parts)]))
    for (const id of [...this.built.keys()]) if (keys.get(id) !== this.keys.get(id)) this.forget(id)
    this.keys = keys
  }

  // Files are other ones, or have come: what is made of them is built again
  refresh(): void {
    for (const [id, b] of this.built) if (b.loose.length) this.forget(id)
  }

  private forget(id: string): void {
    const b = this.built.get(id)
    if (!b) return
    for (const [key, s] of this.stood) if (s.thing.model === id) this.take(key)
    this.built.delete(id)
    b.root.traverse((o) => {
      if (o instanceof THREE.Mesh && !o.userData.shared) o.geometry.dispose()
    })
  }

  private take(id: string): void {
    const s = this.stood.get(id)
    if (s) this.group.remove(s.group)
    this.stood.delete(id)
    this.feet = null
  }

  // Stands, moves and takes away what is not as the area has it; true when
  // anything is another than before
  sync(things: Readonly<Record<string, Thing>> = {}, ground: (x: number, z: number) => number, water?: number): boolean {
    this.ground = ground
    this.water = water
    this.feet = null // the land may be another
    let changed = false
    for (const id of [...this.stood.keys()]) {
      if (things[id]) continue
      this.take(id)
      changed = true
    }
    if (!this.models) return changed // they are on their way
    for (const [id, t] of Object.entries(things)) {
      const y = ground(t.x, t.z)
      const key = `${JSON.stringify(t)} ${y}`
      const have = this.stood.get(id)
      if (have?.key === key) continue
      const same = have?.thing.model === t.model
      if (!same) this.take(id)
      const group = same ? have!.group : this.copy(t.model)
      group.position.set(t.x, y, t.z)
      // its front is made looking to +z, which is south
      group.rotation.y = Math.PI - (t.facing ?? 0)
      group.scale.setScalar(t.scale || 1)
      group.userData.thing = id
      if (!same) this.group.add(group)
      this.stood.set(id, { key, thing: t, group })
      changed = true
    }
    return changed
  }

  get size(): number {
    return this.stood.size
  }

  // It goes back to where the area has it, the next time it is synced
  release(id: string): void {
    const s = this.stood.get(id)
    if (s) s.key = ''
  }

  // A model to show in the hand; null while the models are on their way
  ghost(model: string): THREE.Group | null {
    return this.models ? this.copy(model) : null
  }

  // Shows one somewhere for now, as while it is dragged
  hold(id: string, x: number, z: number): void {
    this.stood.get(id)?.group.position.set(x, this.ground(x, z), z)
  }

  private modelOf(id: string): Built {
    let b = this.built.get(id)
    if (!b) {
      const parts = this.models?.[id]?.parts
      b = assemble(parts ? buildParts(parts, undefined, this.files) : new THREE.Group().add(missing(id, 'This model')))
      this.built.set(id, b)
      const made = b
      if (b.loose.length) void this.files.settled().then(() => this.came(id, made))
    }
    return b
  }

  private copy(model: string): THREE.Group {
    const { root } = this.modelOf(model)
    return clone(root) as THREE.Group
  }

  // What was asked for is here: the copies made meanwhile lack it
  private came(model: string, b: Built): void {
    if (this.gone || this.built.get(model) !== b) return
    for (const [id, s] of this.stood) if (s.thing.model === model) this.take(id)
    this.later()
  }

  private solidsOf(s: Stood): Solid[] {
    if (s.solids) return s.solids
    s.group.updateMatrixWorld(true)
    const b = this.modelOf(s.thing.model)
    return (s.solids = [...b.still, ...b.loose.flatMap(cornersOf)].map((c) => solidOf(c.map((v) => v.clone().applyMatrix4(s.group.matrixWorld)))))
  }

  private get footing(): ReturnType<typeof footing> {
    return (this.feet ??= footing([...this.stood.values()].filter((s) => !s.thing.through).flatMap((s) => this.solidsOf(s)), this.ground, this.water))
  }

  // How high somebody stands at a point
  floor(x: number, z: number): number {
    const y = this.ground(x, z)
    return this.stood.size ? floorAt(this.footing.floors, x, z, y) : y
  }

  // Whether somebody stands on a thing at a point, not on the ground
  over(x: number, z: number): boolean {
    return this.floor(x, z) > this.ground(x, z) + 1e-3
  }

  // Blocks what is in the way
  block(grid: WalkGrid): void {
    for (const s of this.footing.blocks) grid.blockUnder(s.outline)
  }

  // The doors that lead somewhere, each with where one stands before the front
  doors(): { id: string; link: string; at: Point }[] {
    return [...this.stood.values()].flatMap((s) => (s.thing.link ? [{ id: s.thing.id, link: s.thing.link, at: this.before(s) }] : []))
  }

  private before(s: Stood): Point {
    const b = this.modelOf(s.thing.model)
    const all = [...b.still, ...b.loose.flatMap(cornersOf)].flat()
    if (!all.length) return { x: s.thing.x, z: s.thing.z }
    const front = Math.max(...all.map((v) => v.z))
    const face = all.filter((v) => v.z > front - 0.05)
    s.group.updateMatrixWorld(true)
    const v = new THREE.Vector3(middleOf(face).x, 0, front + 1 / (s.thing.scale || 1)).applyMatrix4(s.group.matrixWorld)
    return { x: v.x, z: v.z }
  }

  // The thing under a pointer, and where on it
  under(ray: THREE.Raycaster): { id: string; at: THREE.Vector3 } | null {
    const hit = ray.intersectObjects(this.group.children, true)[0]
    for (let o: THREE.Object3D | null = hit?.object ?? null; o; o = o.parent) if (o.userData.thing) return { id: o.userData.thing as string, at: hit.point }
    return null
  }

  // Lights of the models, by night, where they stand
  lights(): THREE.PointLight[] {
    const out: THREE.PointLight[] = []
    for (const s of this.stood.values()) {
      for (const l of this.modelOf(s.thing.model).lights) {
        if (out.length === MOST_LIGHTS) return out
        const copy = l.clone()
        s.group.updateMatrixWorld(true)
        copy.position.setFromMatrixPosition(l.matrixWorld).applyMatrix4(s.group.matrixWorld)
        out.push(copy)
      }
    }
    return out
  }

  // The corners on the ground of the box round a thing, turned as it is, for
  // the mark of what is selected
  corners(id: string): Point[] | null {
    const s = this.stood.get(id)
    if (!s) return null
    const b = this.modelOf(s.thing.model)
    const { min, max } = new THREE.Box3().setFromPoints([...b.still, ...b.loose.flatMap(cornersOf)].flat())
    if (min.x > max.x) return null
    s.group.updateMatrixWorld(true)
    return [[min.x, min.z], [max.x, min.z], [max.x, max.z], [min.x, max.z]].map(([x, z]) => {
      const v = new THREE.Vector3(x, 0, z).applyMatrix4(s.group.matrixWorld)
      return { x: v.x, z: v.z }
    })
  }

  dispose(): void {
    this.gone = true
    for (const id of [...this.built.keys()]) this.forget(id)
  }
}

// The corners of what a mesh holds, in its model
function cornersOf(o: THREE.Object3D): Corners[] {
  const out: Corners[] = []
  o.traverse((m) => {
    if (!(m instanceof THREE.Mesh) || seenThrough(m)) return
    const at = m.geometry.getAttribute('position')
    const corners: THREE.Vector3[] = []
    if (at.count <= MANY) for (let i = 0; i < at.count; i++) corners.push(new THREE.Vector3().fromBufferAttribute(at, i))
    else {
      m.geometry.computeBoundingBox()
      const { min, max } = m.geometry.boundingBox!
      for (const x of [min.x, max.x]) for (const y of [min.y, max.y]) for (const z of [min.z, max.z]) corners.push(new THREE.Vector3(x, y, z))
    }
    out.push(corners.map((c) => c.applyMatrix4(m.matrixWorld)))
  })
  return out
}

const seenThrough = (m: THREE.Mesh) => [m.material].flat().some((x) => (x as THREE.Material).transparent)

// Whether a shape can be one with the others: lit by the sun, of one colour,
// not see-through
function plain(m: THREE.Mesh): boolean {
  const x = m.material as THREE.MeshStandardNodeMaterial
  return !m.userData.shared && !m.userData.picture && !seenThrough(m) && x.isMeshStandardNodeMaterial && !x.map && m.matrixWorld.determinant() > 0
}

// A model made ready for copies: its plain shapes one mesh for each way
// they shine, so that a street of houses is not a thousand things to draw
export function assemble(model: THREE.Group): Built {
  model.updateMatrixWorld(true)
  const root = new THREE.Group()
  const still: Corners[] = []
  const lights: THREE.PointLight[] = []
  const same = new Map<string, THREE.BufferGeometry[]>()
  const merged: THREE.Object3D[] = []
  model.traverse((o) => {
    if (o instanceof THREE.PointLight) lights.push(o)
    if (!(o instanceof THREE.Mesh) || !plain(o)) return
    still.push(...cornersOf(leaf(o)))
    const m = o.material as THREE.MeshStandardNodeMaterial
    const g = (o.geometry.index ? o.geometry.toNonIndexed() : o.geometry.clone()).applyMatrix4(o.matrixWorld) as THREE.BufferGeometry
    for (const name of Object.keys(g.attributes)) if (name !== 'position' && name !== 'normal') g.deleteAttribute(name)
    const n = g.getAttribute('position').count
    const colors = new Float32Array(n * 3)
    for (let i = 0; i < n; i++) m.color.toArray(colors, i * 3)
    g.setAttribute('color', new THREE.BufferAttribute(colors, 3))
    const key = `${m.roughness.toFixed(2)} ${m.metalness.toFixed(2)} ${m.emissive.getHex()} ${m.emissiveIntensity}`
    same.set(key, [...(same.get(key) ?? []), g])
    merged.push(o)
  })
  for (const [key, list] of same) {
    const [roughness, metalness, emissive, emissiveIntensity] = key.split(' ').map(Number)
    root.add(new THREE.Mesh(mergeGeometries(list), new THREE.MeshStandardNodeMaterial({ vertexColors: true, roughness, metalness, emissive, emissiveIntensity })))
    list.forEach((g) => g.dispose())
  }
  for (const o of [...lights, ...merged]) {
    o.removeFromParent()
    if (o instanceof THREE.Mesh) o.geometry.dispose()
  }
  // what is left holds what is not plain, or what a file fills in later
  const loose = holds(model) ? [model as THREE.Object3D] : []
  for (const o of loose) root.add(o)
  root.traverse((o) => {
    if (o instanceof THREE.Mesh && !seenThrough(o)) o.castShadow = o.receiveShadow = true
  })
  return { root, still, loose, lights }
}

// The mesh alone, without what hangs under it
function leaf(o: THREE.Mesh): THREE.Mesh {
  const m = new THREE.Mesh(o.geometry, o.material)
  m.matrixWorld.copy(o.matrixWorld)
  return m
}

function holds(o: THREE.Object3D): boolean {
  let any = false
  o.traverse((x) => (any ||= x instanceof THREE.Mesh || !!x.userData.file))
  return any
}
