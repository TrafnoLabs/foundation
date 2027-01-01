import * as THREE from 'three/webgpu'
import { mulberry32 } from '../voxel/Noise.ts'

// The people of a town's streets (forge 395d): they walk from one place of a
// street to another, stop for a while and go on. They are only seen: nobody
// talks to them, they stand in nobody's way, and nothing of a story hangs on
// them, so each player's are their own. All are drawn in four draws.

export interface Cell {
  x: number // its middle, metres
  z: number
  size: number
}

interface Walker {
  x: number
  z: number
  to: { x: number; z: number }
  cell: number
  waits: number // seconds
  pace: number // metres a second
  turn: number
  phase: number
  tall: number
}

const MOST = 90
const BY_NIGHT = 0.16 // the share of them still out
const CLOTHS = [0x6b4a3a, 0x7a6a48, 0x4f5f4a, 0x5b6478, 0x85513f, 0x8d7f66, 0x5f4a5c, 0x9a8a6a]

export class Folk {
  readonly group = new THREE.Group()
  private readonly cloaks: THREE.InstancedMesh
  private readonly rest: THREE.InstancedMesh
  private walkers: Walker[] = []
  private cells: readonly Cell[] = []
  private beside: number[][] = []
  private clear: (x: number, z: number) => boolean = () => true
  private up: (x: number, z: number) => number = () => 0
  private rand = mulberry32(11)
  private last = 0

  constructor() {
    const cloth = new THREE.MeshLambertNodeMaterial({ flatShading: true })
    this.cloaks = new THREE.InstancedMesh(join([[new THREE.ConeGeometry(0.42, 1.35, 6).translate(0, 0.92, 0), 0xffffff], [new THREE.ConeGeometry(0.26, 0.36, 6).translate(0, 1.92, 0), 0xe0d8d0]]), cloth, MOST)
    this.rest = new THREE.InstancedMesh(join([[new THREE.IcosahedronGeometry(0.2, 0).translate(0, 1.72, 0.03), 0xd9b38c], [new THREE.BoxGeometry(0.4, 0.26, 0.24).translate(0, 0.13, 0), 0x3a2a1e]]), cloth, MOST)
    cloth.vertexColors = true
    for (const m of [this.cloaks, this.rest]) {
      m.castShadow = m.receiveShadow = true
      m.frustumCulled = false
      m.count = 0
      this.group.add(m)
    }
    const c = new THREE.Color()
    for (let i = 0; i < MOST; i++) this.cloaks.setColorAt(i, c.set(CLOTHS[i % CLOTHS.length]))
  }

  get count(): number {
    return this.walkers.length
  }

  // Where they walk; clear says whether nothing stands at a place
  set(cells: readonly Cell[], clear: (x: number, z: number) => boolean, up: (x: number, z: number) => number): void {
    this.clear = clear
    this.up = up
    const same = cells.length === this.cells.length && cells.every((c, i) => c.x === this.cells[i].x && c.z === this.cells[i].z)
    if (same) return
    this.cells = cells
    this.beside = cells.map((a) => cells.flatMap((b, i) => (Math.abs(Math.hypot(a.x - b.x, a.z - b.z) - a.size) < 0.1 ? [i] : [])))
    this.rand = mulberry32(11)
    this.walkers = []
    const many = Math.min(MOST, Math.round(cells.length * 1.1))
    for (let i = 0; i < many * 4 && this.walkers.length < many; i++) {
      const cell = Math.floor(this.rand() * cells.length)
      const at = this.place(cell)
      if (at) this.walkers.push({ ...at, to: at, cell, waits: this.rand() * 6, pace: 0.9 + this.rand() * 0.6, turn: this.rand() * 6.28, phase: this.rand() * 6.28, tall: 0.88 + this.rand() * 0.2 })
    }
  }

  // Somewhere on a cell where nothing stands
  private place(cell: number): { x: number; z: number } | null {
    const c = this.cells[cell]
    for (let k = 0; k < 6; k++) {
      const [x, z] = [c.x + (this.rand() - 0.5) * c.size * 0.8, c.z + (this.rand() - 0.5) * c.size * 0.8]
      if (this.clear(x, z)) return { x, z }
    }
    return null
  }

  private free(a: { x: number; z: number }, b: { x: number; z: number }): boolean {
    const n = Math.ceil(Math.hypot(b.x - a.x, b.z - a.z) / 0.5)
    for (let i = 1; i <= n; i++) if (!this.clear(a.x + ((b.x - a.x) * i) / n, a.z + ((b.z - a.z) * i) / n)) return false
    return true
  }

  step(now: number, night: boolean): void {
    const dt = Math.min(0.1, Math.max(0, now - this.last))
    this.last = now
    const count = Math.round(this.walkers.length * (night ? BY_NIGHT : 1))
    this.cloaks.count = this.rest.count = count
    const [m, q, s] = [new THREE.Matrix4(), new THREE.Quaternion(), new THREE.Vector3()]
    for (let i = 0; i < count; i++) {
      const w = this.walkers[i]
      const [dx, dz] = [w.to.x - w.x, w.to.z - w.z]
      const far = Math.hypot(dx, dz)
      if (w.waits > 0) w.waits -= dt
      else if (far < 0.05) this.next(w)
      else {
        const go = Math.min(far, w.pace * dt)
        w.x += (dx / far) * go
        w.z += (dz / far) * go
        w.phase += dt * w.pace * 5.5
        const by = Math.atan2(Math.sin(Math.atan2(dx, dz) - w.turn), Math.cos(Math.atan2(dx, dz) - w.turn))
        w.turn += by * Math.min(1, dt * 6)
      }
      const walks = w.waits > 0 ? 0 : 1
      q.setFromEuler(new THREE.Euler(0, w.turn, Math.sin(w.phase) * 0.05 * walks))
      m.compose(new THREE.Vector3(w.x, this.up(w.x, w.z) + Math.abs(Math.cos(w.phase)) * 0.06 * walks, w.z), q, s.setScalar(w.tall))
      this.cloaks.setMatrixAt(i, m)
      this.rest.setMatrixAt(i, m)
    }
    this.cloaks.instanceMatrix.needsUpdate = this.rest.instanceMatrix.needsUpdate = count > 0
  }

  private next(w: Walker): void {
    for (let k = 0; k < 4; k++) {
      const near = this.beside[w.cell]
      const cell = near.length && this.rand() < 0.85 ? near[Math.floor(this.rand() * near.length)] : w.cell
      const to = this.place(cell)
      if (!to || !this.free(w, to)) continue
      w.to = to
      w.cell = cell
      w.waits = this.rand() < 0.3 ? 1 + this.rand() * 7 : 0
      return
    }
    w.waits = 1
  }

  dispose(): void {
    for (const m of [this.cloaks, this.rest]) {
      m.geometry.dispose()
      m.dispose()
    }
    ;(this.cloaks.material as THREE.Material).dispose()
  }
}

// Shapes made one, each of its color
function join(parts: [THREE.BufferGeometry, number][]): THREE.BufferGeometry {
  const at: number[] = []
  const tint: number[] = []
  for (const [shape, c] of parts) {
    const g = shape.index ? shape.toNonIndexed() : shape
    const p = g.getAttribute('position')
    const color = new THREE.Color(c)
    for (let i = 0; i < p.count; i++) {
      at.push(p.getX(i), p.getY(i), p.getZ(i))
      tint.push(color.r, color.g, color.b)
    }
  }
  const g = new THREE.BufferGeometry()
  g.setAttribute('position', new THREE.Float32BufferAttribute(at, 3))
  g.setAttribute('color', new THREE.Float32BufferAttribute(tint, 3))
  g.computeVertexNormals()
  return g
}
