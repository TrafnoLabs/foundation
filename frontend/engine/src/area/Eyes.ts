import type * as THREE from 'three/webgpu'
import type { Input } from '../input/Input.ts'
import type { Keys } from '../input/Keys.ts'

// Seeing an area through the player's eyes. It says only where one looks and
// where the camera is: walking, and what a click does, are the view's, and the
// same as from above. Yaw is as the camera from above has it, so that going
// from one to the other keeps the way one looks.

export const EYES = 1.68 // metres over the ground
const WIDE = 68 // degrees from top to bottom
const NEAR = 0.08
const TURNS = 2.2 // radians a second, by key
const STEEP = 1.35

export class Eyes {
  on = false
  yaw = 0
  pitch = 0 // up is more
  private before: { fov: number; near: number } | null = null
  private height = 0 // the ground under it, followed softly over a step
  private known = false
  private still = 10 // seconds since the player turned it
  private drag: { x: number; y: number } | null = null

  // Opens or closes the eyes: the camera is one and the same
  open(camera: THREE.PerspectiveCamera, yaw: number): void {
    this.on = true
    this.yaw = yaw
    this.pitch = -0.04
    this.known = false
    this.before ??= { fov: camera.fov, near: camera.near }
    camera.fov = WIDE
    camera.near = NEAR
    camera.updateProjectionMatrix()
  }

  close(camera: THREE.PerspectiveCamera): void {
    this.on = false
    if (!this.before) return
    Object.assign(camera, this.before)
    this.before = null
    camera.updateProjectionMatrix()
  }

  // Somewhere else at once, as through a door
  moved(): void {
    this.known = false
  }

  // The mouse turns it while it is caught, and by dragging where it cannot
  // be; not while the player reads something
  look(dt: number, input: Input, keys: Keys, free = true): void {
    let { dx, dy } = input.takeMouse()
    input.takeWheel()
    if (!free) {
      this.drag = null
      this.still += dt
      return
    }
    if (!input.locked) {
      const down = input.isButtonDown(0) || input.isButtonDown(2)
      dx = down && this.drag ? input.pointerX - this.drag.x : 0
      dy = down && this.drag ? input.pointerY - this.drag.y : 0
      this.drag = down ? { x: input.pointerX, y: input.pointerY } : null
    }
    const by = keys.axis(input, 'lookLeft', 'lookRight')
    this.still = dx || dy || by ? 0 : this.still + dt
    this.turn(-dx * 0.0022 - by * TURNS * dt, -dy * 0.0022)
  }

  turn(yaw: number, pitch: number): void {
    this.yaw += yaw
    this.pitch = Math.max(-STEEP, Math.min(STEEP, this.pitch + pitch))
  }

  // Turns toward a way on the ground by itself, unless the player is looking about
  toward(dx: number, dz: number, dt: number): void {
    if (this.still < 0.6 || Math.hypot(dx, dz) < 0.05) return
    const off = Math.atan2(-dx, -dz) - this.yaw
    this.yaw += Math.atan2(Math.sin(off), Math.cos(off)) * Math.min(1, dt * 5)
  }

  // The way one looks along the ground
  get ahead(): { x: number; z: number } {
    return { x: -Math.sin(this.yaw), z: -Math.cos(this.yaw) }
  }

  // How far to the side of where one looks a place is, in radians
  aside(dx: number, dz: number): number {
    const a = this.ahead
    return Math.atan2(a.x * dz - a.z * dx, a.x * dx + a.z * dz)
  }

  place(camera: THREE.PerspectiveCamera, at: { x: number; y: number; z: number }, dt: number, stride: number, moving: number): void {
    this.height = this.known ? this.height + (at.y - this.height) * Math.min(1, dt * 12) : at.y
    this.known = true
    // a step is felt, but little: more makes people unwell
    camera.position.set(at.x, this.height + EYES + Math.abs(Math.cos(stride)) * 0.035 * moving, at.z)
    camera.rotation.set(this.pitch, this.yaw, 0, 'YXZ')
  }
}

// What the eyes rest on: a dot in the middle of the view, a gold ring where a
// click or a key does something
export class Gaze {
  private readonly el = document.createElement('div')
  private was = ''

  constructor(container: HTMLElement) {
    this.el.dataset.gaze = ''
    this.el.style.cssText = 'position:absolute;left:50%;top:50%;z-index:2;display:none;box-sizing:border-box;border-radius:50%;transform:translate(-50%,-50%);pointer-events:none;box-shadow:0 0 3px rgba(0,0,0,0.8)'
    container.append(this.el)
  }

  // null hides it; '' is nothing in particular
  show(on: string | null): void {
    const is = on === null ? 'none' : on ? 'ring' : 'dot'
    if (is === this.was) return
    this.was = is
    this.el.style.display = is === 'none' ? 'none' : 'block'
    this.el.dataset.gaze = is
    const size = is === 'ring' ? 22 : 5
    this.el.style.width = this.el.style.height = `${size}px`
    this.el.style.border = is === 'ring' ? '2px solid #ffd54f' : 'none'
    this.el.style.background = is === 'ring' ? 'none' : 'rgba(255,255,255,0.85)'
  }

  dispose(): void {
    this.el.remove()
  }
}
