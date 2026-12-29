import * as THREE from 'three/webgpu'
import { OrbitControls } from 'three/addons/controls/OrbitControls.js'
import { Renderer } from '../render/Renderer.ts'
import { modelOf } from './Files.ts'

// One model by itself, to be turned and looked at (forge 393j-1). It is
// drawn when it moves, not all the time; one that turns by itself (forge
// 394b-4) always moves, unless the person asked for less motion.
export class ModelView {
  // How large it is, in metres
  readonly size = new THREE.Vector3()
  private readonly scene = new THREE.Scene()
  private readonly camera = new THREE.PerspectiveCamera(40, 1, 0.01, 5000)
  private readonly controls: OrbitControls
  private readonly renderer: Renderer
  private readonly observer: ResizeObserver
  private readonly model: THREE.Object3D
  private readonly sun = new THREE.DirectionalLight(0xffffff, 3)
  private frame = 0

  private constructor(container: HTMLElement, renderer: Renderer, model: THREE.Object3D, background: string, turns: boolean) {
    this.renderer = renderer
    this.model = model
    this.scene.background = new THREE.Color(background)
    this.scene.add(model, new THREE.HemisphereLight(0xffffff, 0x777766, 1.6), this.sun, this.sun.target)
    this.controls = new OrbitControls(this.camera, renderer.canvas)
    this.look()
    this.controls.addEventListener('change', this.draw)
    renderer.track(this.camera)
    this.observer = new ResizeObserver(() => {
      renderer.resize()
      this.draw()
    })
    this.observer.observe(container)
    this.controls.update()
    this.draw()
    if (!turns) return
    this.controls.autoRotate = !matchMedia('(prefers-reduced-motion: reduce)').matches
    this.controls.autoRotateSpeed = 1.5
    // a file of it may come after the first look
    let looked = performance.now()
    const turn = (now: number) => {
      this.frame = requestAnimationFrame(turn)
      if (now - looked > 500) {
        looked = now
        if (this.look()) this.draw()
      }
      this.controls.update()
    }
    this.frame = requestAnimationFrame(turn)
  }

  // Puts the camera where all of the model is seen; false when it is as large as before
  private look(): boolean {
    const box = new THREE.Box3().setFromObject(this.model)
    const size = box.getSize(new THREE.Vector3())
    if (box.isEmpty() || size.distanceTo(this.size) < 1e-4) return false
    this.size.copy(size)
    const far = Math.max(size.length(), 0.01)
    const middle = box.getCenter(new THREE.Vector3())
    this.sun.position.copy(middle).add(new THREE.Vector3(far, far * 1.5, far * 0.7))
    this.sun.target.position.copy(middle)
    this.camera.near = far / 1000
    this.camera.far = far * 20
    this.camera.updateProjectionMatrix()
    this.camera.position.copy(middle).add(new THREE.Vector3(0.9, 0.55, 1.1).multiplyScalar(far))
    this.controls.target.copy(middle)
    return true
  }

  static async create(container: HTMLElement, bytes: ArrayBuffer, background: string): Promise<ModelView> {
    return ModelView.of(container, await modelOf(bytes), background)
  }

  // The same of a model already made, which may turn by itself
  static async of(container: HTMLElement, model: THREE.Object3D, background: string, turns = false, forceWebGL = false): Promise<ModelView> {
    const canvas = document.createElement('canvas')
    canvas.style.cssText = 'width:100%;height:100%;display:block'
    container.append(canvas)
    try {
      return new ModelView(container, await Renderer.create(canvas, { forceWebGL }), model, background, turns)
    } catch (err) {
      canvas.remove()
      throw err
    }
  }

  private readonly draw = () => this.renderer.render(this.scene, this.camera)

  dispose(): void {
    cancelAnimationFrame(this.frame)
    this.observer.disconnect()
    this.controls.dispose()
    this.scene.remove(this.model)
    this.renderer.dispose()
    this.renderer.canvas.remove()
  }
}
