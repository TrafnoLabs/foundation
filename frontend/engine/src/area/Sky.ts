import * as THREE from 'three/webgpu'
import { atan, clamp, float, max, mix, positionLocal, sin, smoothstep, texture, time, uniform, vec2, vec3 } from 'three/tsl'
import type { MoonPhase } from '../sky/Moons.ts'
import { mulberry32 } from '../voxel/Noise.ts'
import type { Look } from './Air.ts'

// What is over an area, and round it as far as one sees: the sky from the
// horizon up, the sun, clouds that go with the wind, far hills, and by night
// stars and the two moons with their phases. It is drawn only where somebody
// sees it, through the player's eyes: from above one looks down.

/* eslint-disable @typescript-eslint/no-explicit-any */

const FAR = 900 // metres: nearer than where the camera stops seeing
const DUSK = new THREE.Color(0x2a3863) // the night's sky at the horizon, and overhead
const DEEP = new THREE.Color(0x0e1738)
const CLOUDS = 128 // the side of their picture

export class Sky {
  readonly group = new THREE.Group()
  private readonly low = uniform(new THREE.Color()) // at the horizon, as the fog is
  private readonly high = uniform(new THREE.Color())
  private readonly sun = uniform(new THREE.Vector3(0, 1, 0))
  private readonly light = uniform(new THREE.Color())
  private readonly cover = uniform(0.4)
  private readonly night = uniform(0)
  private readonly wind = uniform(new THREE.Vector2(1, 0))
  private readonly stars: THREE.Mesh
  private readonly moons: { mesh: THREE.Mesh; canvas: HTMLCanvasElement | null; map: THREE.Texture }[] = []
  private readonly clouds = cloudPicture()
  private phases = ''

  constructor(greater: THREE.Vector3, lesser: THREE.Vector3) {
    const dome = new THREE.Mesh(new THREE.SphereGeometry(FAR, 32, 20), this.air())
    dome.renderOrder = -10
    this.stars = new THREE.Mesh(starField(), this.shining())
    for (const [way, size] of [[greater, 84], [lesser, 46]] as const) {
      const canvas = typeof document === 'undefined' ? null : document.createElement('canvas')
      if (canvas) canvas.width = canvas.height = 128
      const map = canvas ? new THREE.CanvasTexture(canvas) : new THREE.Texture()
      map.colorSpace = THREE.SRGBColorSpace
      const mesh = new THREE.Mesh(new THREE.PlaneGeometry(size, size), new THREE.MeshBasicNodeMaterial({ map, transparent: true, depthWrite: false, fog: false }))
      mesh.position.copy(way).normalize().multiplyScalar(FAR * 0.94)
      mesh.lookAt(0, 0, 0)
      mesh.renderOrder = -8
      this.moons.push({ mesh, canvas, map })
    }
    this.stars.renderOrder = -9
    this.group.add(dome, this.stars, ...this.moons.map((m) => m.mesh))
    for (const o of this.group.children) o.frustumCulled = false
    this.group.visible = false
  }

  private shining(): THREE.MeshBasicNodeMaterial {
    const m = new THREE.MeshBasicNodeMaterial({ vertexColors: true, side: THREE.DoubleSide, transparent: true, depthWrite: false, fog: false, blending: THREE.AdditiveBlending })
    m.opacityNode = this.night.mul(float(1).sub(this.cover.mul(0.8)))
    return m
  }

  private air(): THREE.MeshBasicNodeMaterial {
    const m = new THREE.MeshBasicNodeMaterial({ side: THREE.BackSide, depthWrite: false, depthTest: false, fog: false })
    const way: any = (positionLocal as any).normalize()
    const up = max(way.y, 0)
    let c: any = mix(this.low as any, this.high as any, smoothstep(0, 0.55, up.sqrt().mul(0.8)))
    // the sun, and the glow about it
    const toSun = max(way.dot(this.sun), 0)
    const day = float(1).sub(this.night)
    c = c.add((this.light as any).mul(toSun.pow(900).mul(6).add(toSun.pow(24).mul(0.22))).mul(day).mul(float(1).sub(this.cover.mul(0.7))))
    // clouds, thinner toward the horizon, where they would be too small to draw
    const over = way.xz.div(up.add(0.16)).mul(0.16).add((this.wind as any).mul((time as any).mul(0.0016)))
    const thick = texture(this.clouds, over).r.mul(0.68).add(texture(this.clouds, over.mul(2.7).add(vec2(0.37, 0.11))).r.mul(0.32))
    const edge = float(0.72).sub(this.cover.mul(0.42))
    const cloud = smoothstep(edge, edge.add(0.2), thick).mul(smoothstep(0.02, 0.2, up))
    const lit = mix(this.low as any, vec3(1, 1, 1), 0.55).mul(mix(float(1), float(0.05), this.night)).mul(float(1.15).sub(thick.sub(edge).mul(0.9)))
    c = mix(c, lit, clamp(cloud.mul(0.9), 0, 1))
    // two lines of hills, the farther one nearly the sky's color
    const a: any = atan(way.z, way.x)
    const ridge = (by: number, high: number) => sin(a.mul(3).add(by)).mul(0.5).add(sin(a.mul(7).add(by * 2.3)).mul(0.3)).add(sin(a.mul(19).add(by * 4.1)).mul(0.09)).mul(0.5).add(0.62).mul(high)
    const hill: any = mix(this.low as any, vec3(0.1, 0.15, 0.11).mul(mix(float(1), float(0.03), this.night)), 0.5)
    for (const [by, high, near] of [[1, 0.075, 0.35], [4, 0.045, 0.75]] as const) {
      const top = ridge(by, high)
      const on = smoothstep(top.add(0.0015), top, way.y)
      // out of the haze that lies at their feet
      c = mix(c, mix(this.low as any, hill, clamp(way.y.div(high), 0, 1).mul(0.6).add(0.2).mul(near)), on)
    }
    m.colorNode = c
    return m
  }

  // As the light is now
  set(look: Look, night: boolean, sun: THREE.Vector3, moons: { greater: MoonPhase; lesser: MoonPhase } | null, falls: boolean): void {
    this.low.value.copy(look.fog)
    this.high.value.copy(look.sky)
    if (!night) this.high.value.multiply(new THREE.Color(0.34, 0.56, 0.95))
    else {
      // never quite black: what stands before it is
      this.low.value.lerp(DUSK, 0.5)
      this.high.value.lerp(DEEP, 0.7)
    }
    const thick = falls || look.haze > 0
    if (thick) this.high.value.lerp(look.fog, 0.75)
    this.cover.value = thick ? 1 : night ? 0.25 : 0.42
    this.night.value = night ? 1 : 0
    this.sun.value.copy(sun).normalize()
    this.light.value.copy(look.light).multiplyScalar(look.bright)
    this.wind.value.set(look.wind.x, look.wind.y).multiplyScalar(-1)
    if (this.wind.value.length() < 0.5) this.wind.value.set(1, 0.4)
    this.stars.visible = night && !thick
    for (const { mesh } of this.moons) mesh.visible = night && !thick
    const key = JSON.stringify(moons)
    if (!moons || key === this.phases) return
    this.phases = key
    ;[moons.greater, moons.lesser].forEach((phase, i) => {
      const { canvas, map } = this.moons[i]
      if (!canvas) return
      drawPhase(canvas, phase, i ? '#c8d6ff' : '#efe6d2')
      map.needsUpdate = true
    })
  }

  // Seen from wherever one is, it is as far
  follow(camera: THREE.Camera): void {
    this.group.position.copy(camera.position)
  }

  dispose(): void {
    for (const o of this.group.children as THREE.Mesh[]) {
      o.geometry.dispose()
      ;(o.material as THREE.Material).dispose()
    }
    for (const m of this.moons) m.map.dispose()
    this.clouds.dispose()
  }
}

// Clouds as a picture that goes on over its edges: four sizes of chance
function cloudPicture(): THREE.DataTexture {
  const n = CLOUDS
  const sum = new Float32Array(n * n)
  const rand = mulberry32(21)
  for (const [cells, much] of [[4, 0.5], [8, 0.27], [16, 0.15], [32, 0.08]] as const) {
    const at = Array.from({ length: cells * cells }, rand)
    const soft = (t: number) => t * t * (3 - 2 * t)
    for (let y = 0; y < n; y++) {
      for (let x = 0; x < n; x++) {
        const [u, v] = [(x / n) * cells, (y / n) * cells]
        const [i, j] = [Math.floor(u), Math.floor(v)]
        const [s, t] = [soft(u - i), soft(v - j)]
        const g = (a: number, b: number) => at[((j + b) % cells) * cells + ((i + a) % cells)]
        sum[y * n + x] += much * ((g(0, 0) * (1 - s) + g(1, 0) * s) * (1 - t) + (g(0, 1) * (1 - s) + g(1, 1) * s) * t)
      }
    }
  }
  const t = new THREE.DataTexture(Uint8Array.from(sum, (v) => Math.round(v * 255)), n, n, THREE.RedFormat)
  t.wrapS = t.wrapT = THREE.RepeatWrapping
  t.minFilter = THREE.LinearMipmapLinearFilter
  t.magFilter = THREE.LinearFilter
  t.generateMipmaps = true
  t.needsUpdate = true
  return t
}

// 700 stars in one draw, most of them small
function starField(): THREE.BufferGeometry {
  const rand = mulberry32(77)
  const at: number[] = []
  const color: number[] = []
  const [p, a, b] = [new THREE.Vector3(), new THREE.Vector3(), new THREE.Vector3()]
  const corner = new THREE.Vector3()
  for (let i = 0; i < 700; i++) {
    const y = 0.06 + 0.94 * rand()
    const turn = rand() * Math.PI * 2
    const flat = Math.sqrt(1 - y * y)
    p.set(Math.cos(turn) * flat, y, Math.sin(turn) * flat)
    a.set(-Math.sin(turn), 0, Math.cos(turn))
    b.crossVectors(p, a)
    const big = 0.7 + 1.6 * rand() ** 5
    const bright = 0.25 + 0.75 * rand() ** 2
    for (const [u, v] of [[1, 0], [0, 1], [-1, 0], [-1, 0], [0, -1], [1, 0]]) {
      corner.copy(p).multiplyScalar(FAR * 0.97).addScaledVector(a, u * big).addScaledVector(b, v * big)
      at.push(corner.x, corner.y, corner.z)
      color.push(bright, bright, bright * 1.05)
    }
  }
  const g = new THREE.BufferGeometry()
  g.setAttribute('position', new THREE.Float32BufferAttribute(at, 3))
  g.setAttribute('color', new THREE.Float32BufferAttribute(color, 3))
  return g
}

// A moon's disc with its lit part, drawn on a canvas: the dark disc, then
// the lit half on its side, then the terminator's ellipse adding to it
// (gibbous) or taking from it (crescent)
export function drawPhase(c: HTMLCanvasElement, m: MoonPhase, tint: string): void {
  const g = c.getContext('2d')
  if (!g) return
  const r = c.width / 2 - 1
  const cx = c.width / 2
  g.clearRect(0, 0, c.width, c.height)
  g.fillStyle = 'rgba(255,255,255,0.10)'
  g.beginPath()
  g.arc(cx, cx, r, 0, Math.PI * 2)
  g.fill()
  if (m.lit < 0.01) return
  const right = m.waxing
  const k = Math.abs(1 - 2 * m.lit) * r // the terminator ellipse's half width
  g.fillStyle = tint
  g.beginPath()
  // the lit half: from top to bottom round the lit side
  g.arc(cx, cx, r, -Math.PI / 2, Math.PI / 2, !right)
  // back up along the terminator: bulging into the dark side when more than half is lit
  const gibbous = m.lit > 0.5
  g.ellipse(cx, cx, k, r, 0, Math.PI / 2, -Math.PI / 2, gibbous ? !right : right)
  g.fill()
}
