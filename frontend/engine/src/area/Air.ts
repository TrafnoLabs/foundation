import * as THREE from 'three/webgpu'

// The light and weather of an area (forge 394g-5): which of its entries is
// seen, what an entry makes of the usual light, and the rain and snow. All
// of it follows from the hour and the story, so it is the same for whoever
// plays that hour.

export type WindFrom = 'north' | 'northeast' | 'east' | 'southeast' | 'south' | 'southwest' | 'west' | 'northwest'

export interface Air {
  title?: string
  from?: number // hours, 0 to 24; both or neither
  to?: number // smaller than from, over midnight
  when?: string // a condition of the story
  light?: string // #rrggbb
  bright?: number // 1 as usual
  sky?: string // of the fog too
  sight?: number // metres
  falls?: 'rain' | 'snow'
  much?: number // 0 to 1, 0.5 without it
  lies?: number // how much snow lies, 0 to 1
  wind?: number // m/s
  windFrom?: WindFrom // west without it
}

// Whether an hour is within an entry's
export function within(a: Air, hour: number): boolean {
  if (a.from === undefined || a.to === undefined) return true
  return a.from < a.to ? hour >= a.from && hour < a.to : hour >= a.from || hour < a.to
}

// The entry seen at an hour: the first that holds, or none (-1)
export function airAt(air: readonly Air[] | undefined, hour: number, holds: (when: string) => boolean): number {
  return air?.findIndex((a) => within(a, hour) && (!a.when || holds(a.when))) ?? -1
}

// The light as it is drawn
export interface Look {
  light: THREE.Color // the sun's
  bright: number // how much of the usual, of every light of the sky
  above: THREE.Color // the sky's light on things, and the ground's
  below: THREE.Color
  sky: THREE.Color
  fog: THREE.Color
  haze: number // one over how far one sees; 0 for no fog but the usual
  rain: number // 0 to 1
  snow: number
  lies: number // snow on what looks up
  wind: THREE.Vector2 // m/s, east and south
}

const NIGHT = 0.12 // what is left of a sky's color by night

const blows: Record<WindFrom, [number, number]> = {
  north: [0, 1],
  northeast: [-1, 1],
  east: [-1, 0],
  southeast: [-1, -1],
  south: [0, -1],
  southwest: [1, -1],
  west: [1, 0],
  northwest: [1, 1],
}

// The usual light of an area by day or by night
export function usual(night: boolean): Look {
  return {
    light: new THREE.Color(0xffe2b8),
    bright: 1,
    above: new THREE.Color(night ? 0x3a5186 : 0xa9c4ee),
    below: new THREE.Color(night ? 0x0d1018 : 0x54482f),
    sky: new THREE.Color(night ? 0x070a14 : 0x9fb6cf),
    fog: new THREE.Color(night ? 0x0a0e1a : 0x9fb6cf),
    haze: 0,
    rain: 0,
    snow: 0,
    lies: 0,
    wind: new THREE.Vector2(),
  }
}

export function lookOf(a: Air | undefined, night: boolean): Look {
  const l = usual(night)
  if (!a) return l
  const dark = night ? NIGHT : 1
  if (a.sky) {
    const sky = new THREE.Color(a.sky)
    // what is lit by the sky takes some of its color
    l.above.lerp(sky.clone().multiplyScalar(night ? 0.3 : 1), 0.6)
    l.sky.copy(sky).multiplyScalar(dark)
    l.fog.copy(l.sky)
  }
  if (a.light) {
    l.light.set(a.light)
    if (night) l.above.lerp(l.light.clone().multiplyScalar(0.3), 0.5)
  }
  l.bright = a.bright ?? 1
  l.haze = a.sight ? 1 / a.sight : 0
  if (a.falls) l[a.falls] = a.much ?? 0.5
  l.lies = a.lies ?? 0
  const [x, z] = blows[a.windFrom ?? 'west']
  l.wind.set(x, z).setLength(a.wind ?? 0)
  return l
}

// Part of the way (0 to 1) from one look to another
export function between(a: Look, b: Look, t: number): Look {
  const num = (x: number, y: number) => x + (y - x) * t
  return {
    light: a.light.clone().lerp(b.light, t),
    bright: num(a.bright, b.bright),
    above: a.above.clone().lerp(b.above, t),
    below: a.below.clone().lerp(b.below, t),
    sky: a.sky.clone().lerp(b.sky, t),
    fog: a.fog.clone().lerp(b.fog, t),
    haze: num(a.haze, b.haze),
    rain: num(a.rain, b.rain),
    snow: num(a.snow, b.snow),
    lies: num(a.lies, b.lies),
    wind: a.wind.clone().lerp(b.wind, t),
  }
}

// Where fog begins and hides everything, from the camera. The camera looks
// down from far off, so what one sees is counted from what it looks at, or
// thick fog would hide the player too.
export function fogReach(haze: number, distance: number, near: number, far: number): [number, number] {
  if (haze <= 0) return [near, far]
  const sight = 1 / haze
  return [Math.min(near, Math.max(0, distance - sight * 0.25)), Math.min(far, distance + sight)]
}

const MOST = 1400 // drops or flakes

// Rain and snow about what the camera looks at. They fall in the world and
// not with the camera, so turning the view leaves them where they are.
export class Falling {
  readonly group = new THREE.Group()
  private readonly rain: THREE.InstancedMesh
  private readonly snow: THREE.InstancedMesh
  private readonly seeds = new Float32Array(MOST * 4)
  private readonly gone = { rain: new THREE.Vector3(), snow: new THREE.Vector3() }
  private readonly m = new THREE.Matrix4()
  private readonly turn = new THREE.Quaternion()

  constructor() {
    const made = (g: THREE.BufferGeometry, color: number, opacity: number) => {
      const mesh = new THREE.InstancedMesh(g, new THREE.MeshBasicNodeMaterial({ color, transparent: true, opacity, depthWrite: false }), MOST)
      mesh.instanceMatrix.setUsage(THREE.DynamicDrawUsage)
      mesh.frustumCulled = false
      mesh.count = 0
      mesh.visible = false
      this.group.add(mesh)
      return mesh
    }
    this.rain = made(new THREE.BoxGeometry(0.03, 0.9, 0.03), 0xc4d2e0, 0.45)
    this.snow = made(new THREE.OctahedronGeometry(0.07), 0xffffff, 0.9)
    // the same each time, so two pictures of one hour are alike
    let n = 7
    for (let i = 0; i < this.seeds.length; i++) this.seeds[i] = (n = (n * 16807) % 2147483647) / 2147483647
  }

  get count(): number {
    return this.rain.count + this.snow.count
  }

  step(dt: number, look: Look, at: THREE.Vector3, distance: number, dim: number, eye?: THREE.Vector3): void {
    this.fall(this.rain, this.gone.rain, look.rain, dt, { x: look.wind.x * 0.6, y: -16, z: look.wind.y * 0.6 }, at, distance, 0, eye)
    this.fall(this.snow, this.gone.snow, look.snow, dt, { x: look.wind.x * 0.6, y: -1.8, z: look.wind.y * 0.6 }, at, distance, 0.5, eye)
    ;(this.rain.material as THREE.MeshBasicMaterial).color.set(0xc4d2e0).multiplyScalar(dim)
    ;(this.snow.material as THREE.MeshBasicMaterial).color.set(0xffffff).multiplyScalar(dim)
  }

  private fall(mesh: THREE.InstancedMesh, gone: THREE.Vector3, much: number, dt: number, v: { x: number; y: number; z: number }, at: THREE.Vector3, distance: number, drift: number, eye?: THREE.Vector3): void {
    const count = Math.round(MOST * Math.min(1, much))
    mesh.count = count
    mesh.visible = count > 0
    if (!count) return
    gone.x += v.x * dt
    gone.y += v.y * dt
    gone.z += v.z * dt
    const wide = Math.min(180, Math.max(24, distance * 1.4)) // the box they fall in
    const high = wide * 0.45
    const size = Math.max(1, distance / 32)
    // leaning with the wind
    this.turn.setFromUnitVectors(new THREE.Vector3(0, 1, 0), new THREE.Vector3(-v.x, -v.y, -v.z).normalize())
    const p = new THREE.Vector3()
    const scale = new THREE.Vector3()
    for (let i = 0; i < count; i++) {
      const [a, b, c, d] = [0, 1, 2, 3].map((k) => this.seeds[i * 4 + k])
      const sway = drift * Math.sin(gone.y * 1.3 + d * 6.28)
      p.set(
        at.x + mod(a * wide + gone.x * (0.8 + d * 0.4) + sway - at.x, wide) - wide / 2,
        at.y + mod(b * high + gone.y * (0.8 + d * 0.4) - at.y, high),
        at.z + mod(c * wide + gone.z * (0.8 + d * 0.4) + sway - at.z, wide) - wide / 2,
      )
      // one close to the camera is no larger than the rest, or it would be a
      // beam across the view
      scale.setScalar(size * (eye ? Math.min(1, p.distanceTo(eye) / distance) : 1))
      mesh.setMatrixAt(i, this.m.compose(p, this.turn, scale))
    }
    mesh.instanceMatrix.needsUpdate = true
  }

  dispose(): void {
    for (const m of [this.rain, this.snow]) {
      m.geometry.dispose()
      ;(m.material as THREE.Material).dispose()
      m.dispose()
    }
  }
}

const mod = (v: number, by: number) => ((v % by) + by) % by
