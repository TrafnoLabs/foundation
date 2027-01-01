import * as THREE from 'three/webgpu'
import { float, max, mix, normalWorld, positionWorld, step, texture, uniform, vec3 } from 'three/tsl'

// The light of an area that comes from no one direction (forge 395a): the
// sky's from above and the ground's from below, less of it in corners, and
// that of every lamp. Both are read from two small pictures of the area
// (area/LightMap.ts), so ten lamps cost what one does. It is a light like
// any other to three.js, and so falls on whatever material there is.

/* eslint-disable @typescript-eslint/no-explicit-any */

export class SkyLight extends THREE.Light {
  readonly ground = new THREE.Color()
  // rgb: the lamps' light at a place; a: how high things stand about it
  lamps: THREE.DataTexture = nothing()
  // where they are from there: metres east and south, and their height
  toLamp: THREE.DataTexture = nothing()
  readonly origin = new THREE.Vector2()
  readonly size = new THREE.Vector2(1, 1)
  // how far before a face its light is looked up, in metres: a wall is lit as
  // the place before it is, not as what is inside it
  before = 1
  flicker = 1 // of the lamps
  lit = 1 // whether the lamps burn
}

function nothing(): THREE.DataTexture {
  const t = new THREE.DataTexture(new Uint16Array(4), 1, 1, THREE.RGBAFormat, THREE.HalfFloatType)
  t.needsUpdate = true
  return t
}

class SkyLightNode extends (THREE as any).AnalyticLightNode {
  static get type(): string {
    return 'SkyLightNode'
  }
  ground = uniform(new THREE.Color())
  origin = uniform(new THREE.Vector2())
  size = uniform(new THREE.Vector2(1, 1))
  before = uniform(1)
  lampsOn = uniform(1)
  lamps: any
  toLamp: any

  constructor(light: SkyLight | null = null) {
    super(light)
    this.lamps = texture(light?.lamps ?? nothing())
    this.toLamp = texture(light?.toLamp ?? nothing())
  }

  update(frame: unknown): void {
    super.update(frame)
    const l = this.light as SkyLight
    this.ground.value.copy(l.ground).multiplyScalar(l.intensity)
    this.origin.value.copy(l.origin)
    this.size.value.copy(l.size)
    this.before.value = l.before
    this.lampsOn.value = l.lit * l.flicker
    this.lamps.value = l.lamps
    this.toLamp.value = l.toLamp
  }

  setup(builder: any): void {
    const n = normalWorld
    const p = positionWorld
    const at = p.xz.add(n.xz.mul(this.before)).sub(this.origin).div(this.size)
    const a = this.lamps.sample(at).toVar()
    const b = this.toLamp.sample(at).toVar()
    // how deep in a corner it is: what stands about it is higher than it
    const deep = a.a.sub(p.y).mul(0.34).clamp(0, 1)
    const open = float(1).sub(deep.mul(0.62))
    const sky = mix(this.ground, this.colorNode, n.y.mul(0.5).add(0.5)).mul(open)
    const to = vec3(b.x, b.z.sub(p.y), b.y)
    const far = max(to.length(), 0.05)
    // light comes round a little, as it does from a wall it falls on
    const facing = n.dot(to.div(far)).mul(0.8).add(0.2).max(0.04)
    const over = p.y.sub(b.z).max(0)
    const fades = float(1).div(float(1).add(over.mul(over).mul(0.35)))
    const lamp = a.rgb.mul(facing).mul(fades).mul(this.lampsOn).mul(step(0.0001, a.r))
    builder.context.irradiance.addAssign(sky.add(lamp))
  }
}

;(SkyLight as any).registerNode(SkyLightNode)
