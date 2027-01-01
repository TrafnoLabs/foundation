import * as THREE from 'three/webgpu'
import { attribute, bool, cameraPosition, color, float, int, max, mix, normalLocal, normalWorld, positionLocal, positionWorld, screenCoordinate, sin, smoothstep, texture, time, transformNormalToView, uniform, vec2, vec3, vec4, vertexColor } from 'three/tsl'
import { layerOf, surfaces, surfaceTexture, type SurfaceName } from '../render/Surfaces.ts'
import type { GroundMap } from './GroundMap.ts'

// The materials an area is drawn with (forge 395): one for all that stands
// still, which reads from its corners what they are made of, one for the
// ground, and one for water. Few looks into small textures, and no light
// worked out that the area's light map has already (render/SkyLight.ts).

/* eslint-disable @typescript-eslint/no-explicit-any */

// What changes for a whole area at once
export const weather = {
  snow: uniform(0), // how much of it lies, 0 to 1
  wind: uniform(new THREE.Vector2(0.6, 0.25)), // how far things sway, metres in a strong gust
  night: uniform(0), // how far colors have faded, 0 to 1
  sky: uniform(new THREE.Color(0x9fb6cf)), // what water shows
  glint: uniform(new THREE.Color(0xffffff)), // the sun's or the moon's light on it
  sun: uniform(new THREE.Vector3(0.4, 0.8, 0.3)),
  seen: uniform(new THREE.Vector4()), // who may not be hidden, and how far about them one sees
}

const layer = (at: any, which: any): any => texture(surfaceTexture(), at).depth(int(which.add(0.5)))

// A shade (1 as it is) and a height from a surface's tile
const tile = (at: any, which: any): any => {
  const t = layer(at, which)
  return vec4(t.rgb.mul(2), t.a)
}

const flatTile = (name: SurfaceName, at: any): any => tile(at.div(surfaces[name].metres), float(layerOf(name)))

const SNOW = color(0xe9f0fa)

// By night colors fade toward blue, as they do to the eye; what a lamp lights
// keeps what is left of its own
const dimmed = (c: any): any => mix(c, c.dot(vec3(0.3, 0.55, 0.15)).mul(vec3(0.86, 1, 1.28)), weather.night)

// Lays snow on what looks up, more of it where the surface is low
function snowed(c: any, height: any, up: any, drift: any = 0.5): any {
  const edge = float(1).sub(weather.snow)
  const lies = smoothstep(edge.mul(0.9).add(0.1), edge.mul(0.9).add(0.35), up.mul(float(1.1).sub(height.mul(0.35)))).mul(smoothstep(0, 0.08, weather.snow))
  return mix(c, SNOW.mul(height.mul(0.12).add(0.66)).mul(float(drift).mul(0.24).add(0.88)).mul(float(1).sub((weather.night as any).mul(0.8))), lies)
}

let solid: THREE.MeshLambertNodeMaterial | null = null
let wild: THREE.MeshLambertNodeMaterial | null = null

// What grows of itself is lit as the ground it grows on, whichever way its
// blades look, so that they are one meadow
export function wildMaterial(): THREE.MeshLambertNodeMaterial {
  if (wild) return wild
  const m = solidMaterial().clone() as THREE.MeshLambertNodeMaterial
  m.side = THREE.DoubleSide
  m.normalNode = transformNormalToView(vec3(0, 1, 0))
  return (wild = m)
}

// What welded pieces are drawn with (area/Weld.ts). Each corner has its
// color, where it is on its tile, and made: the tile's layer, how much it
// shines of itself, and how far it sways.
export function solidMaterial(): THREE.MeshLambertNodeMaterial {
  if (solid) return solid
  const m = new THREE.MeshLambertNodeMaterial()
  const made: any = attribute('made', 'vec3')
  const t = tile(attribute('uv', 'vec2'), made.x).toVar()
  const own: any = (vertexColor() as any).rgb
  const glow = made.y
  const lit = own.mul(mix(t.rgb, vec3(1), glow.clamp(0, 1)))
  m.colorNode = snowed(mix(dimmed(lit), lit, glow.clamp(0, 1)), t.a, normalWorld.y.sub(glow.min(1)))
  m.emissiveNode = own.mul(glow)
  m.positionNode = swaying(made.z)
  m.maskNode = clearOf()
  m.maskShadowNode = bool(true) as any // what is seen through still casts its shadow
  return (solid = m)
}

// Whether a place is not in the way between the eye and whoever is played. The
// edge of the hole is a raster, which needs no sorting of what is behind it.
export function clearOf(): any {
  const who: any = weather.seen
  const p: any = positionWorld
  const way = who.xyz.sub(cameraPosition)
  const from = p.sub(cameraPosition)
  const t = from.dot(way).div(max(way.dot(way), 0.001))
  const off = from.sub(way.mul(t)).length().div(max(t.mul(who.w), 0.001))
  const grain = screenCoordinate.xy.dot(vec2(0.06711056, 0.00583715)).fract().mul(52.9829189).fract()
  const hides = t.lessThan(0.985).and(p.y.greaterThan(who.y.sub(0.3))).and(off.lessThan(grain.mul(0.45).add(0.75)))
  return who.w.lessThan(0.01).or(hides.not())
}

// The wind comes in gusts that go over the land, and each thing trembles too
function swaying(far: any): any {
  const p: any = positionLocal
  const gust = sin(p.x.mul(0.09).add(p.z.mul(0.06)).sub(time.mul(0.9))).mul(0.5).add(0.6)
  const shake = vec2(sin(time.mul(1.9).add(p.x.mul(0.7)).add(p.y.mul(0.5))), sin(time.mul(2.3).add(p.z.mul(0.8))))
  const by = vec2(weather.wind).mul(gust).add(shake.mul(0.16).mul(gust)).mul(far)
  return p.add(vec3(by.x, by.length().mul(-0.18), by.y))
}

// The ground of an area. Steep land has bare rock, by its corners' rock
export function groundMaterial(map: GroundMap, steep: boolean): THREE.MeshLambertNodeMaterial {
  const picture = new THREE.DataTexture(map.texels, map.w, map.d, THREE.RGBAFormat)
  picture.colorSpace = THREE.SRGBColorSpace
  picture.magFilter = picture.minFilter = THREE.LinearFilter
  picture.needsUpdate = true
  const m = new THREE.MeshLambertNodeMaterial()
  const p = positionWorld.xz
  const grown = flatTile('grass', p).toVar()
  const earth = flatTile('earth', p).toVar()
  // broad patches, and the earth's own lumps for the borders' ragged edge
  const broad = flatTile('plain', p.div(11)).a.sub(0.5).toVar()
  const ragged = earth.a.sub(0.45)
  const at = p.add(vec2(ragged, broad.mul(1.4)).mul(1.5)).sub(vec2(map.x0, map.z0)).div(vec2(map.width, map.depth))
  const laid = texture(picture, at).toVar()
  const bare = smoothstep(0.17, 0.33, laid.a.add(earth.a.sub(grown.a).mul(0.27))).toVar()
  const tint = laid.rgb.mul(mix(vec3(1), vec3(1.16, 1.04, 0.8), broad.mul(1.3).add(0.25).clamp(0, 1)).mul(broad.mul(0.4).add(1)))
  let soil = mix(tint.mul(grown.rgb), laid.rgb.mul(earth.rgb), bare)
  let lumps = mix(grown.a, earth.a, bare)
  if (map.paved) {
    const stones = flatTile('cobbles', p).toVar()
    const paved = smoothstep(0.7, 0.8, laid.a.add(stones.a.sub(0.5).mul(0.12)))
    soil = mix(soil, laid.rgb.mul(stones.rgb).mul(broad.mul(0.5).add(1)), paved)
    lumps = mix(lumps, stones.a, paved)
  }
  let c = soil
  if (steep) {
    const stony = flatTile('rock', p.add(vec2(positionWorld.y, positionWorld.y.mul(0.7))))
    c = mix(soil, color(0x77726a).mul(stony.rgb), smoothstep(0.3, 0.7, (attribute('rock', 'float') as any).add(stony.a.sub(0.5).mul(0.3))))
  }
  m.colorNode = snowed(dimmed(c), lumps, normalWorld.y.mul(float(1).sub(bare.mul(0.4))), broad.add(0.5))
  m.addEventListener('dispose', () => picture.dispose())
  return m
}

let water: THREE.MeshLambertNodeMaterial | null = null

// Water: two sheets of ripples that cross, the sky in them where one looks
// along it, and glints of the sun or the moon
export function waterMaterial(): THREE.MeshLambertNodeMaterial {
  if (water) return water
  const m = new THREE.MeshLambertNodeMaterial({ transparent: true, depthWrite: false })
  const p = positionWorld.xz
  const a = flatTile('plain', p.mul(0.62).add(vec2(time.mul(0.22), time.mul(0.09)))).a
  const b = flatTile('plain', p.mul(0.9).sub(vec2(time.mul(0.13), time.mul(0.2)))).a
  const wave = a.sub(b).toVar()
  const top = smoothstep(0.5, 0.9, normalLocal.y)
  const n = vec3(wave.mul(0.55), 1, a.add(b).sub(1).mul(0.45)).normalize()
  const eye = cameraPosition.sub(positionWorld).normalize()
  const along = float(1).sub(max(n.dot(eye), 0)).pow(3)
  const half = eye.add(vec3(weather.sun)).normalize()
  const glint = max(n.dot(half), 0).pow(90)
  m.colorNode = color(0x2f5d73).mul(wave.mul(0.7).add(1))
  m.emissiveNode = (weather.sky as any).mul(along.mul(0.75).add(0.06)).add((weather.glint as any).mul(glint)).mul(top)
  m.opacityNode = mix(float(0.72), float(0.94), along)
  return (water = m)
}
