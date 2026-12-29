import * as THREE from 'three/webgpu'
import { Renderer } from '../render/Renderer.ts'
import type { GameFiles } from './Files.ts'
import { buildParts, dispose, type ModelDef } from './Props.ts'

// One picture of a model's four sides (forge 394f-2), all to one scale: what
// a model is held against its look by, and what people see of it in a list.
// Front and side are in the upper row, back and above in the lower.

const cell = 512
export const sides: readonly { name: string; from: readonly [number, number, number]; up: readonly [number, number, number] }[] = [
  { name: 'Front', from: [0, 0, 1], up: [0, 1, 0] },
  { name: 'Left side', from: [1, 0, 0], up: [0, 1, 0] },
  { name: 'Back', from: [0, 0, -1], up: [0, 1, 0] },
  { name: 'Above', from: [0, 1, 0], up: [0, 0, -1] },
]

const meters = (n: number) => `${n < 1 ? Math.round(n * 100) / 100 : Math.round(n * 10) / 10} m`

// How large it is, in words
export const sizeOf = (s: { x: number; y: number; z: number }) => `${meters(s.x)} wide, ${meters(s.y)} high, ${meters(s.z)} deep`

// Draws it as a JPEG. A model of files needs its game's; one that is not
// here is refused, since a picture of what stands in for it says nothing.
export async function modelSheet(def: Pick<ModelDef, 'parts'>, files?: GameFiles, forceWebGL = false): Promise<Blob> {
  const model = buildParts(def.parts, undefined, files)
  await files?.ready()
  const canvas = document.createElement('canvas')
  canvas.style.cssText = `position:fixed;left:-${cell * 4}px;top:0;width:${cell}px;height:${cell}px;pointer-events:none`
  document.body.append(canvas)
  let renderer: Renderer | undefined
  try {
    renderer = await Renderer.create(canvas, { forceWebGL })
    renderer.three.setPixelRatio(1)
    const box = new THREE.Box3().setFromObject(model)
    if (box.isEmpty()) throw new Error('there is nothing of it to be seen')
    const size = box.getSize(new THREE.Vector3())
    const middle = box.getCenter(new THREE.Vector3())
    const half = Math.max(size.x, size.y, size.z, 0.01) * 0.58
    const camera = new THREE.OrthographicCamera(-half, half, half, -half, half / 100, half * 20)
    const sun = new THREE.DirectionalLight(0xffffff, 2.6)
    const scene = new THREE.Scene()
    scene.background = new THREE.Color('#c9ced6')
    scene.add(model, new THREE.HemisphereLight(0xffffff, 0x8a8a80, 1.5), sun, sun.target)
    sun.target.position.copy(middle)

    const sheet = document.createElement('canvas')
    sheet.width = sheet.height = cell * 2
    const g = sheet.getContext('2d')!
    g.font = '600 22px sans-serif'
    g.textBaseline = 'top'
    for (const [i, s] of sides.entries()) {
      const from = new THREE.Vector3(...s.from)
      camera.up.set(...s.up)
      camera.position.copy(middle).addScaledVector(from, half * 10)
      camera.lookAt(middle)
      // From over the shoulder, so that no side is a flat patch of one color
      const right = new THREE.Vector3().crossVectors(camera.up, from)
      sun.position.copy(middle).addScaledVector(from, half * 6).addScaledVector(camera.up, half * 5).addScaledVector(right, half * 4)
      renderer.render(scene, camera)
      const [x, y] = [(i % 2) * cell, Math.floor(i / 2) * cell]
      g.drawImage(canvas, x, y, cell, cell)
      g.fillStyle = '#1b1f26'
      g.fillText(s.name, x + 14, y + 12)
    }
    g.fillStyle = '#7d8590'
    g.fillRect(cell - 1, 0, 2, cell * 2)
    g.fillRect(0, cell - 1, cell * 2, 2)
    g.fillStyle = '#1b1f26'
    g.textBaseline = 'bottom'
    g.fillText(sizeOf(size), 14, cell * 2 - 12)
    return await new Promise<Blob>((ok, no) => sheet.toBlob((b) => (b ? ok(b) : no(new Error('the picture of it could not be made'))), 'image/jpeg', 0.88))
  } finally {
    dispose(model)
    renderer?.dispose()
    canvas.remove()
  }
}
