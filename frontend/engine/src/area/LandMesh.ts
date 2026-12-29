import * as THREE from 'three/webgpu'
import type { LandGround } from './Land.ts'
import { material } from './Models.ts'

// How the land under an area is drawn (forge 394g-2): one mesh in the
// colours of what is laid on it, its edge cut down to the ground about it,
// and its water; and how a piece's model is put on it.

const BARE = 0x3a4530 // where nothing is laid
const ROCK = 0x77726a // too steep to walk
const CUT = 0x4a3c2c // the edge

// How far a cut goes below the lowest of the land
const DEEP = 2

export interface LandLook {
  // the land with its edges, whose bottom is at floor
  land: THREE.Mesh
  water: THREE.Mesh | null
  floor: number
}

// Draws the land; laid gives the colour of the ground of what lies on a
// cell, or nothing for bare land
export function drawLand(g: LandGround, laid: (x: number, z: number) => number | undefined): LandLook {
  const at: number[] = []
  const tint: number[] = []
  const c = new THREE.Color()
  const face = (color: number, ...points: (readonly [number, number, number])[]) => {
    c.set(color)
    for (const p of points) {
      at.push(...p)
      tint.push(c.r, c.g, c.b)
    }
  }
  for (let z = 0; z < g.d; z++) {
    for (let x = 0; x < g.w; x++) {
      const color = laid(x, z) ?? BARE
      for (const t of g.triangles(x, z)) face(t.steep ? ROCK : color, t.at[0], t.at[1], t.at[2])
    }
  }
  const wet = g.water === undefined ? null : g.water / 10
  const [low] = g.range()
  const floor = Math.min(low, wet ?? low) - DEEP
  const wall = (x0: number, z0: number, x1: number, z1: number) => {
    const p = (x: number, z: number, y = g.corner(x, z) / 10): [number, number, number] => [x * g.cell, y, z * g.cell]
    const [a, b, d, e] = [p(x0, z0), p(x1, z1), p(x0, z0, floor), p(x1, z1, floor)]
    face(CUT, a, d, b)
    face(CUT, b, d, e)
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
  geo.setAttribute('color', new THREE.Float32BufferAttribute(tint, 3))
  geo.computeVertexNormals()
  const land = new THREE.Mesh(geo, tinted())
  land.receiveShadow = true
  land.castShadow = true
  let water: THREE.Mesh | null = null
  if (wet !== null && low < wet) {
    const W = g.w * g.cell
    const D = g.d * g.cell
    // A hair inside the area, so its sides do not fight with the land's
    water = new THREE.Mesh(new THREE.BoxGeometry(W - 0.04, wet - floor, D - 0.04), sea())
    water.position.set(W / 2, (wet + floor) / 2, D / 2)
    water.renderOrder = 1
  }
  return { land, water, floor }
}

let tintedMaterial: THREE.MeshStandardNodeMaterial | null = null
function tinted(): THREE.MeshStandardNodeMaterial {
  tintedMaterial ??= new THREE.MeshStandardNodeMaterial({ vertexColors: true, roughness: 0.95, metalness: 0, flatShading: true })
  return tintedMaterial
}

let seaMaterial: THREE.MeshStandardNodeMaterial | null = null
function sea(): THREE.MeshStandardNodeMaterial {
  seaMaterial ??= new THREE.MeshStandardNodeMaterial({ color: 0x3b6a8a, transparent: true, opacity: 0.72, roughness: 0.25, metalness: 0, depthWrite: false })
  return seaMaterial
}

// Puts a piece that stands where it was placed on the land: its own slab of
// ground goes, for the land has its colour; what lies flat is laid on the
// slopes; what is long follows them; and the rest is lifted to where it
// stands. Gives the colour its slab had.
export function putOnLand(piece: THREE.Group, g: LandGround): number | undefined {
  let color: number | undefined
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
    if (as?.how === 'slab') {
      color = as.color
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
    piece.add(m)
  }
  piece.updateMatrixWorld(true)
  return color
}

// How a part of a model lies on land that is not flat (its userData.lies);
// a part that does not say is lifted to where it stands
export type Lies =
  | { how: 'slab'; color: number } // the piece's own ground
  | { how: 'flat'; color: number; outline: [number, number][] } // a road, in the model's metres
  | { how: 'long'; w: number; h: number; d: number } // a rail, a row of barley
  | { how: 'foot' } // stands with the rest of the model on its middle
