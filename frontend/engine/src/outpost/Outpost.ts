import * as THREE from 'three/webgpu'
import type { ShipState, Vec3 } from '../ship/Ship.ts'
import { listed, sentence, several, type Making, type PackLike } from '../craft/Making.ts'
import { aName, nameOf, type Contract, type Designs } from '../story/World.ts'
import type { Knows } from '../story/Lore.ts'
import { wordsOf, type Say } from '../story/Words.ts'

// The outpost: a beacon at the moon's north pole and
// someone who offers contracts (game.contracts) handed in with a
// ship parked by the beacon (game.handIn). Skills (game.player) level up
// from what the contracts pay. The beacon's place on the server is the
// north pole at the moon's radius plus its hills; within 40 m counts.

export interface ContractList {
  giver: { name: string; title: string; line: string }
  contracts: Contract[]
}

export interface Progress {
  done: Record<string, boolean>
  xp: Record<string, number>
  levels: Record<string, number>
  unlocked?: Record<string, boolean> // designs contracts opened
  at?: [number, number, number] // where the player last stood; missing until they land
  needs?: { air: number; fed: number; health: number } // their body's needs when last saved
  jobs?: Record<string, number> // how many times they did each job
  home?: string // the building whose bed they last slept in
  tools?: Record<string, boolean> // the tools they crafted (drill)
  manuals?: Record<string, boolean> // manuals salvaged from wrecks (powerDrill)
  knows?: Knows // what they learned of the world
}

export const OUTPOST_REACH = 40

// What a piloting level gives: thrusters answer a better pilot harder
export function thrustFor(levels: Record<string, number> | undefined): number {
  return 1 + 0.1 * Math.max(0, (levels?.piloting ?? 1) - 1)
}

// The beacon's point as the server reckons it
export function beaconPoint(radius: number, amplitude: number): Vec3 {
  return { x: 0, y: radius + amplitude, z: 0 }
}

export function atOutpost(s: ShipState, radius: number, amplitude: number): boolean {
  const b = beaconPoint(radius, amplitude)
  return Math.hypot(s.x - b.x, s.y - b.y, s.z - b.z) <= OUTPOST_REACH
}

// Why a ship cannot hand in a contract, or '' (the blueprint decides)
export function handInProblem(m: Making, c: Contract, s: ShipState | null, p: Progress | null, designs: Designs, pack?: PackLike | null, say: Say<'outpost'> = wordsOf('outpost')): string {
  if (p?.done[c.id] && !c.job) return 'done'
  if (c.level && (p?.levels[c.skill] ?? 1) < c.level) return say('needsLevel', { skill: sentence(c.skill), level: c.level })
  if (!s) return say('needsShip', { reach: OUTPOST_REACH })
  const needs = c.needs ?? {}
  if (c.design && s.design !== c.design) return say('needsDesign', { ship: aName(nameOf(designs, c.design)) })
  if (needs.jump && !s.jump) return say('needsJump')
  const blocks = designs(s.design)?.blocks.length ?? 0
  if (needs.complete && s.placed.length < blocks) return say('needsBlocks', { blocks: several(blocks - s.placed.length, 'block') })
  const light = m.inOrder(needs.hold ?? {}).filter((k) => (s.cargo?.[k] ?? 0) < needs.hold![k])
  if (light.length) return say('needsHold', { what: listed(light.map((k) => m.amount(k, needs.hold![k]))) })
  const short = m.short(pack, needs.pack ?? {})
  if (short.length) return say('needsPack', { what: listed(short.map((k) => m.amount(k, needs.pack![k]))) })
  return ''
}

// The beacon mast and whoever speaks for the outpost, standing on the ground at the pole
export class OutpostModel {
  readonly group = new THREE.Group()
  private readonly lamp: THREE.Mesh
  readonly giverAt = new THREE.Vector3()

  constructor() {
    const metal = new THREE.MeshStandardNodeMaterial({ color: 0x9aa4ad, roughness: 0.5, metalness: 0.3 })
    const mast = new THREE.Mesh(new THREE.CylinderGeometry(0.15, 0.25, 9, 8), metal)
    mast.position.y = 4.5
    this.group.add(mast)
    const pad = new THREE.Mesh(new THREE.CylinderGeometry(6, 6, 0.3, 24), new THREE.MeshStandardNodeMaterial({ color: 0x3c4148, roughness: 0.8 }))
    pad.position.set(8, 0.1, 0)
    this.group.add(pad)
    this.lamp = new THREE.Mesh(new THREE.SphereGeometry(0.45, 16, 12), new THREE.MeshBasicNodeMaterial({ color: 0xff5252 }))
    this.lamp.position.y = 9.3
    this.group.add(this.lamp)
    // them: a suit of a body and a helmet
    const suit = new THREE.MeshStandardNodeMaterial({ color: 0xe0a040, roughness: 0.6 })
    const body = new THREE.Mesh(new THREE.CylinderGeometry(0.3, 0.35, 1.2, 10), suit)
    body.position.set(2, 0.9, 1)
    const head = new THREE.Mesh(new THREE.SphereGeometry(0.28, 12, 10), new THREE.MeshStandardNodeMaterial({ color: 0x80deea, roughness: 0.1 }))
    head.position.set(2, 1.75, 1)
    this.group.add(body, head)
    this.giverAt.set(2, 1.2, 1)
  }

  // Stands it on the ground at a point, its up away from the pull
  place(at: Vec3, up: Vec3): void {
    this.group.position.set(at.x, at.y, at.z)
    this.group.quaternion.setFromUnitVectors(new THREE.Vector3(0, 1, 0), new THREE.Vector3(up.x, up.y, up.z).normalize())
    this.group.updateMatrixWorld(true)
  }

  // Where they stand in the world
  giver(): Vec3 {
    const p = this.giverAt.clone().applyMatrix4(this.group.matrixWorld)
    return { x: p.x, y: p.y, z: p.z }
  }

  blink(t: number): void {
    this.lamp.visible = Math.sin(t * 3) > -0.3
  }
}

// The panel of whoever speaks for it: their line, each contract with Hand in, and
// the player's skills. Pure DOM; the viewport owns it.
export class ContractPanel {
  private readonly el: HTMLDivElement
  open = false

  private readonly say: Say<'outpost'>

  constructor(container: HTMLElement, say: Say<'outpost'> = wordsOf('outpost')) {
    this.say = say
    this.el = document.createElement('div')
    this.el.dataset.contracts = ''
    this.el.style.cssText =
      'position:absolute;right:12px;top:12px;z-index:4;display:none;width:340px;padding:10px 12px;border-radius:6px;max-height:calc(100% - 24px);overflow-y:auto;box-sizing:border-box;' +
      'background:rgba(14,16,22,0.92);border:1px solid #48536a;font:12px system-ui,sans-serif;color:#e4e9f2'
    container.appendChild(this.el)
  }

  show(list: ContractList, rows: { id: string; problem: string }[], progress: Progress | null, yours: readonly string[], onHandIn: (id: string) => void): void {
    const say = this.say
    this.open = true
    this.el.replaceChildren()
    const h = document.createElement('div')
    h.style.cssText = 'font:600 14px system-ui,sans-serif;margin-bottom:2px'
    h.textContent = say('giver', { name: list.giver.name, title: list.giver.title })
    const line = document.createElement('div')
    line.style.cssText = 'opacity:0.85;font-style:italic;margin-bottom:8px'
    line.textContent = say('line', { line: list.giver.line })
    this.el.append(h, line)
    let board = false
    for (const c of list.contracts) {
      if (c.job && !board) {
        // the job board below their own contracts
        board = true
        const jb = document.createElement('div')
        jb.dataset.jobBoard = ''
        jb.style.cssText = 'border-top:2px solid #5b6b8a;margin-top:6px;padding-top:6px;font:600 13px system-ui,sans-serif'
        jb.textContent = say('jobs')
        this.el.append(jb)
      }
      const row = rows.find((r) => r.id === c.id)
      const box = document.createElement('div')
      box.style.cssText = 'border-top:1px solid #333b4a;padding:6px 0'
      const t = document.createElement('div')
      t.style.cssText = 'display:flex;justify-content:space-between;gap:8px;align-items:center'
      const name = document.createElement('b')
      name.textContent = c.title
      const btn = document.createElement('button')
      btn.dataset.handIn = c.id
      const done = row?.problem === 'done'
      btn.textContent = say(done ? 'done' : 'handIn')
      btn.disabled = !!row?.problem
      btn.style.cssText = 'padding:2px 10px;border-radius:4px;border:1px solid #5b6b8a;background:transparent;color:#e4e9f2;cursor:pointer;opacity:' + (row?.problem ? '0.5' : '1')
      btn.onclick = (e) => {
        e.stopPropagation()
        onHandIn(c.id)
      }
      t.append(name, btn)
      const d = document.createElement('div')
      d.style.cssText = 'opacity:0.8;margin-top:2px'
      const times = c.job ? (progress?.jobs?.[c.id] ?? 0) : 0
      let line = say('pays', { what: c.description, xp: c.xp, skill: c.skill })
      if (times) line = say('times', { line, times })
      d.textContent = row?.problem && !done ? say('why', { line, why: row.problem }) : line
      box.append(t, d)
      this.el.append(box)
    }
    const skills = document.createElement('div')
    skills.dataset.skills = ''
    skills.style.cssText = 'border-top:1px solid #333b4a;padding-top:6px;opacity:0.9'
    // each skill its contracts teach, in the order they come up
    const taught = [...new Set(list.contracts.map((c) => c.skill))].map((k) => `${k} ${progress?.levels[k] ?? 1}`).join(' · ')
    skills.textContent = say(yours.length > 1 ? 'skillsMany' : yours.length ? 'skillsOne' : 'skills', { skills: taught, designs: yours.map((n) => `the ${n}`).join(' and ') })
    this.el.append(skills)
    this.el.style.display = 'block'
  }

  hide(): void {
    this.open = false
    this.el.style.display = 'none'
  }

  dispose(): void {
    this.el.remove()
  }
}
