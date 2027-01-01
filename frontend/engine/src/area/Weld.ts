import * as THREE from 'three/webgpu'
import { layerOf, surfaces, type SurfaceName } from '../render/Surfaces.ts'

// Makes many simple shapes one (forge 395a): every mesh of every piece of a
// stretch of an area goes into one, drawn at once. A corner keeps its color,
// what it is made of and where that is on its tile, worked out from the way
// its face looks, so that a surface goes on from one shape to the next.

// How a mesh is drawn, in its userData.made; worked out from its color
// (area/Models.ts) or said by whoever made it
export interface Made {
  surface: SurfaceName
  sway?: number // metres its top moves in the wind
  up?: boolean // lit as the ground it grows on, whichever way it looks
}

const UP = new THREE.Vector3(0, 1, 0)

export class Weld {
  private readonly at: number[] = []
  private readonly normal: number[] = []
  private readonly tint: number[] = []
  private readonly uv: number[] = []
  private readonly made: number[] = []
  // the first corners of the faces that cast a shadow, and of those that do not
  private readonly casting: number[] = []
  private readonly flush: number[] = []
  // the shapes that let light by, as [from, to) in numbers of at
  readonly loose: [number, number][] = []

  get size(): number {
    return this.at.length / 3
  }

  get corners(): readonly number[] {
    return this.at
  }

  // Adds a mesh as it stands in the world
  add(mesh: THREE.Mesh, made: Made, matrix = mesh.matrixWorld): void {
    const g = mesh.geometry
    const pos = g.getAttribute('position')
    const index = g.index
    const m = mesh.material as THREE.MeshStandardNodeMaterial
    const glow = m.emissive && (m.emissive.r || m.emissive.g || m.emissive.b) ? m.emissiveIntensity : 0
    const { metres, grain } = surfaces[made.surface] as { metres: number; grain?: boolean }
    const layer = layerOf(made.surface)
    g.computeBoundingBox()
    const { min, max } = g.boundingBox!
    // the way its longest side goes
    const size = new THREE.Vector3().subVectors(max, min).multiply(mesh.scale)
    const long = new THREE.Vector3(size.x >= size.y && size.x >= size.z ? 1 : 0, 0, 0)
    if (!long.x) long.set(0, size.y >= size.z ? 1 : 0, size.y >= size.z ? 0 : 1)
    long.transformDirection(matrix)
    const leafy = made.surface === 'leaves'
    const sway = made.sway ?? 0
    const p = [new THREE.Vector3(), new THREE.Vector3(), new THREE.Vector3()]
    const low = [0, 0, 0]
    const [n, e, u, v] = [new THREE.Vector3(), new THREE.Vector3(), new THREE.Vector3(), new THREE.Vector3()]
    const start = this.at.length
    const turned = matrix.determinant() < 0
    const count = index ? index.count : pos.count
    for (let i = 0; i < count; i += 3) {
      for (let k = 0; k < 3; k++) {
        const c = i + (turned ? 2 - k : k)
        p[k].fromBufferAttribute(pos, index ? index.getX(c) : c)
        low[k] = max.y > min.y ? (p[k].y - min.y) / (max.y - min.y) : 0
        p[k].applyMatrix4(matrix)
      }
      n.subVectors(p[1], p[0]).cross(e.subVectors(p[2], p[0]))
      if (n.lengthSq() < 1e-14) continue
      n.normalize()
      if (grain && Math.abs(long.dot(n)) < 0.5) u.copy(long)
      else if (Math.abs(n.y) > 0.95) u.set(1, 0, 0)
      else u.crossVectors(UP, n)
      u.addScaledVector(n, -u.dot(n)).normalize()
      v.crossVectors(n, u) // up, or as near to it as the face goes
      ;(mesh.castShadow ? this.casting : this.flush).push(this.at.length / 3)
      for (let k = 0; k < 3; k++) {
        this.at.push(p[k].x, p[k].y, p[k].z)
        if (made.up) this.normal.push(0, 1, 0)
        else this.normal.push(n.x, n.y, n.z)
        // a crown is dark underneath and light on top
        const shade = leafy ? 0.72 + 0.5 * low[k] : 1
        this.tint.push(m.color.r * shade, m.color.g * shade, m.color.b * shade)
        this.uv.push(p[k].dot(u) / metres, -p[k].dot(v) / metres)
        this.made.push(layer, glow, sway * (leafy ? 0.4 + 0.6 * low[k] : low[k] * low[k]))
      }
    }
    if (leafy || sway) this.loose.push([start, this.at.length])
  }

  get casts(): number {
    return this.casting.length * 3
  }

  geometry(): THREE.BufferGeometry {
    const g = new THREE.BufferGeometry()
    g.setAttribute('position', new THREE.Float32BufferAttribute(this.at, 3))
    g.setAttribute('normal', new THREE.Float32BufferAttribute(this.normal, 3))
    g.setAttribute('color', new THREE.Float32BufferAttribute(this.tint, 3))
    g.setAttribute('uv', new THREE.Float32BufferAttribute(this.uv, 2))
    g.setAttribute('made', new THREE.Float32BufferAttribute(this.made, 3))
    // those that cast a shadow are first, so that the others are left out of it
    g.setIndex([...this.casting.flatMap((i) => [i, i + 1, i + 2]), ...this.flush.flatMap((i) => [i, i + 1, i + 2])])
    return g
  }
}
