import * as THREE from 'three/webgpu'
import { ashPile } from '../area/Models.ts'
import type { P } from './Places.ts'

// What a story sets in an area (forge 393b-3): props are where and when,
// models what they look like, put together from simple shapes.

export interface PropDef {
  id: string
  place: string
  model: string
  when?: string
  step?: string // while this step can be reached
  hidden?: boolean // glows on a day that shows what is hidden
  trail?: Trail // one after another to another place
  along?: readonly [number, number] // one, a metre long, drawn out between these shares of a road
}

export interface Trail {
  to: string
  every: number // metres
  from: number // from the start to the first
  until: number // from the last to the end
  sway?: number // metres to each side in turn
  wander?: number // metres it strays, slowly
  faces?: boolean // each turned the way it goes
  turn?: number // degrees, one way and the other
}

export interface ModelDef {
  id: string
  parts: readonly Part[]
}

// A file the game is made of too: a model, a picture or a sound. sha256 is
// what it is kept by, none while it is not here.
export interface AssetDef {
  id: string
  type: string
  title?: string
  credit?: string
  sha256?: string
  size?: number
}

// Where a part's files come from: each gives something at once and fills it
// in when the file is there (story/Files.ts)
export interface PartFiles {
  model(asset: string): THREE.Object3D
  picture(asset: string, on: THREE.MeshStandardNodeMaterial | THREE.MeshBasicNodeMaterial): void
}

type V3 = readonly [number, number, number]

// A shape, or a group of them. Lengths are metres, angles degrees, y up.
// Rings, discs, planes and tori lie flat until turned. The lengths come first
// in a size; how many flat sides stand for a round one may be left out.
export interface Part {
  shape?: 'box' | 'ball' | 'cylinder' | 'cone' | 'ring' | 'disc' | 'plane' | 'torus' | 'light' | 'ashes'
  size?: readonly number[]
  at?: V3
  turn?: V3 // about y first, then x and z
  scale?: V3
  color?: string // or "item", the color of what is gathered
  glow?: string
  shine?: number
  opacity?: number
  rough?: number
  flat?: boolean // not lit
  parts?: readonly Part[]
  asset?: string // a model kept as a file, in place of a shape
  picture?: string // a picture on a shape
}

export interface Step extends P {
  heading: number // radians, about y
}

const color = (c: string, item: number) => (c === 'item' ? item : parseInt(c.slice(1), 16))

export function buildParts(parts: readonly Part[], item = 0x888888, files?: PartFiles): THREE.Group {
  const g = new THREE.Group()
  for (const p of parts) {
    const o = p.parts ? buildParts(p.parts, item, files) : p.asset ? (files?.model(p.asset) ?? new THREE.Group()) : shapeOf(p, item, files)
    if (p.at) o.position.set(...p.at)
    if (p.turn) o.rotation.set(rad(p.turn[0]), rad(p.turn[1]), rad(p.turn[2]), 'YXZ')
    if (p.scale) o.scale.set(...p.scale)
    g.add(o)
  }
  return g
}

function shapeOf(p: Part, item: number, files?: PartFiles): THREE.Object3D {
  const [a = 1, b, c, d] = p.size ?? []
  if (p.shape === 'ashes') return ashPile()
  if (p.shape === 'light') return new THREE.PointLight(color(p.color ?? '#ffffff', item), a, b ?? 1)
  let shape: THREE.BufferGeometry
  switch (p.shape) {
    case 'ball':
      shape = new THREE.SphereGeometry(a, b ?? 16, c ?? 12)
      break
    case 'cylinder':
      shape = new THREE.CylinderGeometry(a, b ?? a, c ?? 1, d ?? 8)
      break
    case 'cone':
      shape = new THREE.ConeGeometry(a, b ?? 1, c ?? 12)
      break
    case 'ring':
      shape = new THREE.RingGeometry(a, b ?? 1, c ?? 24).rotateX(-Math.PI / 2)
      break
    case 'disc':
      shape = new THREE.CircleGeometry(a, b ?? 24).rotateX(-Math.PI / 2)
      break
    case 'plane':
      shape = new THREE.PlaneGeometry(a, b ?? 1).rotateX(-Math.PI / 2)
      break
    case 'torus':
      shape = new THREE.TorusGeometry(a, b ?? 1, c ?? 8, d ?? 24).rotateX(Math.PI / 2)
      break
    default:
      shape = new THREE.BoxGeometry(a, b ?? 1, c ?? 1)
  }
  const clear = p.opacity === undefined ? {} : { transparent: true, opacity: p.opacity, depthWrite: false }
  // a picture is seen as it is, unless a color is laid over it
  const tint = color(p.color ?? (p.picture ? '#ffffff' : '#888888'), item)
  if (p.flat) {
    const m = new THREE.MeshBasicNodeMaterial({ color: tint, ...clear })
    if (p.picture) files?.picture(p.picture, m)
    return new THREE.Mesh(shape, m)
  }
  const m = new THREE.MeshStandardNodeMaterial({ color: tint, roughness: p.rough ?? 1, ...clear })
  if (p.glow) {
    m.emissive = new THREE.Color(color(p.glow, item))
    m.emissiveIntensity = p.shine ?? 1
  }
  const mesh = new THREE.Mesh(shape, m)
  if (p.picture) {
    files?.picture(p.picture, m)
    mesh.userData.picture = true
  }
  return mesh
}

function rad(degrees: number): number {
  return (degrees * Math.PI) / 180
}

// Where each of a trail stands
export function trailSteps(a: P, b: P, t: Trail, seed = 1): Step[] {
  const len = Math.hypot(b.x - a.x, b.z - a.z)
  if (len < 1e-6) return []
  const ux = (b.x - a.x) / len
  const uz = (b.z - a.z) / len
  const out: Step[] = []
  for (let d = t.from, i = 0; d < len - t.until; d += t.every, i++) {
    const even = i % 2 === 0 ? 1 : -1
    const off = even * (t.sway ?? 0) - Math.sin(d * 0.7 + seed) * (t.wander ?? 0)
    out.push({ x: a.x + ux * d - uz * off, z: a.z + uz * d + ux * off, heading: (t.faces ? Math.atan2(ux, uz) : 0) - even * rad(t.turn ?? 0) })
  }
  return out
}

// A soft column of light over something hidden
export function glowAt({ x, z }: P): THREE.Mesh {
  const m = new THREE.Mesh(new THREE.CylinderGeometry(0.35, 0.6, 6, 12, 1, true), new THREE.MeshBasicNodeMaterial({ color: 0xffd98a, transparent: true, opacity: 0.28, depthWrite: false, side: THREE.DoubleSide }))
  m.position.set(x, 3, z)
  return m
}

export function dispose(g: THREE.Object3D): void {
  g.traverse((o) => {
    if (!(o instanceof THREE.Mesh) || o.userData.shared) return
    o.geometry.dispose()
  })
}
