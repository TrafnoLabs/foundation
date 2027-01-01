import * as THREE from 'three/webgpu'
import { GLTFLoader } from 'three/addons/loaders/GLTFLoader.js'
import { clone } from 'three/addons/utils/SkeletonUtils.js'
import type { AssetDef, PartFiles } from './Props.ts'

// A game's files in the engine (forge 393j-1): models and pictures made
// elsewhere, fetched once by their hash and shared by all that shows them.
// Until one is here nothing is drawn; one that cannot be is drawn as a box
// that says which it is, so it is found in the game and not in a log.

type Open = (sha256: string) => Promise<ArrayBuffer>

export class GameFiles implements PartFiles {
  private assets: Readonly<Record<string, AssetDef>> = {}
  private readonly models = new Map<string, Promise<THREE.Object3D>>()
  private readonly pictures = new Map<string, Promise<THREE.Texture>>()
  private readonly asked: Promise<unknown>[] = []
  private readonly open?: Open
  private gone = false

  constructor(open?: Open) {
    this.open = open
  }

  // The files the game has now; true when any is another than before
  setAssets(assets: Readonly<Record<string, AssetDef>> = {}): boolean {
    const was = this.assets
    this.assets = assets
    return changed(was, assets)
  }

  model(id: string): THREE.Object3D {
    const g = new THREE.Group()
    g.userData.file = true // filled in when the file is here: whoever joins shapes keeps it
    this.wait(this.read(this.models, id, (bytes) => modelOf(bytes))).then(
      (m) => {
        if (!this.gone) g.add(share(clone(m)))
      },
      () => {
        if (!this.gone) g.add(missing(nameOf(this.assets[id], id)))
      },
    )
    return g
  }

  picture(id: string, on: THREE.MeshStandardNodeMaterial | THREE.MeshBasicNodeMaterial): void {
    this.wait(this.read(this.pictures, id, (bytes) => pictureOf(bytes, this.assets[id].type))).then(
      (t) => {
        on.map = t
        on.needsUpdate = true
      },
      () => {
        on.map = words(nameOf(this.assets[id], id))
        on.needsUpdate = true
      },
    )
  }

  // An address a picture is shown at outside the scene, for whoever asks to
  // let go (URL.revokeObjectURL)
  address(id: string): Promise<string> {
    const { sha256 = '', type = '' } = this.assets[id] ?? {}
    if (!sha256 || !this.open) return Promise.reject(new Error(`the file ${id} is not here`))
    return this.open(sha256).then((bytes) => URL.createObjectURL(new Blob([bytes], { type: `image/${type === 'jpg' ? 'jpeg' : type}` })))
  }

  // Once everything asked for is here; refused when some of it cannot be
  async ready(): Promise<void> {
    await Promise.all(this.asked)
  }

  // Once everything asked for is here or cannot be
  async settled(): Promise<void> {
    await Promise.allSettled(this.asked)
  }

  dispose(): void {
    this.gone = true
    this.asked.length = 0
    for (const m of this.models.values()) m.then(freed, () => {})
    for (const p of this.pictures.values()) p.then((t) => t.dispose(), () => {})
    this.models.clear()
    this.pictures.clear()
  }

  private wait<T>(p: Promise<T>): Promise<T> {
    if (!this.asked.includes(p)) this.asked.push(p)
    return p
  }

  private read<T>(kept: Map<string, Promise<T>>, id: string, make: (bytes: ArrayBuffer) => Promise<T>): Promise<T> {
    const hash = this.assets[id]?.sha256
    if (!hash || !this.open) return Promise.reject(new Error(`the file ${id} is not here`))
    let p = kept.get(hash)
    if (!p) {
      p = this.open(hash).then(make)
      kept.set(hash, p)
      p.catch(() => kept.delete(hash)) // asked for again the next time
    }
    return p
  }
}

// Whether two games' files differ in what they show
export function changed(a: Readonly<Record<string, AssetDef>>, b: Readonly<Record<string, AssetDef>>): boolean {
  const ids = new Set([...Object.keys(a), ...Object.keys(b)])
  return [...ids].some((id) => a[id]?.sha256 !== b[id]?.sha256)
}

export function nameOf(a: AssetDef | undefined, id: string): string {
  return a ? `${a.id}.${a.type}` : id
}

// The server has looked at the file and found nothing in it that points
// anywhere else, so nothing but its own bytes is read.
export async function modelOf(bytes: ArrayBuffer): Promise<THREE.Object3D> {
  const { scene } = await new GLTFLoader().parseAsync(bytes, '')
  scene.traverse((o) => {
    if (o instanceof THREE.Mesh) o.castShadow = o.receiveShadow = true
  })
  return scene
}

async function pictureOf(bytes: ArrayBuffer, type: string): Promise<THREE.Texture> {
  const image = await createImageBitmap(new Blob([bytes], { type: `image/${type === 'jpg' ? 'jpeg' : type}` }), { imageOrientation: 'flipY' })
  const t = new THREE.Texture(image)
  t.flipY = false // it was turned when it was read
  t.colorSpace = THREE.SRGBColorSpace
  t.anisotropy = 4
  t.needsUpdate = true
  return t
}

// A copy shows the geometry of the one that is kept: whoever takes the copy
// away leaves that alone
function share(o: THREE.Object3D): THREE.Object3D {
  o.traverse((x) => (x.userData.shared = true))
  return o
}

function freed(o: THREE.Object3D): void {
  o.traverse((x) => {
    if (!(x instanceof THREE.Mesh)) return
    x.geometry.dispose()
    for (const m of [x.material].flat() as THREE.Material[]) {
      for (const v of Object.values(m)) if (v instanceof THREE.Texture) v.dispose()
      m.dispose()
    }
  })
}

// What stands where a model should: a box a metre high with its name on it
export function missing(name: string, what = 'This file'): THREE.Object3D {
  const m = new THREE.Mesh(new THREE.BoxGeometry(1.6, 1, 1.6), new THREE.MeshBasicNodeMaterial({ map: words(name, what) }))
  m.position.y = 0.5
  return m
}

function words(name: string, what = 'This file'): THREE.Texture {
  const c = document.createElement('canvas')
  c.width = 512
  c.height = 256
  const g = c.getContext('2d')!
  g.fillStyle = '#7a2f6b'
  g.fillRect(0, 0, c.width, c.height)
  g.fillStyle = '#ffffff'
  g.textAlign = 'center'
  g.font = '40px sans-serif'
  g.fillText(`${what} is not here`, 256, 110, 480)
  g.font = 'bold 48px sans-serif'
  g.fillText(name, 256, 180, 480)
  const t = new THREE.CanvasTexture(c)
  t.colorSpace = THREE.SRGBColorSpace
  return t
}
