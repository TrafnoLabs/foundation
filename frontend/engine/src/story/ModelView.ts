import * as THREE from 'three/webgpu'
import { OrbitControls } from 'three/addons/controls/OrbitControls.js'
import { Renderer } from '../render/Renderer.ts'
import { modelOf } from './Files.ts'

// One model by itself, to be turned and looked at (forge 393j-1). It is
// drawn when it moves, not all the time.
export class ModelView {
  // How large it is, in metres
  readonly size: THREE.Vector3
  private readonly scene = new THREE.Scene()
  private readonly camera = new THREE.PerspectiveCamera(40, 1, 0.01, 5000)
  private readonly controls: OrbitControls
  private readonly renderer: Renderer
  private readonly observer: ResizeObserver
  private readonly model: THREE.Object3D

  private constructor(container: HTMLElement, renderer: Renderer, model: THREE.Object3D, background: string) {
    this.renderer = renderer
    this.model = model
    this.scene.background = new THREE.Color(background)
    const box = new THREE.Box3().setFromObject(model)
    this.size = box.getSize(new THREE.Vector3())
    const far = Math.max(this.size.length(), 0.01)
    const middle = box.getCenter(new THREE.Vector3())
    const sun = new THREE.DirectionalLight(0xffffff, 3)
    sun.position.copy(middle).add(new THREE.Vector3(far, far * 1.5, far * 0.7))
    sun.target.position.copy(middle)
    this.scene.add(model, new THREE.HemisphereLight(0xffffff, 0x777766, 1.6), sun, sun.target)
    this.camera.near = far / 1000
    this.camera.far = far * 20
    this.camera.position.copy(middle).add(new THREE.Vector3(0.9, 0.55, 1.1).multiplyScalar(far))
    this.controls = new OrbitControls(this.camera, renderer.canvas)
    this.controls.target.copy(middle)
    this.controls.addEventListener('change', this.draw)
    renderer.track(this.camera)
    this.observer = new ResizeObserver(() => {
      renderer.resize()
      this.draw()
    })
    this.observer.observe(container)
    this.controls.update()
    this.draw()
  }

  static async create(container: HTMLElement, bytes: ArrayBuffer, background: string): Promise<ModelView> {
    const model = await modelOf(bytes)
    const canvas = document.createElement('canvas')
    canvas.style.cssText = 'width:100%;height:100%;display:block'
    container.append(canvas)
    try {
      return new ModelView(container, await Renderer.create(canvas), model, background)
    } catch (err) {
      canvas.remove()
      throw err
    }
  }

  private readonly draw = () => this.renderer.render(this.scene, this.camera)

  dispose(): void {
    this.observer.disconnect()
    this.controls.dispose()
    this.scene.remove(this.model)
    this.renderer.dispose()
    this.renderer.canvas.remove()
  }
}
