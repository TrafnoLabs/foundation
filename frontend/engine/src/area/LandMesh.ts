import * as THREE from 'three/webgpu'
import type { LandGround } from './Land.ts'
import type { Laid } from './GroundMap.ts'
import { waterMaterial } from './Look.ts'
import { material } from './Parts.ts'

// How the land under an area is drawn (forge 394g-2): one mesh with the
// ground's picture on it (395a), its edge cut down to the ground about it,
// and its water; and how a piece's model is put on it.

// How far a cut goes below the lowest of the land
const DEEP = 2

export interface LandLook {
  // the land with its edges, whose bottom is at floor
  land: THREE.Mesh
  water: THREE.Mesh | null
  floor: number
}

// Draws the land with the ground's material, which knows what lies where
export function drawLand(g: LandGround, ground: THREE.Material): LandLook {
  const at: number[] = []
  const rock: number[] = []
  const face = (stony: number, ...points: (readonly [number, number, number])[]) => {
    for (const p of points) {
      at.push(...p)
      rock.push(stony)
    }
  }
  for (let z = 0; z < g.d; z++) {
    for (let x = 0; x < g.w; x++) {
      for (const t of g.triangles(x, z)) face(t.steep ? 1 : 0, t.at[0], t.at[1], t.at[2])
    }
  }
  const wet = g.water === undefined ? null : g.water / 10
  const [low] = g.range()
  const floor = Math.min(low, wet ?? low) - DEEP
  const wall = (x0: number, z0: number, x1: number, z1: number) => {
    const p = (x: number, z: number, y = g.corner(x, z) / 10): [number, number, number] => [x * g.cell, y, z * g.cell]
    const [a, b, d, e] = [p(x0, z0), p(x1, z1), p(x0, z0, floor), p(x1, z1, floor)]
    face(1, a, d, b)
    face(1, b, d, e)
  }
  // Round the area so that each wall is seen from outside
  for (let x = 0; x < g.w; x++) {
    wall(x + 1, 0, x, 0)
    wall(x, g.d, x + 1, g.d)
  }
  for (let z = 0; z < g.d; z++) {
    wall(0, z, 0, z + 1)
    wall(g.w, z + 1, g.w, z)
  }
  const geo = new THREE.BufferGeometry()
  geo.setAttribute('position', new THREE.Float32BufferAttribute(at, 3))
  geo.setAttribute('rock', new THREE.Float32BufferAttribute(rock, 1))
  geo.computeVertexNormals()
  const land = new THREE.Mesh(geo, ground)
  land.receiveShadow = true
  land.castShadow = true
  let water: THREE.Mesh | null = null
  if (wet !== null && low < wet) {
    const W = g.w * g.cell
    const D = g.d * g.cell
    // A hair inside the area, so its sides do not fight with the land's
    water = new THREE.Mesh(new THREE.BoxGeometry(W - 0.04, wet - floor, D - 0.04), waterMaterial())
    water.position.set(W / 2, (wet + floor) / 2, D / 2)
    water.renderOrder = 1
  }
  return { land, water, floor }
}

// Puts a piece that stands where it was placed on the land: its own slab of
// ground goes, for the land has its colour; what lies flat is laid on the
// slopes; what is long follows them; and the rest is lifted to where it
// stands. Gives what was laid: the ground's picture shows it.
export function putOnLand(piece: THREE.Group, g: LandGround): Laid[] {
  const laid: Laid[] = []
  piece.updateMatrixWorld(true)
  const v = new THREE.Vector3()
  const high = (m: THREE.Object3D) => {
    m.getWorldPosition(v)
    return g.at(v.x, v.z)
  }
  const model = piece.children[0]
  const flat = new Map<number, number[]>() // by colour
  for (const m of [...model.children] as THREE.Mesh[]) {
    const as = m.userData.lies as Lies | undefined
    if (as?.how === 'slab' || as?.how === 'flat') laid.push(laidBy(m, as))
    if (as?.how === 'slab') {
      model.remove(m)
    } else if (as?.how === 'flat') {
      const points = as.outline.map(([x, z]): [number, number] => {
        v.set(x, 0, z).applyMatrix4(model.matrixWorld)
        return [v.x, v.z]
      })
      const list = flat.get(as.color) ?? []
      flat.set(as.color, list)
      for (const x of g.drape(points, 0.05)) list.push(x) // too many to spread
      model.remove(m)
    } else if (as?.how === 'long') {
      const { w, h, d } = as
      const geo = new THREE.BoxGeometry(w, h, d, Math.max(1, Math.ceil(w)), 1, Math.max(1, Math.ceil(d)))
      const p = geo.getAttribute('position')
      for (let i = 0; i < p.count; i++) {
        v.fromBufferAttribute(p, i).applyMatrix4(m.matrixWorld)
        p.setY(i, p.getY(i) + g.at(v.x, v.z))
      }
      m.geometry.dispose()
      m.geometry = geo
    } else if (as?.how === 'afloat') {
      // on the water where there is some, as deep in it as it was made
      m.position.y += g.water === undefined ? high(m) : g.water / 10
    } else if (as?.how === 'gangway') {
      // a board from the shore, where the land is, up to a deck that floats
      const [sx, sz] = as.shore
      const [dx, dy] = as.deck
      v.set(sx, 0, sz).applyMatrix4(model.matrixWorld)
      const shore = g.at(v.x, v.z)
      v.set(dx, 0, sz).applyMatrix4(model.matrixWorld)
      const deck = dy + (g.water === undefined ? g.at(v.x, v.z) : g.water / 10)
      m.position.set((sx + dx) / 2, (shore + deck) / 2, sz)
      m.rotation.z = Math.atan2(deck - shore, dx - sx)
      m.scale.x = Math.hypot(dx - sx, deck - shore) / Math.abs(dx - sx)
    } else {
      m.position.y += high(as?.how === 'foot' ? model : m)
    }
  }
  for (const [c, list] of flat) {
    const geo = new THREE.BufferGeometry()
    for (let i = 0; i < list.length; i += 3) {
      list[i] -= piece.position.x
      list[i + 2] -= piece.position.z
    }
    geo.setAttribute('position', new THREE.Float32BufferAttribute(list, 3))
    geo.computeVertexNormals()
    const m = new THREE.Mesh(geo, material(c))
    m.receiveShadow = true
    m.userData.laid = true
    piece.add(m)
  }
  piece.updateMatrixWorld(true)
  return laid
}

// How a part of a model lies on land that is not flat (its userData.lies);
// a part that does not say is lifted to where it stands
export type Lies =
  | { how: 'slab'; color: number } // the piece's own ground
  | { how: 'flat'; color: number; outline: [number, number][] } // a road, in the model's metres
  | { how: 'long'; w: number; h: number; d: number } // a rail, a row of barley
  | { how: 'foot' } // stands with the rest of the model on its middle
  | { how: 'afloat' } // a ship: it lies on the water, not on the land under it
  | { how: 'gangway'; shore: [number, number]; deck: [number, number] } // a board along x from the shore (x, z) to a deck (x, and how high over the water)

// What a part that lies flat lays, where its piece stands
export function laidBy(o: THREE.Mesh, lies: Extract<Lies, { color: number }>): Laid {
  const v = new THREE.Vector3()
  const model = o.parent!
  let outline: [number, number][]
  if (lies.how === 'flat') outline = lies.outline.map(([x, z]) => (v.set(x, 0, z).applyMatrix4(model.matrixWorld), [v.x, v.z]))
  else {
    o.geometry.computeBoundingBox()
    const { min, max } = o.geometry.boundingBox!
    outline = [[min.x, min.z], [max.x, min.z], [max.x, max.z], [min.x, max.z]].map(([x, z]) => (v.set(x, 0, z).applyMatrix4(o.matrixWorld), [v.x, v.z]))
  }
  const r = (n: number) => Math.round(n * 100) / 100
  return { color: lies.color, over: lies.how === 'slab' ? 0 : 1, outline: outline.map(([x, z]) => [r(x), r(z)]) }
}
