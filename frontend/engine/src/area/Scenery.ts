import * as THREE from 'three/webgpu'
import { attribute, cameraWorldMatrix, color, float, hash, mix, sin, smoothstep, time, uniform, uv, vec3, vec4 } from 'three/tsl'
import { SkyLight } from '../render/SkyLight.ts'
import type { LandGround } from './Land.ts'
import { laidBy, type Lies } from './LandMesh.ts'
import { groundMap, type GroundMap, type Laid } from './GroundMap.ts'
import { Heights, lightMap, numbers, type Lamp } from './LightMap.ts'
import { clearOf, groundMaterial, solidMaterial, weather, wildMaterial } from './Look.ts'
import { Folk, type Cell } from './Folk.ts'
import { wildGrowth } from './Models.ts'
import { coverOf, madeOf, MEADOW } from './Parts.ts'
import { mulberry32 } from '../voxel/Noise.ts'
import { Weld, type Made } from './Weld.ts'

// All that stands still in an area, as it is drawn (forge 395): its pieces
// welded into a few meshes, its ground with what they lay on it, and the
// light that is worked out once for all of it. The pieces themselves are not
// in the scene; the viewport keeps them for their doors, lamps and walls.

/* eslint-disable @typescript-eslint/no-explicit-any */

const STRETCH = 40 // metres of an area in one mesh
const MARGIN = 28 // metres round an area that its pictures cover
const WIDE = 1600 // metres of ground about it
const MOST_TUFTS = 4000 // clumps of them
const UP = new THREE.Vector3(0, 1, 0)
const MANY = 9000 // corners, past which a thing's shadow for lamps is a box's

export interface Standing {
  width: number // metres
  depth: number
  inside: boolean
  land: LandGround | null
  pieces: Iterable<THREE.Object3D>
  things: THREE.Object3D
  lamps: readonly Lamp[]
  smoke: readonly THREE.Vector3[]
  streets: readonly Cell[] // where a town's people walk
}

export class Scenery {
  readonly group = new THREE.Group()
  readonly sky = new SkyLight(0xffffff, 1)
  private readonly solid = new THREE.Group()
  private ground: THREE.Mesh | null = null
  private map: { key: string; map: GroundMap; material: THREE.Material } | null = null
  private welds: Weld[] = []
  private readonly stretches = new Map<string, { of: string; weld: Weld; mesh?: THREE.Mesh }>()
  private readonly halos = new Halos()
  private readonly smoke = new Smoke()
  readonly folk = new Folk()

  constructor() {
    this.wild.receiveShadow = true
    this.group.add(this.solid, this.wild, this.halos.mesh, this.smoke.mesh, this.folk.group, this.sky)
  }

  // The ground's material, for the land of an area that has some
  get groundMaterial(): THREE.Material | null {
    return this.map?.material ?? null
  }

  // Everything again: what stands, the ground and the light
  draw(s: Standing): void {
    const stretches = new Map<string, { meshes: THREE.Mesh[]; of: string }>()
    const laid: Laid[] = []
    for (const piece of s.pieces) {
      piece.updateMatrixWorld(true)
      piece.traverse((o) => {
        if (!(o instanceof THREE.Mesh)) return
        const lies = o.userData.lies as Lies | undefined
        if (lies?.how === 'slab' || lies?.how === 'flat') {
          if (!s.inside) laid.push(laidBy(o, lies))
          return
        }
        if (o.userData.laid) return
        const e = o.matrixWorld.elements
        const key = `${Math.floor(e[12] / STRETCH)} ${Math.floor(e[14] / STRETCH)}`
        let to = stretches.get(key)
        if (!to) stretches.set(key, (to = { meshes: [], of: '' }))
        to.meshes.push(o)
        to.of += `${o.id} ${o.geometry.id} ${e[12]} ${e[13]} ${e[14]} ${e[0]} ${e[2]},`
      })
    }
    // A stretch where nothing changed stays as it is, so that moving one piece
    // of a town does not make the whole town again
    for (const [key, w] of this.stretches) {
      if (stretches.get(key)?.of === w.of) continue
      this.stretches.delete(key)
      if (!w.mesh) continue
      w.mesh.geometry.dispose()
      this.solid.remove(w.mesh)
    }
    for (const [key, { meshes, of }] of stretches) {
      if (this.stretches.has(key)) continue
      const weld = new Weld()
      for (const o of meshes) weld.add(o, madeOf(o))
      let mesh: THREE.Mesh | undefined
      if (weld.size) {
        const made = (mesh = new THREE.Mesh(weld.geometry(), solidMaterial()))
        made.castShadow = weld.casts > 0
        made.receiveShadow = true
        made.onBeforeShadow = () => made.geometry.setDrawRange(0, weld.casts)
        made.onAfterShadow = () => made.geometry.setDrawRange(0, Infinity)
        this.solid.add(made)
      }
      this.stretches.set(key, { of, weld, mesh })
    }
    this.welds = [...this.stretches.values()].map((w) => w.weld).filter((w) => w.size)
    this.drawGround(s, [...laid, ...this.slabs])
    this.light(s)
    this.smoke.set(s.smoke)
    this.grow(s)
    this.folk.set(s.streets, (x, z) => this.standsAt(x, z) < (s.land?.at(x, z) ?? 0) + 0.4, (x, z) => s.land?.at(x, z) ?? 0)
  }

  // What lay on the land and was taken off its pieces when they were put on it
  slabs: Laid[] = []

  // Grass, flowers and stones on what is grown over, where nothing stands: the
  // same ones each time, for they follow from the place alone
  private grow(s: Standing): void {
    this.wild.geometry.dispose()
    this.wild.geometry = new THREE.BufferGeometry()
    this.wild.visible = false
    if (s.inside || !this.map) return
    const { map } = this.map
    const rand = mulberry32(5)
    const w = new Weld()
    const n = Math.min(MOST_TUFTS, Math.round(s.width * s.depth * 0.13))
    const at = new THREE.Matrix4()
    const turn = new THREE.Quaternion()
    for (let i = 0; i < n; i++) {
      // a few together, with open ground between them
      const edge = MARGIN - 3
      const [cx, cz] = [rand() * (s.width + 2 * edge) - edge, rand() * (s.depth + 2 * edge) - edge]
      // thinner and thinner past the area's edge; on a piece of land there is none
      const past = Math.max(-cx, cx - s.width, -cz, cz - s.depth, 0)
      if (past > 0 && (s.land || rand() < past / edge)) continue
      for (let k = 0; k < 3; k++) {
        const [x, z, big, a, kind] = [cx + (rand() - 0.5) * 2.4, cz + (rand() - 0.5) * 2.4, 0.7 + rand() * 0.7, rand() * 6.28, rand()]
        if (s.land && (x < 0 || z < 0 || x >= s.width || z >= s.depth)) continue
        const t = (Math.floor(((z - map.z0) / map.depth) * map.d) * map.w + Math.floor(((x - map.x0) / map.width) * map.w)) * 4
        const y = s.land?.at(x, z) ?? 0
        if (map.texels[t + 3] || this.standsAt(x, z) > y + 0.3 || (s.land?.water !== undefined && y < s.land.water / 10 + 0.2)) continue
        at.compose(new THREE.Vector3(x, y, z), turn.setFromAxisAngle(UP, a), new THREE.Vector3(big, big, big))
        const g = wildGrowth(kind < 0.86 ? i % 4 : kind < 0.975 ? 4 + (i % 3) : 7)
        w.add(g, g.userData.made as Made, at)
      }
    }
    if (!w.size) return
    this.wild.geometry = w.geometry()
    this.wild.visible = true
  }

  private old: THREE.Texture[] = []
  private heights: Heights | null = null
  private readonly wild = new THREE.Mesh(new THREE.BufferGeometry(), wildMaterial())

  private standsAt(x: number, z: number): number {
    const h = this.heights!
    return h.top[Math.floor((z - h.z0) / h.cell) * h.w + Math.floor((x - h.x0) / h.cell)]
  }

  private drawGround(s: Standing, laid: readonly Laid[]): void {
    if (s.inside) {
      this.forgetMap()
      this.showGround(null)
      return
    }
    const key = JSON.stringify([s.width, s.depth, !!s.land, laid])
    if (this.map?.key !== key) {
      this.forgetMap()
      const map = groundMap(s.width, s.depth, MARGIN, MEADOW, laid, coverOf)
      this.map = { key, map, material: groundMaterial(map, !!s.land) }
    }
    this.showGround(s.land ? null : s)
  }

  private showGround(s: Standing | null): void {
    if (!s) {
      if (this.ground) this.ground.visible = false
      return
    }
    if (!this.ground) {
      const g = new THREE.PlaneGeometry(WIDE, WIDE).rotateX(-Math.PI / 2)
      g.setAttribute('rock', new THREE.Float32BufferAttribute(new Float32Array(4), 1))
      this.ground = new THREE.Mesh(g)
      this.ground.receiveShadow = true
      this.group.add(this.ground)
    }
    this.ground.visible = true
    this.ground.material = this.map!.material
    this.ground.position.set(s.width / 2, 0, s.depth / 2)
  }

  private forgetMap(): void {
    this.map?.material.dispose()
    this.map = null
  }

  // The light again, as when a thing or a lamp was moved
  light(s: Standing): void {
    // as fine as is seen: a room's furniture is small
    const cell = s.inside ? 0.125 : Math.max(0.5, Math.max(s.width, s.depth) / 500)
    const h = new Heights(s.width, s.depth, cell, s.inside ? 1 : MARGIN, (x, z) => s.land?.at(x, z) ?? 0)
    for (const w of this.welds) {
      let from = 0
      for (const [a, b] of [...w.loose, [w.corners.length, 0]]) {
        h.lay(w.corners, false, from, a)
        if (b) h.lay(w.corners, true, a, b)
        from = b
      }
    }
    s.things.updateMatrixWorld(true)
    s.things.traverse((o) => o instanceof THREE.Mesh && !(o.material as THREE.Material).transparent && h.lay(trianglesOf(o)))
    this.heights = h
    const m = lightMap(h, s.lamps, s.inside ? 0.5 : 0)
    // those before these are still bound until the next frame is drawn
    for (const t of this.old) t.dispose()
    this.old = [this.sky.lamps, this.sky.toLamp]
    this.sky.lamps = numbers(m.light, m.w, m.d)
    this.sky.toLamp = numbers(m.from, m.w, m.d)
    this.sky.origin.set(m.x0, m.z0)
    this.sky.size.set(m.w * m.cell, m.d * m.cell)
    this.sky.before = s.inside ? 0.45 : 1
    this.halos.set(s.lamps, s.inside)
  }

  // Each frame: fires are never still
  step(seconds: number, lit: boolean, bright: number): void {
    this.folk.step(seconds, lit)
    const f = 1 + 0.045 * Math.sin(seconds * 9.1) + 0.035 * Math.sin(seconds * 13.7 + 1) + 0.03 * Math.sin(seconds * 4.3 + 2)
    this.sky.flicker = f
    this.sky.lit = lit ? 1 : 0
    this.halos.step(lit ? f : 0)
    this.smoke.step(bright)
  }

  dispose(): void {
    for (const m of this.solid.children as THREE.Mesh[]) m.geometry.dispose()
    this.ground?.geometry.dispose()
    this.forgetMap()
    for (const t of [...this.old, this.sky.lamps, this.sky.toLamp]) t.dispose()
    this.halos.mesh.geometry.dispose()
    this.folk.dispose()
    this.smoke.mesh.geometry.dispose()
  }
}

// A mesh's triangles where it stands, or those of the box round one of many
function trianglesOf(o: THREE.Mesh): ArrayLike<number> {
  let g = o.geometry
  if ((g.index ?? g.getAttribute('position')).count > MANY) {
    g.computeBoundingBox()
    const { min, max } = g.boundingBox!
    g = new THREE.BoxGeometry(max.x - min.x, max.y - min.y, max.z - min.z).translate((max.x + min.x) / 2, (max.y + min.y) / 2, (max.z + min.z) / 2)
  }
  const at = g.getAttribute('position')
  const n = g.index ? g.index.count : at.count
  const out = new Float32Array(n * 3)
  const v = new THREE.Vector3()
  for (let i = 0; i < n; i++) v.fromBufferAttribute(at, g.index ? g.index.getX(i) : i).applyMatrix4(o.matrixWorld).toArray(out, i * 3)
  return out
}

// Squares that always look at the camera, all in one draw: each corner knows
// the middle of its square and its own place on it
function squares(n: number): THREE.BufferGeometry {
  const g = new THREE.BufferGeometry()
  const middle = new Float32Array(n * 12)
  const at = new Float32Array(n * 8)
  const info = new Float32Array(n * 12)
  const index: number[] = []
  for (let i = 0; i < n; i++) {
    at.set([0, 0, 1, 0, 1, 1, 0, 1], i * 8)
    index.push(i * 4, i * 4 + 1, i * 4 + 2, i * 4, i * 4 + 2, i * 4 + 3)
  }
  g.setAttribute('position', new THREE.BufferAttribute(middle, 3))
  g.setAttribute('uv', new THREE.BufferAttribute(at, 2))
  g.setAttribute('info', new THREE.BufferAttribute(info, 3))
  g.setIndex(index)
  return g
}

const facing = (middle: any, size: any): any => {
  const on: any = uv().sub(0.5).mul(size)
  return middle.add(cameraWorldMatrix.mul(vec4(on, 0, 0)).xyz)
}

// A soft glow in the air about each lamp, in place of a bloom over the screen
class Halos {
  readonly mesh: THREE.Mesh
  private readonly strength = uniform(0)

  constructor() {
    const m = new THREE.MeshBasicNodeMaterial({ transparent: true, depthWrite: false, blending: THREE.AdditiveBlending, fog: false })
    const info: any = attribute('info', 'vec3')
    const far = uv().sub(0.5).length().mul(2)
    const glow = float(1).sub(far).clamp(0, 1)
    m.colorNode = color(0xff9a45).mul(glow.pow(3).mul(0.55).add(glow.pow(12).mul(0.8))).mul(info.y).mul(this.strength)
    // toward the camera, so that the wall it hangs on does not cut it in half
    m.positionNode = facing(attribute('position', 'vec3'), info.x).add(cameraWorldMatrix.mul(vec4(0, 0, 0.9, 0)).xyz)
    this.mesh = new THREE.Mesh(squares(0), m)
    this.mesh.frustumCulled = false
    this.mesh.renderOrder = 3
  }

  set(lamps: readonly Lamp[], inside: boolean): void {
    this.mesh.geometry.dispose()
    const g = (this.mesh.geometry = squares(lamps.length))
    lamps.forEach((l, i) => {
      const much = Math.min(1.4, Math.max(...l.color) / 30)
      for (let k = 0; k < 4; k++) {
        g.getAttribute('position').setXYZ(i * 4 + k, l.x, l.y, l.z)
        g.getAttribute('info').setXYZ(i * 4 + k, inside ? 3.2 : 5.5, much * (inside ? 0.6 : 0.8), i)
      }
    })
    this.mesh.visible = lamps.length > 0
  }

  step(f: number): void {
    this.strength.value = f
  }
}

const PUFFS = 14 // from each chimney
const RISES = 9 // seconds

// Smoke from chimneys: puffs that rise, widen and lean with the wind, moved
// by the graphics card alone
class Smoke {
  readonly mesh: THREE.Mesh
  private readonly bright = uniform(1)

  constructor() {
    const m = new THREE.MeshBasicNodeMaterial({ transparent: true, depthWrite: false })
    const info: any = attribute('info', 'vec3')
    const age: any = time.div(RISES).add(info.x).fract().toVar()
    const seed = hash(info.x.mul(91).add(info.y.mul(17)))
    const up = age.mul(5.5)
    const lean: any = age.mul(age).mul(5).add(age)
    const middle = (attribute('position', 'vec3') as any).add(vec3((weather.wind.x as any).mul(lean).add(sin(age.mul(7).add(seed.mul(6.3))).mul(0.25)), up, (weather.wind.y as any).mul(lean)))
    m.positionNode = facing(middle, age.mul(2.6).add(0.6))
    m.maskNode = clearOf()
    const far = uv().sub(0.5).length().mul(2)
    m.colorNode = mix(color(0x6a6762), color(0xb9bcc2), age).mul(this.bright)
    m.opacityNode = (smoothstep(1, 0.1, far) as any).mul(smoothstep(0, 0.12, age)).mul(float(1).sub(age)).mul(0.34)
    this.mesh = new THREE.Mesh(squares(0), m)
    this.mesh.frustumCulled = false
    this.mesh.renderOrder = 2
  }

  set(from: readonly THREE.Vector3[]): void {
    this.mesh.geometry.dispose()
    const g = (this.mesh.geometry = squares(from.length * PUFFS))
    from.forEach((p, i) => {
      for (let n = 0; n < PUFFS; n++) {
        for (let k = 0; k < 4; k++) {
          g.getAttribute('position').setXYZ((i * PUFFS + n) * 4 + k, p.x, p.y, p.z)
          g.getAttribute('info').setXYZ((i * PUFFS + n) * 4 + k, n / PUFFS, i, 0)
        }
      }
    })
    this.mesh.visible = from.length > 0
  }

  step(bright: number): void {
    this.bright.value = bright
  }
}
