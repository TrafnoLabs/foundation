import { aName, contractList, finished, nameOf, opened, type Amounts, type ShipDesign, type Surge, type Use, type UseName, type World, type WorldPackage } from '../story/World.ts'
import { docked, launchPlan, parkPlan } from '../ship/Dock.ts'
import { padCharge, padUnder, portOf, portPads, PORT_RATE } from '../ship/Pad.ts'
import { BAY_TOP, bayNear, clamped } from '../ship/Bay.ts'
import { blockCost, costLine, type Cost } from '../ship/Blueprint.ts'
import { armPicks, DEPOT_REACH, nextAssembly, wantedBlocks, yardShip } from '../ship/BlockWorks.ts'
import { components, forgeAction, forgeSpec, smeltMs, storable, taken, type ForgeState } from '../craft/Forge.ts'
import { FAB_KEYS, fabAction, recipeOf, type FabState } from '../craft/Fabricator.ts'
import { canJump, jumpTarget } from '../ship/Jump.ts'
import * as THREE from 'three/webgpu'
import { surfaceBelow, Walker, type WalkerTerrain } from '../character/Walker.ts'
import { FlyCamera } from '../camera/FlyCamera.ts'
import { Loop } from '../core/Loop.ts'
import { StatsOverlay } from '../debug/StatsOverlay.ts'
import { Input } from '../input/Input.ts'
import { Renderer } from '../render/Renderer.ts'
import { mulberry32 } from './Noise.ts'
import { CARGO_PER_HOLD, cargoOf, IDLE_HELM, liftOf, lookQuat, type Helm, type Quat, type ShipState } from '../ship/Ship.ts'
import { type GhostHit, ShipLayer } from '../ship/ShipLayer.ts'
import { DropPod } from '../landing/DropPod.ts'
import { firstHour, FirstHourPanel } from '../objectives/FirstHour.ts'
import { atOutpost, ContractPanel, handInProblem, OutpostModel, thrustFor, type ContractList, type Progress } from '../outpost/Outpost.ts'
import type { EditKind, MoonParams, VoxelEdit } from './Types.ts'
import { VoxelWorld } from './VoxelWorld.ts'
import { globeOf, groundOf, type Globe } from './Bodies.ts'
import { available, Fishing, FLEE_RANGE, floatModel, grazerDir, grazerModel, herdOf, HUNT_REACH, seaMesh, type Grazer } from '../wildlife/Wildlife.ts'
import { eat, FRESH, hungry, NeedsHud, ratesFor, rounded, stepNeeds, type Needs } from '../survival/Needs.ts'
import { countdown, dronesOf, shotHits, surgeAt, turretPick, type Drone } from '../surge/Surge.ts'
import { nearestSalvage, salvageKey, wreckSites, type Vec3 as WVec3 } from '../wreck/Wreck.ts'
import { digLimits, missing, moreToLearn, nextRecipe, type DigLimits } from '../craft/Crafting.ts'
import { listed, Making, NOTHING, sentence, told } from '../craft/Making.ts'
import { scan, scanLine, SCAN_COOLDOWN, SCAN_SHOW } from '../craft/Scanner.ts'
import { MATERIAL_ORE } from './Types.ts'
import { Hold, mineralsIn, secondsFor, spotKey, toolPower, workFor, type Contents } from '../craft/Mining.ts'

// What the player asks for; the host sends it to the server, which decides
export interface EditIntent {
  kind: EditKind
  x: number
  y: number
  z: number
  radius: number
  // What a dig took (m³ by material) or a fill needs, as this viewport
  // reckons it from the terrain it has; the server bounds it (V2)
  took?: { dust: number; rock: number; ore?: number; minerals?: Record<string, number> }
  needs?: number
}

// What the player carries, as the server keeps it (V2; craft/Making.ts reads
// and changes it by its game's materials)
export interface Carried {
  dust: number
  rock: number
  ore?: number // V8: from the asteroids
  food?: number // V9: rations harvested on the planet
  iron?: number // V20: smelted at a cabin's forge
  minerals?: Amounts // V29: what veins the rock, m³ by its id
  // everything else a game makes is kept by its own id
  coils?: number // V27: jump coils from the wrecks' drive cores
  parts?: Amounts // V30: what blocks are made of, a count by its id
  blocks?: Amounts // V37: finished blocks from the block works, a count by type
  capacity: number
}

// V9: a crop in the planet's soil, as game.crops keeps it
export interface CropState {
  x: number
  y: number
  z: number
  at: number // planted, Unix ms
}

export type ViewMode = 'fly' | 'walk'

// What the player asks of a ship (V3); the host sends each as a command
export type ShipIntent =
  | { kind: 'start'; id: string; design: string; x: number; y: number; z: number; q: Quat; bay?: string } // V34: a chip ship names its bay floor
  | { kind: 'place'; id: string; index: number }
  | { kind: 'fly'; id: string; x: number; y: number; z: number; q: Quat; v: [number, number, number]; pilot: boolean; charge?: number }
  | { kind: 'load'; id: string } // V4: empty the pack into its hold
  | { kind: 'refine'; id: string } // V4: one run of its refinery
  | { kind: 'damage'; id: string; blocks: number[] } // V5: blocks a crash broke
  | { kind: 'handIn'; id: string; contract: string } // V6: a contract at the outpost
  | { kind: 'crew'; id: string; aboard: boolean } // V7: board or leave as crew
  | { kind: 'stand'; x: number; y: number; z: number; needs?: Needs } // V8: save where the player stands (V10: and their needs)
  | { kind: 'eat' } // V10: one ration from the pack
  | { kind: 'downDrone'; surge: number; drone: number } // V16: a swarm surge's drone shot down
  | { kind: 'placeTurret'; x: number; y: number; z: number } // V17: the player's sentry turret set down on the moon
  | { kind: 'salvage'; wreck: string; index: number; x: number; y: number; z: number } // V15: a wreck's block torn off for scrap
  | { kind: 'forage'; what: 'fish' | 'hunt'; animal?: string; x: number; y: number; z: number } // V12: a fish caught, a grazer hunted
  | { kind: 'sleep'; id: string } // V13: a night in a cabin's bed
  | { kind: 'craft'; id: string; item: string } // V14: a tool made at a cabin's bench
  | { kind: 'smelt'; id: string; what?: string; from?: string } // V20: a load from the pack put in a building's forge (V36: or from a storage building)
  | { kind: 'takeIngots'; id: string; into?: string } // V20: what the forge made taken into the pack (V36: or into a storage building)
  | { kind: 'store' | 'withdraw'; id: string; stock: Record<string, number> } // V36: stock between the pack and a storage building
  | { kind: 'assemble'; id: string; block: string; count: number; from: string } // V37: finished blocks made at the block works from storage
  | { kind: 'armBuild'; id: string; ship: string; from: string } // V38: the shipyard's arms place a ship's blocks from storage
  | { kind: 'openPort'; id: string; pad: string; pad2?: string; from: string } // V39: a spaceport opened over its landing pads
  | { kind: 'launch'; id: string; tower?: string } // V40: a ship's docking clamp lets it go (a freighter or barge through an open spaceport)
  | { kind: 'dock'; id: string; bay: string } // V41: a flown ship parked back on a free bay floor
  | { kind: 'fabricate'; id: string; item: string } // V23: a recipe started at a building's fabricator
  | { kind: 'fitKit'; id: string } // V24: an ion thruster kit fitted to a ship
  | { kind: 'fitDrive'; id: string } // V27: a jump drive fitted to a ship
  | { kind: 'takeFabricated'; id: string } // V23: what the fabricator made taken into the pack
  | { kind: 'plant'; x: number; y: number; z: number } // V9: barley in the planet's soil
  | { kind: 'harvest'; crop: string } // V9: a ripe crop, as food

export interface CameraState {
  x: number
  y: number
  z: number
  yaw: number
  pitch: number
}

export interface RemoteCamera extends CameraState {
  id: string
  name: string
  color: string
}

export interface VoxelViewportOptions {
  params: MoonParams
  onEditIntent?: (e: EditIntent) => void
  // Called at most 10 times a second while the camera moves
  onCameraMove?: (c: CameraState) => void
  forceWebGL?: boolean
  viewDistance?: number
  // Show the frame-time overlay
  stats?: boolean
  // Start by flying the camera (the editor's view) or walking (V2)
  mode?: ViewMode
  onModeChange?: (m: ViewMode) => void
  // Ships (V3): what the player asks of them, and who the player is, to
  // know which ship they fly
  onShipIntent?: (i: ShipIntent) => void
  userId?: string
}

export interface ViewportStats {
  backend: string
  fps: number
  frameMs: number
  worstMs: number
  workMs: number
  drawCalls: number
  triangles: number
  chunksLoaded: number
  chunksMeshed: number
  queued: number
  sampleMs: number
  meshMs: number
  meshMB: number
  heapMB: number | null
  firstLoadMs: number | null
  edits: number
  editRoundTripMs: number | null
  mode: ViewMode
  // Walking: on the ground, the thrust pack, the pull (m/s²) and speed (m/s)
  grounded: boolean
  thrustPack: boolean
  gravity: number
  speed: number
  ships: number
  crashes: number
  piloting: string | null
  // V6: the outpost's panel is open, and the player's skill levels
  outpost: boolean
  levels: Record<string, number>
  // V7: the ship this player rides as crew
  crew: string | null
  // V8: the first hour's steps done, and whether the drop pod is coming down
  firstHour: string[]
  landing: boolean
  // V9: the crops shown, and how deep in the planet's air the camera is (0 out of it, 1 on the ground)
  crops: number
  air: number
  // V10: the body's needs while playing, and how often the player blacked out
  needs: Needs | null
  breathable: boolean
  blackouts: number
  // V12: the grazers shown near the player, and the fishing line
  grazers: number
  fishing: 'idle' | 'waiting' | 'bite'
}

const MIN_BRUSH = 0.75
const MAX_BRUSH = 6
const HARVEST_SECONDS = 1.5 // holding H on a ripe crop
const CHIP_GEOMETRY = new THREE.BoxGeometry(0.07, 0.07, 0.07)
const REACH = 80
// A hand tool reaches this far from the eyes
const HAND_REACH = 8

// A viewport onto a voxel moon: the renderer, the loop, a fly camera, the
// terrain, a brush that turns clicks into edit intents, other people's
// cameras and the stats overlay. Used by the Forge World tab and the
// engine's demo page; it knows nothing of React or the live connection.
export class VoxelViewport {
  readonly world: VoxelWorld
  readonly fly = new FlyCamera()
  readonly scene = new THREE.Scene()
  private readonly loop: Loop
  private readonly input: Input
  private readonly overlay: StatsOverlay | null
  private readonly brush: THREE.Mesh
  private readonly crosshair: HTMLDivElement
  private readonly hint: HTMLDivElement
  private brushRadius = 2
  private brushKind: EditKind = 'dig'
  private brushHit: THREE.Vector3 | null = null
  private repeat = 0
  // When each edit still on its way was asked for, oldest first
  private sentAt: number[] = []
  // Working the ground by holding (the user, 2026-11-26): the spot held, its
  // contents, the ring that fills and the chips that fly
  private readonly mining = new Hold()
  private miningSpot: { key: string; has: Contents & { empty: number }; centre: THREE.Vector3; radius: number } | null = null
  private readonly workRing: HTMLDivElement
  private readonly workLabel: HTMLDivElement
  private readonly chips = new THREE.Group()
  private chipList: { mesh: THREE.Mesh; v: THREE.Vector3; life: number }[] = []
  private chipTick = 0
  // Hold actions by key (salvaging, harvesting): the target held and when it is done
  private readonly actionHold = new Hold()
  private frameDt = 0
  private readonly remotes = new Map<string, { mesh: THREE.Mesh; label: HTMLDivElement; state: RemoteCamera }>()
  private editRoundTripMs: number | null = null
  private lastCamera: CameraState | null = null
  private mode: ViewMode = 'fly'
  private walker: Walker | null = null
  private carried: Carried | null = null
  private readonly pack: HTMLDivElement
  readonly shipLayer = new ShipLayer()
  private ghostHit: GhostHit | null = null
  private flyTick = 0
  // The outpost (V6)
  private readonly outpost = new OutpostModel()
  private readonly contracts: ContractPanel
  private contractList: ContractList | null = null
  // what the world's game digs, refines and makes
  private making = NOTHING
  private progress: Progress | null = null
  private outpostPlaced = false
  // V8: the first hour, and what this window saw of it
  private readonly journal: FirstHourPanel
  private walked = false
  private flew = false
  private journalAt = 0
  // How this world is made and what is in it, as its game says
  private land: World = {}
  private known = false // the game has come
  // V9: the planet with air seen from afar with its glow and sea, the crops and the sky's depth of air
  private globe: Globe | null = null
  private readonly planetGroup = new THREE.Group()
  private readonly cropsGroup = new THREE.Group()
  private readonly crops = new Map<string, { state: CropState; group: THREE.Group; ripe: boolean }>()
  private airDepth = 0
  private stars: THREE.Points | null = null
  private nearCrop: { id: string; ripe: boolean; left: number } | null = null
  // V8: the landing and the saved place
  private readonly pod = new DropPod()
  private placed = false // the walker has been put where it belongs this session
  private savedAt: { x: number; y: number; z: number } | null = null
  private saveTick = 15
  // V7: the ship this player rides as crew, as the server says
  private riding: string | null = null
  private nearGiver = false
  // V10: the body's needs, shown while on foot or aboard
  private needs: Needs = { ...FRESH }
  private savedNeeds: Needs | null = null
  private readonly needsHud: NeedsHud
  private breathable = true
  private blackouts = 0
  // V12: the sea, the herd and the fishing line
  private readonly wildGroup = new THREE.Group()
  private readonly wreckGroup = new THREE.Group() // V15
  private wrecks: { id: string; meshes: THREE.Mesh[]; centres: WVec3[] }[] = []
  private salvaged: Record<string, boolean> = {}
  private nearWreck: { wreck: string; index: number } | null = null
  // V16: swarm surges
  surgeOffset = 0 // ms added to the clock (tests)
  private readonly surgeGroup = new THREE.Group()
  private surgeHud: HTMLDivElement | null = null
  private surgeIndex = -1
  private swarm: { d: Drone; mesh: THREE.Mesh; at: THREE.Vector3 | null; gone: boolean }[] = []
  private surgeTick = 0
  // V17: sentry turrets, by user id, and when each fires next
  private turrets: Record<string, { at: THREE.Vector3; mesh: THREE.Group; head: THREE.Object3D; reload: number }> = {}
  private readonly turretGroup = new THREE.Group()
  // V21: the ore scanner's marks and its timers
  private readonly scanGroup = new THREE.Group()
  private scanLeft = 0
  private scanCool = 0
  myUserId = ''
  private herd: { g: Grazer; model: THREE.Group; shown: boolean; run: number; at: THREE.Vector3 }[] = []
  private taken: Record<string, number> = {}
  private readonly fishing = new Fishing(7)
  private readonly float = floatModel()
  private wildTick = 0
  private nearGrazer: string | null = null
  private facingWater: THREE.Vector3 | null = null

  private readonly container: HTMLElement
  private readonly renderer: Renderer
  private readonly opts: VoxelViewportOptions

  private constructor(container: HTMLElement, renderer: Renderer, opts: VoxelViewportOptions) {
    this.container = container
    this.renderer = renderer
    this.opts = opts
    const canvas = renderer.canvas
    canvas.tabIndex = 0
    this.input = new Input(canvas)
    this.world = new VoxelWorld({ params: opts.params, viewDistance: opts.viewDistance })
    this.scene.add(this.world.group)
    this.scene.add(this.shipLayer.group)
    this.scene.add(this.outpost.group)
    this.scene.add(this.pod.group)
    this.contracts = new ContractPanel(container)
    this.journal = new FirstHourPanel(container)
    this.needsHud = new NeedsHud(container)
    this.scene.background = new THREE.Color(0x05060a)
    this.addLightsAndSky()
    renderer.track(this.fly.camera)
    const R = opts.params.radius
    this.fly.lookFrom(new THREE.Vector3(R * 0.35, R * 1.25, R * 0.55), new THREE.Vector3(0, R * 0.9, 0))

    const brushMat = new THREE.MeshBasicNodeMaterial({ color: 0xff7043, transparent: true, opacity: 0.25, depthWrite: false })
    this.brush = new THREE.Mesh(new THREE.SphereGeometry(1, 24, 16), brushMat)
    this.brush.visible = false
    this.scene.add(this.brush)

    this.overlay = opts.stats === false ? null : new StatsOverlay(container)
    this.crosshair = document.createElement('div')
    this.crosshair.style.cssText =
      'position:absolute;left:50%;top:50%;width:14px;height:14px;margin:-7px 0 0 -7px;pointer-events:none;z-index:2;' +
      'border:2px solid rgba(255,255,255,0.75);border-radius:50%;display:none'
    container.appendChild(this.crosshair)
    this.workRing = document.createElement('div')
    this.workRing.dataset.work = ''
    this.workRing.style.cssText =
      'position:absolute;left:50%;top:50%;width:38px;height:38px;margin:-19px 0 0 -19px;pointer-events:none;z-index:2;border-radius:50%;display:none;' +
      '-webkit-mask:radial-gradient(circle,transparent 13px,#000 14px);mask:radial-gradient(circle,transparent 13px,#000 14px)'
    container.appendChild(this.workRing)
    this.workLabel = document.createElement('div')
    this.workLabel.style.cssText =
      'position:absolute;left:50%;top:50%;transform:translate(-50%,26px);pointer-events:none;z-index:2;display:none;font:11px system-ui,sans-serif;color:#eee;text-shadow:0 0 3px #000;white-space:nowrap'
    container.appendChild(this.workLabel)
    this.hint = document.createElement('div')
    this.hint.style.cssText =
      'position:absolute;bottom:10px;left:50%;transform:translateX(-50%);padding:4px 10px;border-radius:4px;z-index:2;' +
      'font:13px system-ui,sans-serif;color:#eee;background:rgba(0,0,0,0.55);pointer-events:none;white-space:nowrap'
    container.appendChild(this.hint)
    this.pack = document.createElement('div')
    this.pack.style.cssText =
      'position:absolute;left:10px;bottom:44px;padding:4px 10px;border-radius:4px;z-index:2;display:none;' +
      'font:12px system-ui,sans-serif;color:#eee;background:rgba(0,0,0,0.55);pointer-events:none;white-space:pre'
    this.pack.dataset.pack = ''
    container.appendChild(this.pack)
    if (opts.mode === 'walk') this.setMode('walk')
    this.updateHint()
    canvas.addEventListener('click', this.onCanvasClick)
    document.addEventListener('pointerlockchange', this.onLockChange)

    this.loop = new Loop({ step: (dt) => this.step(dt), render: (a) => this.render(a) })
    this.loop.start()
  }

  static async create(container: HTMLElement, opts: VoxelViewportOptions): Promise<VoxelViewport> {
    if (getComputedStyle(container).position === 'static') container.style.position = 'relative'
    const canvas = document.createElement('canvas')
    canvas.style.cssText = 'width:100%;height:100%;display:block;outline:none'
    container.appendChild(canvas)
    const renderer = await Renderer.create(canvas, { forceWebGL: opts.forceWebGL })
    return new VoxelViewport(container, renderer, opts)
  }

  private addLightsAndSky(): void {
    const sun = new THREE.DirectionalLight(0xfff4e0, 2.6)
    sun.position.set(0.6, 0.8, 0.35)
    this.scene.add(sun)
    this.scene.add(new THREE.HemisphereLight(0x8090b0, 0x201812, 0.35))
    // Stars: points on a far sphere
    const rand = mulberry32(42)
    const n = 2500
    const pos = new Float32Array(n * 3)
    for (let i = 0; i < n; i++) {
      const u = rand() * 2 - 1
      const a = rand() * Math.PI * 2
      const s = Math.sqrt(1 - u * u)
      pos.set([s * Math.cos(a) * 3000, u * 3000, s * Math.sin(a) * 3000], i * 3)
    }
    const g = new THREE.BufferGeometry()
    g.setAttribute('position', new THREE.BufferAttribute(pos, 3))
    const stars = new THREE.Points(g, new THREE.PointsNodeMaterial({ color: 0xcfd8ff, size: 1.5, sizeAttenuation: false }))
    stars.frustumCulled = false
    this.scene.add(stars)
    this.stars = stars
    // The crops, herd, wrecks and the rest, and a fishing float
    this.float.visible = false
    this.scene.add(this.planetGroup, this.cropsGroup, this.wildGroup, this.float, this.wreckGroup, this.surgeGroup, this.turretGroup, this.scanGroup, this.chips)
  }

  // V9: the planet with air, a flight away: a sphere seen from afar (just
  // under its lowest ground, so its terrain covers it close up), a thin glow
  // of air round it and, V12, the sea in its hollows
  private buildPlanet(): void {
    for (const o of [...this.planetGroup.children] as THREE.Mesh[]) {
      this.planetGroup.remove(o)
      o.geometry.dispose()
      ;(o.material as THREE.Material).dispose()
    }
    const at = this.globe
    if (!at) return
    const ball = new THREE.Mesh(new THREE.SphereGeometry(Math.min(at.radius - (at.hills * 4) / 9, (at.sea ?? at.radius) - 1.5), 48, 32), new THREE.MeshStandardNodeMaterial({ color: at.color, roughness: 1 }))
    ball.position.set(at.x, at.y, at.z)
    const glow = new THREE.Mesh(
      new THREE.SphereGeometry(at.radius + at.air, 48, 32),
      new THREE.MeshBasicNodeMaterial({ color: 0x7fb0ff, transparent: true, opacity: 0.12, side: THREE.BackSide, depthWrite: false }),
    )
    glow.position.copy(ball.position)
    this.planetGroup.add(ball, glow)
    const sea = seaMesh(at)
    if (sea) this.planetGroup.add(sea)
  }

  // How far a point is from the planet's centre, and the way up there
  private fromPlanet(p: { x: number; y: number; z: number }): number {
    const o = this.globe
    return o ? Math.hypot(p.x - o.x, p.y - o.y, p.z - o.z) : Infinity
  }

  private planetUp(p: { x: number; y: number; z: number }): THREE.Vector3 {
    const o = this.globe ?? { x: 0, y: 0, z: 0 }
    return new THREE.Vector3(p.x - o.x, p.y - o.y, p.z - o.z).normalize()
  }

  // V9: the sky turns blue and the stars fade as the camera goes down into the planet's air
  private stepSky(): void {
    const o = this.globe
    const t = o ? Math.min(1, Math.max(0, 1 - (this.fromPlanet(this.fly.camera.position) - o.radius - o.hills - 6) / o.air)) : 0
    if (Math.abs(t - this.airDepth) < 0.005) return
    this.airDepth = t
    ;(this.scene.background as THREE.Color).setRGB(0.02 + t * 0.46, 0.024 + t * 0.64, 0.04 + t * 0.86)
    if (this.stars) this.stars.visible = t < 0.6
  }

  // V9: the world's crops, as game.crops keeps them
  setCrops(crops: Record<string, CropState>): void {
    for (const [id, c] of this.crops) {
      if (crops[id]) continue
      this.cropsGroup.remove(c.group)
      this.crops.delete(id)
    }
    for (const [id, st] of Object.entries(crops)) {
      if (this.crops.has(id)) continue
      const group = cropModel()
      const up = this.planetUp(st)
      group.position.set(st.x, st.y, st.z)
      group.quaternion.setFromUnitVectors(new THREE.Vector3(0, 1, 0), up)
      this.cropsGroup.add(group)
      this.crops.set(id, { state: st, group, ripe: false })
    }
    this.growCrops()
  }

  // When a crop is ripe, in ms
  private ripeAt(c: CropState): number {
    return c.at + (this.land.crop?.ripe ?? 0) * 1000
  }

  // Each crop's size and colour from its age
  private growCrops(): void {
    const now = Date.now()
    for (const c of this.crops.values()) {
      const f = Math.min(1, Math.max(0, (now - c.state.at) / Math.max(1, this.ripeAt(c.state) - c.state.at)))
      c.group.scale.setScalar(0.3 + 0.7 * f)
      const ripe = f >= 1
      if (ripe !== c.ripe) {
        c.ripe = ripe
        for (const m of c.group.children) ((m as THREE.Mesh).material as THREE.MeshStandardNodeMaterial).color.set(ripe ? 0xd9b44a : 0x6f9a3c)
      }
    }
  }

  // On the planet's soil?
  private onPlanet(p: THREE.Vector3): boolean {
    const o = this.globe
    return !!o && Math.abs(this.fromPlanet(p) - o.radius) < o.hills + 6
  }

  // P plants where the player looks, H harvests the ripe crop beside them
  private stepFarming(): void {
    const crop = this.land.crop
    if (!crop) return
    const at = this.fly.camera.position
    let best: { id: string; ripe: boolean; left: number } | null = null
    let bd = 2.8
    for (const [id, c] of this.crops) {
      const d = Math.hypot(c.state.x - at.x, c.state.y - at.y, c.state.z - at.z) - 1.6
      if (d < bd) {
        bd = d
        best = { id, ripe: c.ripe, left: Math.max(0, Math.ceil((this.ripeAt(c.state) - Date.now()) / 1000)) }
      }
    }
    const changed = (best?.id ?? '') + (best?.ripe ? 'r' : '') !== (this.nearCrop?.id ?? '') + (this.nearCrop?.ripe ? 'r' : '')
    this.nearCrop = best
    if (changed) this.updateHint()
    if (!this.input.locked) return
    if (best?.ripe && this.holdKey('KeyH', `crop:${best.id}`, HARVEST_SECONDS, `cutting the ${crop.title}`, '#e8c95a')) this.opts.onShipIntent?.({ kind: 'harvest', crop: best.id })
    if (this.input.pressed('KeyP') && this.brushHit && this.onPlanet(this.brushHit)) {
      const h = this.brushHit
      this.opts.onShipIntent?.({ kind: 'plant', x: round2(h.x), y: round2(h.y), z: round2(h.z) })
    }
  }

  // --- Fishing and hunting (V12) ---

  // The grazers taken lately, as game.wildlife keeps them
  setWildlife(w: { taken: Record<string, number> } | null): void {
    this.taken = { ...(w?.taken ?? {}) }
  }

  private buildHerd(): void {
    for (const h of this.herd) this.wildGroup.remove(h.model)
    this.herd = (this.land.herd ? herdOf(this.world.generator.params.seed, this.land.herd) : []).map((g) => {
      const model = grazerModel()
      model.visible = false
      this.wildGroup.add(model)
      return { g, model, shown: false, run: 0, at: new THREE.Vector3() }
    })
  }

  // The ground's radius along a direction from the planet's centre (the generator's, so far ones show too)
  private groundRadius(o: Globe, d: { x: number; y: number; z: number }): number {
    const gen = this.world.generator
    let lo = o.radius - o.hills - 6
    let hi = o.radius + o.hills + 6
    for (let i = 0; i < 14; i++) {
      const mid = (lo + hi) / 2
      if (gen.density(o.x + d.x * mid, o.y + d.y * mid, o.z + d.z * mid) < 0) lo = mid
      else hi = mid
    }
    return lo
  }

  private stepWild(dt: number): void {
    const o = this.globe
    const { herd, fish } = this.land
    if (!o || (!herd && !fish)) return
    const w = this.walker as Walker
    const me = new THREE.Vector3(w.pos.x, w.pos.y, w.pos.z)
    const near = this.fromPlanet(w.pos) < o.radius + 80
    if (herd && !this.herd.length) this.buildHerd()
    this.wildTick -= dt
    const t = Date.now() / 1000
    let nearest: string | null = null
    let nd = HUNT_REACH
    for (const h of this.herd) {
      const free = near && !!herd && available(this.taken[h.g.id], Date.now(), herd)
      if (!free) {
        h.model.visible = false
        h.shown = false
        continue
      }
      // a grazer runs along its round when the player comes close
      if (h.shown && h.at.distanceTo(me) < FLEE_RANGE) h.run += dt * 6
      if (this.wildTick <= 0 || h.run > 0) {
        const d = grazerDir(h.g, t + h.run, o.radius)
        const r = this.groundRadius(o, d)
        h.shown = r > (o.sea ?? 0) + 0.3
        h.at.set(o.x + d.x * r, o.y + d.y * r, o.z + d.z * r)
        const up = new THREE.Vector3(d.x, d.y, d.z)
        const ahead = new THREE.Vector3().copy(h.at).sub(h.model.position)
        h.model.position.copy(h.at)
        h.model.quaternion.setFromUnitVectors(new THREE.Vector3(0, 1, 0), up)
        if (ahead.lengthSq() > 1e-6) {
          // face the way it moves
          const fwd = ahead.sub(up.clone().multiplyScalar(ahead.dot(up))).normalize()
          const local = fwd.applyQuaternion(h.model.quaternion.clone().invert())
          h.model.rotateY(Math.atan2(local.x, local.z))
        }
      }
      h.model.visible = h.shown
      const dist = h.at.distanceTo(me)
      if (h.shown && dist < nd) {
        nd = dist
        nearest = h.g.id
      }
    }
    if (this.wildTick <= 0) this.wildTick = 0.25
    // the water the player looks at, within a cast
    const eye = this.fly.camera.position
    const look = w.look()
    const water = fish ? this.waterHit(o, eye, look, 14) : null
    const ground = this.brushHit ? this.brushHit.distanceTo(eye) : Infinity
    const facing = water && water.distanceTo(eye) < ground ? water : null
    const changed = nearest !== this.nearGrazer || !!facing !== !!this.facingWater
    this.nearGrazer = nearest
    this.facingWater = facing
    if (changed) this.updateHint()
    const ev = this.fishing.step(dt)
    if (ev === 'bite') this.flashHint('A bite! Press N to strike')
    if (ev === 'escaped') {
      this.float.visible = false
      this.flashHint('It got away')
    }
    if (this.fishing.state === 'bite') this.float.position.addScaledVector(this.float.up, Math.sin(t * 30) * 0.02)
    if (!this.input.locked) return
    if (this.input.pressed('KeyV') && nearest && herd) {
      const h = this.herd.find((x) => x.g.id === nearest)!
      this.taken[nearest] = Date.now()
      this.opts.onShipIntent?.({ kind: 'forage', what: 'hunt', animal: nearest, x: round2(w.pos.x), y: round2(w.pos.y), z: round2(w.pos.z) })
      h.model.visible = false
      this.flashHint(`You bring the ${herd.title} down: ${counted(herd.food, 'ration')}`)
    }
    if (fish && this.input.pressed('KeyN')) this.fish(fish, facing)
  }

  // N: cast toward the water, strike on a bite, or reel in
  private fish(fish: { title: string; food: number }, at: THREE.Vector3 | null): void {
    const w = this.walker as Walker
    if (this.fishing.state === 'idle') {
      if (!at) return this.flashHint('Look at the water within 14 m to cast')
      this.fishing.cast()
      const up = this.planetUp(at)
      this.float.position.copy(at)
      this.float.up.copy(up)
      this.float.visible = true
      this.flashHint('The float settles on the water. Wait for a bite…')
      return
    }
    const ev = this.fishing.strike()
    this.float.visible = false
    if (ev === 'caught') {
      this.opts.onShipIntent?.({ kind: 'forage', what: 'fish', x: round2(w.pos.x), y: round2(w.pos.y), z: round2(w.pos.z) })
      this.flashHint(`${sentence(aName(fish.title))}! ${sentence(counted(fish.food, 'ration'))}`)
    } else this.flashHint('Too soon: the line comes up empty')
  }

  // Where a ray meets the sea's surface from above, within a distance
  private waterHit(planet: Globe, o: THREE.Vector3, d: { x: number; y: number; z: number }, max: number): THREE.Vector3 | null {
    if (planet.sea === null) return null
    const ox = o.x - planet.x
    const oy = o.y - planet.y
    const oz = o.z - planet.z
    const b = ox * d.x + oy * d.y + oz * d.z
    const c = ox * ox + oy * oy + oz * oz - planet.sea * planet.sea
    if (c < 0) return null // under the water
    const disc = b * b - c
    if (disc < 0) return null
    const t = -b - Math.sqrt(disc)
    if (t < 0 || t > max) return null
    return new THREE.Vector3(o.x + d.x * t, o.y + d.y * t, o.z + d.z * t)
  }

  private onCanvasClick = () => {
    this.renderer.canvas.focus()
    if (!this.input.locked) this.input.lock()
  }

  private onLockChange = () => {
    this.crosshair.style.display = this.input.locked ? 'block' : 'none'
    this.updateHint()
  }

  // V9: what P and H do here
  private farmHint(): string {
    const c = this.nearCrop
    const { crop, herd } = this.land
    if (c && crop) return c.ripe ? `Hold H: harvest the ${crop.title} · ` : `${sentence(crop.title)}: ripe in ${c.left} s · `
    const wild = `${this.nearGrazer ? `V: hunt the ${herd?.title} · ` : ''}${this.fishing.state !== 'idle' ? 'N: strike · ' : this.facingWater ? 'N: cast a line · ' : ''}`
    return wild + (crop && this.walker && this.onPlanet(this.fly.camera.position) ? `P: plant ${crop.title} where you look · ` : '')
  }

  private updateHint(): void {
    if (this.shipLayer.pilotOf) {
      this.hint.textContent = this.input.locked
        ? `W/S forward and back · A/D sideways · Space up · C down · mouse to turn · Q/E roll · ${this.shipLayer.ships().find((s) => s.id === this.shipLayer.pilotOf)?.jump ? 'M: jump · ' : ''}${this.parkHint()}F to leave the seat · Esc: release`
        : 'Click to fly the ship'
      return
    }
    if (this.pod.falling) {
      this.hint.textContent = `Your drop pod is coming down${this.land.outpost ? ' by the outpost' : ''}…`
      return
    }
    if (this.riding) {
      const s = this.shipLayer.ships().find((x) => x.id === this.riding)
      this.hint.textContent = this.input.locked
        ? `Riding as crew${s?.pilot ? '' : ' (nobody flies it yet)'} · R: refine rock · B: leave the ship · Esc: release`
        : 'Click to ride along'
      return
    }
    if (this.mode === 'walk') {
      this.hint.textContent = this.input.locked
        ? `${this.nearGiver ? `T: talk to ${this.contractList?.giver.name ?? 'the quartermaster'} · ` : ''}${this.ghostHint()}${this.seatHint()}${this.nearBed ? 'F: sleep in the bed · ' : ''}${this.forgeHint()}${this.depotHint()}${this.worksHint()}${this.yardHint()}${this.towerHint()}${this.fabHint()}${this.benchHint()}${this.nearWreck ? 'Hold Z: cut scrap from the wreck · ' : ''}${this.swarm.some((x) => x.at && !x.gone) ? 'Q: shoot a drone · ' : ''}${this.making.guard(this.progress?.tools) && this.onMoon() ? 'Y: set your turret down here · ' : ''}${this.making.scanner(this.progress?.tools) ? 'K: scan for ore · ' : ''}${this.nearShipHint()}${this.farmHint()}${this.land.body && (this.carried?.food ?? 0) >= 1 && hungry(this.needs) ? 'E: eat · ' : ''}Hold left: ${this.dig().name} · Right: fill · Wheel: brush ${this.brushRadius.toFixed(2)} m · WASD walk · Space jump · Shift run · X thrust pack${this.walker?.thrustPack ? ' (on: Space up, C down)' : ''} · G fly · Esc: release`
        : 'Click to walk · G to fly the camera instead'
      return
    }
    this.hint.textContent = this.input.locked
      ? `Left: dig · Right: fill · Wheel: brush ${this.brushRadius.toFixed(2)} m · WASD, Space, C, Shift · Esc: release`
      : 'Click to fly · WASD to move · mouse to look · G to walk'
  }

  // --- Walking (V2) ---

  private terrain(): WalkerTerrain {
    const w = this.world
    // V13: buildings' blocks are solid to the walker as the ground is
    const ships = this.shipLayer
    return { density: (x, y, z) => Math.min(w.densityAt(x, y, z), ships.densityAt({ x, y, z })), gravity: (x, y, z, out) => w.generator.gravity(x, y, z, out) }
  }

  get viewMode(): ViewMode {
    return this.mode
  }

  // Flying the camera, or walking: walking drops the character on the
  // ground below the camera (or onto the moon's north pole)
  setMode(m: ViewMode): void {
    if (m === this.mode) return
    if (m === 'walk') {
      const t = this.terrain()
      const p = this.fly.position
      const R = this.world.generator.params.radius
      const at = surfaceBelow(t, { x: p.x, y: p.y, z: p.z }) ?? surfaceBelow(t, { x: 0, y: R * 1.5, z: 0 }) ?? { x: 0, y: R + 2, z: 0 }
      this.walker = new Walker(t, at)
      this.placed = false
      this.brushRadius = Math.min(this.brushRadius, digLimits(this.making, this.progress?.tools).maxBrush)
      // Face the way the camera faced, along the ground
      const f = this.fly.forward()
      const u = this.walker.up
      const along = f.clone().addScaledVector(new THREE.Vector3(u.x, u.y, u.z), -f.dot(new THREE.Vector3(u.x, u.y, u.z)))
      if (along.lengthSq() > 1e-6) {
        along.normalize()
        this.walker.forward = { x: along.x, y: along.y, z: along.z }
      }
      this.fly.camera.near = 0.05
    } else if (this.walker) {
      const e = this.walker.eye()
      const l = this.walker.look()
      this.fly.lookFrom(new THREE.Vector3(e.x, e.y, e.z), new THREE.Vector3(e.x + l.x, e.y + l.y, e.z + l.z))
      this.fly.camera.up.set(0, 1, 0)
      this.fly.camera.near = 0.1
      this.walker = null
    }
    this.fly.camera.updateProjectionMatrix()
    this.mode = m
    if (m === 'walk') this.arrive()
    this.updateHint()
    this.drawPack()
    this.opts.onModeChange?.(m)
  }

  // What the player carries, from the server
  setCarried(c: Carried | null): void {
    this.carried = c
    this.drawPack()
  }

  // Where the walker stands, for tests and tools
  walkerState(): { x: number; y: number; z: number; grounded: boolean; thrustPack: boolean; up: { x: number; y: number; z: number } } | null {
    const w = this.walker
    return w ? { ...w.pos, grounded: w.grounded, thrustPack: w.thrustPack, up: { ...w.up } } : null
  }

  private drawPack(): void {
    const c = this.carried
    const w = this.walker
    const aboard = this.shipLayer.pilotOf ?? this.riding
    const flying = aboard ? (this.shipLayer.ships().find((s) => s.id === aboard) ?? null) : null
    const ship = this.shipLine(flying ?? this.nearShip)
    if (this.mode !== 'walk' && !c && !ship) {
      this.pack.style.display = 'none'
      return
    }
    const lines: string[] = []
    if (ship) lines.push(ship)
    if (c) {
      lines.push(`Pack ${this.making.used(c).toFixed(2)} / ${c.capacity.toFixed(1)} m³ · ${[...this.making.holdings((id) => this.making.held(c, id)), ...Object.entries(c.blocks ?? {}).filter(([, v]) => v > 0).map(([k, v]) => `finished ${k} ${v}`), ...((c.food ?? 0) > 0 ? [`food ${c.food}`] : [])].join(' · ')}`)
    }
    if (w && !this.riding && !this.pod.falling) {
      const g = Math.hypot(w.gravity.x, w.gravity.y, w.gravity.z)
      lines.push(`Pull ${g.toFixed(2)} m/s² · ${Math.hypot(w.vel.x, w.vel.y, w.vel.z).toFixed(1)} m/s · thrust pack ${w.thrustPack ? 'on' : 'off'}${w.grounded ? '' : ' · in the air'}`)
    }
    this.pack.textContent = lines.join('\n')
    this.pack.style.display = lines.length ? 'block' : 'none'
  }

  private stepWalker(dt: number): void {
    const w = this.walker as Walker
    const input = this.input
    if (input.locked) {
      const { dx, dy } = input.takeMouse()
      w.turn(dx * 0.0022, -dy * 0.0022)
    }
    if (input.pressed('KeyX')) {
      w.thrustPack = !w.thrustPack
      this.updateHint()
    }
    const k = (code: string) => (input.isDown(code) ? 1 : 0)
    w.step(dt, {
      forward: k('KeyW') - k('KeyS'),
      right: k('KeyD') - k('KeyA'),
      up: k('Space') - (w.thrustPack ? k('KeyC') + k('ControlLeft') : 0),
      sprint: input.isDown('ShiftLeft') || input.isDown('ShiftRight'),
    })
    // The camera at the eyes, its up the walker's
    const e = w.eye()
    const l = w.look()
    const cam = this.fly.camera
    cam.position.set(e.x, e.y, e.z)
    cam.up.set(w.up.x, w.up.y, w.up.z)
    cam.lookAt(e.x + l.x, e.y + l.y, e.z + l.z)
    this.fly.position.copy(cam.position)
    this.packTick -= dt
    if (this.packTick <= 0) {
      this.packTick = 0.2
      this.drawPack()
    }
    this.saveTick -= dt
    if (this.saveTick <= 0) {
      this.saveTick = 15
      this.saveStand()
    }
  }
  private packTick = 0

  private step(dt: number): void {
    this.frameDt = dt
    const input = this.input
    this.stepNeeds(dt)
    if (this.shipLayer.pilotOf && this.shipLayer.body) {
      this.stepPilot(dt)
      this.stepPad(dt)
      this.stepClamp()
      input.endStep()
      return
    }
    if (this.riding) {
      this.stepRider(dt)
      input.endStep()
      return
    }
    if (this.pod.falling) {
      this.stepLanding(dt)
      input.endStep()
      return
    }
    if (input.pressed('KeyG') && input.locked) this.setMode(this.mode === 'fly' ? 'walk' : 'fly')
    if (input.pressed('KeyJ') && input.locked) {
      this.journal.shown = !this.journal.shown
      this.drawJournal()
    }
    if (this.mode === 'walk' && this.walker) this.stepWalker(dt)
    if (this.mode === 'walk' && this.walker) this.stepFarming()
    if (this.mode === 'walk' && this.walker) this.stepWild(dt)
    if (this.mode === 'walk' && this.walker && input.locked && input.pressed('KeyE')) this.eatRation()
    else this.fly.step(dt, input)
    this.stepShipsOnFoot()
    this.stepWrecks()
    this.stepSurge(dt)
    this.stepScan(dt)
    const wheel = input.takeWheel()
    if (wheel !== 0) {
      this.brushRadius = Math.max(MIN_BRUSH, Math.min(this.maxBrush(), this.brushRadius * (wheel < 0 ? 1.15 : 1 / 1.15)))
      this.updateHint()
    }
    // Aim the brush along the view
    if (input.locked) {
      const from = this.walker ? this.fly.camera.position : this.fly.position
      const dir = this.walker ? (({ x, y, z }) => new THREE.Vector3(x, y, z))(this.walker.look()) : this.fly.forward()
      const hit = this.world.raycast(from, dir, this.walker ? HAND_REACH : REACH)
      this.brushHit = hit ? hit.point.clone() : null
      // An outline block nearer than the ground is placed rather than dug
      if (this.ghostHit && (!hit || this.ghostHit.distance < hit.distance)) {
        this.brushHit = null
        if (input.clicked(0)) this.placeGhost()
        input.endStep()
        return
      }
      const digging = input.isButtonDown(0)
      const filling = input.isButtonDown(2)
      this.brushKind = filling && !digging ? 'fill' : digging ? 'dig' : this.brushKind
      if (digging && !filling && this.brushHit && this.mode === 'walk') {
        this.workGround(dt, this.brushHit)
      } else if ((digging || filling) && this.brushHit) {
        this.endWork()
        this.repeat -= dt
        if (input.clicked(0) || input.clicked(2) || this.repeat <= 0) {
          this.repeat = this.mode === 'walk' ? this.dig().repeat : 0.18
          this.sendEdit(filling && !digging ? 'fill' : 'dig', this.brushHit)
        }
      } else {
        this.repeat = 0
        this.endWork()
      }
    } else {
      this.brushHit = null
      this.endWork()
    }
    this.stepChips(dt)
    input.endStep()
  }

  // A vein's colour in the ground, by its material
  private tintOf(id: string) {
    return this.making.veins.find((v) => v.id === id)?.tint
  }

  // On foot, the dig button held on a spot works it with the tool in hand:
  // harder ground takes longer; when the bite has had its work, it comes away
  private workGround(dt: number, at: THREE.Vector3): void {
    const { centre, radius } = this.editCentre('dig', at)
    const key = `${spotKey(centre, Math.max(0.3, radius * 0.45))}@${radius}`
    if (this.miningSpot?.key !== key) {
      const has = this.world.contentsOf(centre.x, centre.y, centre.z, radius)
      this.miningSpot = { key, has, centre, radius }
    }
    const spot = this.miningSpot
    const { work, main } = workFor(spot.has)
    const tools = this.progress?.tools
    const done = this.mining.step(dt, key, work, toolPower(this.making, tools))
    if (main) {
      const left = (1 - this.mining.fraction) * secondsFor(this.making, spot.has, tools)
      const tint = this.tintOf(main)
      const color = tint ? `rgb(${tint.map((c) => Math.round(Math.min(1, c * 1.2) * 255)).join(',')})` : main === 'ore' ? '#5fd3ff' : main === 'rock' ? '#c9b48a' : '#e8e2d6'
      this.workRing.style.display = 'block'
      this.workRing.style.background = `conic-gradient(${color} ${Math.round(this.mining.fraction * 360)}deg, rgba(255,255,255,0.18) 0)`
      this.workLabel.style.display = 'block'
      this.workLabel.textContent = `${this.dig().name} · ${main} · ${left.toFixed(1)} s`
      this.chipTick -= dt
      if (this.chipTick <= 0) {
        this.chipTick = 0.12
        this.chip(at, color)
      }
    } else this.hideWork()
    if (done) {
      this.sendEditAt('dig', spot.centre, spot.radius, spot.has)
      this.miningSpot = null
    }
  }

  // A key held on one target for a while: the ring fills, and it is done
  // once; letting go or turning to another target starts over
  private holdKey(code: string, target: string, seconds: number, label: string, color: string): boolean {
    const key = `${code}:${target}`
    if (!this.input.isDown(code)) {
      if (this.actionHold.key.startsWith(code + ':')) {
        this.actionHold.release()
        this.hideWork()
      }
      return false
    }
    const done = this.actionHold.step(this.frameDt, key, seconds, 1)
    this.workRing.style.display = done ? 'none' : 'block'
    this.workRing.style.background = `conic-gradient(${color} ${Math.round(this.actionHold.fraction * 360)}deg, rgba(255,255,255,0.18) 0)`
    this.workLabel.style.display = done ? 'none' : 'block'
    this.workLabel.textContent = `${label} · ${((1 - this.actionHold.fraction) * seconds).toFixed(1)} s`
    if (done) this.actionHold.release()
    return done
  }

  // How long a wreck's plate takes to cut free with the tool in hand
  private salvageSeconds(): number {
    return (this.land.wrecks?.work ?? 0) / toolPower(this.making, this.progress?.tools)
  }

  private endWork(): void {
    if (!this.mining.key && !this.miningSpot) return
    this.mining.release()
    this.miningSpot = null
    this.hideWork()
  }

  private hideWork(): void {
    this.workRing.style.display = 'none'
    this.workLabel.style.display = 'none'
  }

  // A chip of ground flying off the tool
  private chip(at: THREE.Vector3, color: string): void {
    if (this.chipList.length > 40) return
    const mesh = new THREE.Mesh(CHIP_GEOMETRY, new THREE.MeshBasicNodeMaterial({ color }))
    mesh.position.copy(at)
    const up = at.clone().normalize()
    const v = new THREE.Vector3(Math.random() - 0.5, Math.random() - 0.5, Math.random() - 0.5).multiplyScalar(2.5).addScaledVector(up, 2.5)
    this.chips.add(mesh)
    this.chipList.push({ mesh, v, life: 0.6 })
  }

  private stepChips(dt: number): void {
    if (!this.chipList.length) return
    for (const c of this.chipList) {
      c.life -= dt
      c.v.addScaledVector(c.mesh.position.clone().normalize(), -4 * dt)
      c.mesh.position.addScaledVector(c.v, dt)
    }
    for (const c of this.chipList.filter((x) => x.life <= 0)) {
      this.chips.remove(c.mesh)
      ;(c.mesh.material as THREE.Material).dispose()
    }
    this.chipList = this.chipList.filter((x) => x.life > 0)
  }

  // Where a hold or click at a surface point acts, and how wide
  private editCentre(kind: EditKind, at: THREE.Vector3): { centre: THREE.Vector3; radius: number } {
    const g = this.world.generator.gravity(at.x, at.y, at.z, { x: 0, y: 0, z: 0 })
    const n = new THREE.Vector3(-g.x, -g.y, -g.z).normalize()
    const centre = kind === 'dig' ? at.clone().addScaledVector(n, this.brushRadius * 0.35) : at.clone().addScaledVector(n, -this.brushRadius * 0.2)
    return { centre, radius: Number(this.brushRadius.toFixed(2)) }
  }

  // --- Ships (V3) ---

  private nearSeat: string | null = null
  private nearBed: string | null = null
  private nearBench: string | null = null
  private nearForge: string | null = null
  private nearFab: string | null = null
  private fabShown = ''
  private forgeShown = ''

  // What a ship within reach offers: its hold and its refinery (V4)
  private nearShip: ShipState | null = null
  private nearShipHint(): string {
    const s = this.nearShip
    if (!s) return ''
    return `${this.shipLayer.does(s, 'hold') ? 'L: load your pack into the hold · ' : ''}${this.shipLayer.does(s, 'refine') ? 'R: refine rock · ' : ''}${this.canBoard(s) ? 'B: board as crew · ' : ''}${this.canFitKit(s) ? `O: fit ${aName(this.making.fitting(this.carried, 'thrust')!.title)} · ` : ''}${this.canFitDrive(s) ? `M: fit the ${this.making.fitting(this.carried, 'jump')!.title} · ` : ''}`
  }

  // V24: something in the pack that adds thrust, and a ship with room for it
  private canFitKit(s: ShipState): boolean {
    const fits = this.making.fitting(this.carried, 'thrust')?.fits
    return !!fits && !this.shipLayer.design(s.design)?.static && (s.boost ?? 0) < (fits.most ?? 0) - 1e-6
  }

  // V27: something in the pack to jump with, and a powered ship without one
  private canFitDrive(s: ShipState): boolean {
    const d = this.shipLayer.design(s.design)
    return !!this.making.fitting(this.carried, 'jump') && !!d && !d.static && this.blockDoes(d, 'store') && !s.jump
  }

  private blockDoes(d: ShipDesign, ...what: (string | undefined)[]): boolean {
    return d.blocks.some((b) => what.includes(this.shipLayer.blocks()[b.type]?.does ?? 'nothing'))
  }

  // V24: a ship's thrust: the pilot's skill and its ion thruster kits
  private thrustOf(id: string): number {
    return thrustFor(this.progress?.levels) * (1 + (this.shipLayer.ships().find((s) => s.id === id)?.boost ?? 0))
  }

  // A line about a ship: its charge, hold and power
  private shipLine(s: ShipState | null): string | null {
    if (!s) return null
    const d = this.shipLayer.design(s.design)
    if (!d) return null
    const holds = this.shipLayer.count(s, 'hold')
    const body = this.shipLayer.pilotOf === s.id ? this.shipLayer.body : null
    const parts = [d.title]
    if (this.blockDoes(d, 'store', 'power')) {
      const charge = body ? body.charge : (s.charge ?? 0)
      parts.push(`charge ${Math.round(charge * 100)}%${body && body.power < 0.999 ? ` · power ${Math.round(body.power * 100)}%` : ''}`)
    }
    const more = this.making.fitters('thrust').map((m) => this.making.several(m.id)).join(' or ')
    // V26: a full hold weighs; say when the thrusters cannot lift it here
    if (body) {
      const g = this.terrain().gravity(body.x, body.y, body.z, { x: 0, y: 0, z: 0 })
      const pull = Math.hypot(g.x, g.y, g.z)
      if (pull > 0.05 && !body.canLift(pull)) parts.push(holds ? `too heavy to climb here: unload some of the hold${more ? `, or fit ${more}` : ''}` : 'its thrusters cannot climb against this pull')
    }
    if (holds) {
      const lift = liftOf(d, s.boost ?? 0)
      parts.push(`hold ${cargoOf(s).toFixed(2)} / ${holds * CARGO_PER_HOLD} m³${lift < 1 ? ` (its thrusters lift ${Math.round(holds * CARGO_PER_HOLD * lift)} m³${more ? `: fit ${more} for more` : ''})` : ''} · ${this.making.holdings((id) => s.cargo?.[id] ?? 0).join(' · ')}`)
    }
    return parts.join(' · ')
  }

  // --- Wrecks (V15) ---

  // The blocks salvaged from the moon's wrecks, as game.wrecks keeps them
  setWrecks(w: { salvaged: Record<string, boolean> } | null): void {
    this.salvaged = { ...(w?.salvaged ?? {}) }
    this.showSalvaged()
  }

  private showSalvaged(): void {
    for (const w of this.wrecks) w.meshes.forEach((m, i) => (m.visible = !this.salvaged[salvageKey(w.id, i)]))
  }

  // Lays the wrecks on the moon once the game is known
  private buildWrecks(): void {
    const wrecks = this.land.wrecks
    const d = wrecks && this.shipLayer.design(wrecks.design)
    if (!d || this.wrecks.length) return
    const manuals = new Set(wrecks.finds?.filter((f) => f.manual).map((f) => f.block))
    const g = this.world.generator.params
    const t = this.terrain()
    const rust = [0x6b4a3a, 0x5a4034, 0x7a5a44].map((color) => new THREE.MeshStandardNodeMaterial({ color, roughness: 1, metalness: 0.2 }))
    const box = new THREE.BoxGeometry(d.blockSize * 0.96, d.blockSize * 0.96, d.blockSize * 0.96)
    // V18: a block holding a manual shows a faint light through its seams
    const lit = new THREE.MeshStandardNodeMaterial({ color: 0x6b4a3a, emissive: 0x3a5a2a, roughness: 1, metalness: 0.2 })
    for (const site of wreckSites(g.seed, wrecks)) {
      const top = { x: site.dir.x * (g.radius + g.amplitude + 15), y: site.dir.y * (g.radius + g.amplitude + 15), z: site.dir.z * (g.radius + g.amplitude + 15) }
      const ground = surfaceBelow(t, top, 80)
      if (!ground) continue
      const up = new THREE.Vector3(site.dir.x, site.dir.y, site.dir.z)
      const group = new THREE.Group()
      group.name = `wreck:${site.id}`
      group.quaternion
        .setFromUnitVectors(new THREE.Vector3(0, 1, 0), up)
        .multiply(new THREE.Quaternion().setFromAxisAngle(new THREE.Vector3(0, 1, 0), site.spin))
        .multiply(new THREE.Quaternion().setFromAxisAngle(new THREE.Vector3(1, 0, 0), site.tilt))
      group.position.set(ground.x, ground.y, ground.z).addScaledVector(up, 0.4)
      const meshes = d.blocks.map((b, i) => {
        const m = new THREE.Mesh(box, manuals.has(i) ? lit : rust[(i * 7) % 3])
        const j = ((i * 37) % 11) / 11 - 0.5
        m.position.set(b.at[0] * d.blockSize + j * 0.12, b.at[1] * d.blockSize - Math.abs(j) * 0.2, b.at[2] * d.blockSize + j * 0.08)
        m.rotation.set(j * 0.3, j * 0.5, -j * 0.2)
        group.add(m)
        return m
      })
      this.wreckGroup.add(group)
      group.updateMatrixWorld(true)
      const centres = meshes.map((m) => {
        const c = m.getWorldPosition(new THREE.Vector3())
        return { x: c.x, y: c.y, z: c.z }
      })
      this.wrecks.push({ id: site.id, meshes, centres })
    }
    this.showSalvaged()
  }

  // On foot by a wreck: Z tears off the nearest block still there
  private stepWrecks(): void {
    this.buildWrecks()
    const w = this.walker
    const near = this.mode === 'walk' && w ? nearestSalvage(this.wrecks.map((x) => ({ id: x.id, blocks: x.centres })), this.salvaged, w.pos) : null
    if (near?.wreck !== this.nearWreck?.wreck || near?.index !== this.nearWreck?.index) {
      this.nearWreck = near ? { wreck: near.wreck, index: near.index } : null
      this.updateHint()
    }
    if (near && w && this.input.locked && this.holdKey('KeyZ', `wreck:${near.wreck}.${near.index}`, this.salvageSeconds(), 'cutting a plate free', '#c98a5a')) this.salvage(near.wreck, near.index)
  }

  salvage(wreck: string, index: number): void {
    const wrecks = this.land.wrecks
    if (!wrecks) return
    const c = this.carried
    const find = wrecks.finds?.find((f) => f.block === index)
    if (this.making.used(c) + this.making.roomOf(wrecks.gives) + this.making.roomOf(find?.gives ?? {}) > (c?.capacity ?? 4)) {
      this.flashHint('Your pack is full: load it into a ship\'s hold')
      return
    }
    const p = this.walker?.pos ?? { x: 0, y: 0, z: 0 }
    this.salvaged = { ...this.salvaged, [salvageKey(wreck, index)]: true }
    this.showSalvaged()
    if (c) this.carried = this.making.changed(this.making.changed(c, wrecks.gives), find?.gives ?? {})
    this.drawPack()
    this.opts.onShipIntent?.({ kind: 'salvage', wreck, index, x: round2(p.x), y: round2(p.y), z: round2(p.z) })
    // V18: the manual a block holds; V27: or a part
    if (find?.manual && this.progress) this.progress = { ...this.progress, manuals: { ...this.progress.manuals, [find.manual]: true } }
    this.flashHint(find?.says ?? `You wrench a plate off the wreck: ${listed(this.making.each(wrecks.gives))}`)
    if (find?.manual) this.updateHint()
  }

  // --- The ore scanner (V21) ---

  // K with a scanner sends a pulse; its marks fade after SCAN_SHOW s
  private stepScan(dt: number): void {
    this.scanCool = Math.max(0, this.scanCool - dt)
    if (this.scanLeft > 0) {
      this.scanLeft -= dt
      const k = Math.max(0, this.scanLeft / SCAN_SHOW)
      for (const m of this.scanGroup.children) {
        m.rotation.y += dt * 1.5
        const mat = (m as THREE.Mesh).material as THREE.MeshBasicNodeMaterial
        mat.opacity = 0.35 + 0.6 * k
      }
      if (this.scanLeft <= 0) this.clearScan()
    }
    const w = this.walker
    const scans = this.making.scanner(this.progress?.tools)?.scans
    if (!w || this.mode !== 'walk' || !scans || !this.input.locked || !this.input.pressed('KeyK')) return
    if (this.scanCool > 0) return this.flashHint(`The scanner is still charging: ${Math.ceil(this.scanCool)} s`)
    this.pulseScan(w.pos, scans.range)
  }

  private pulseScan(at: { x: number; y: number; z: number }, range: number): void {
    this.scanCool = SCAN_COOLDOWN
    const found = scan((x, y, z) => {
      const [d, m] = this.world.sampleAt(x, y, z)
      return d < 0 ? (m === MATERIAL_ORE ? 'ore' : (this.world.generator.vein(m)?.id ?? null)) : null
    }, at, range)
    this.clearScan()
    for (const p of found) {
      const size = 0.5 + Math.min(1.5, p.cells * 0.12)
      const tint = this.tintOf(p.kind)
      const color = tint ? new THREE.Color(Math.min(1, tint[0] * 1.3), Math.min(1, tint[1] * 1.3), Math.min(1, tint[2] * 1.3)) : new THREE.Color(0x4fd6ff)
      const mat = new THREE.MeshBasicNodeMaterial({ color, transparent: true, opacity: 0.95, depthTest: false, wireframe: true })
      const m = new THREE.Mesh(new THREE.OctahedronGeometry(size, 0), mat)
      m.renderOrder = 10
      m.position.set(p.x, p.y, p.z)
      this.scanGroup.add(m)
    }
    this.scanLeft = found.length ? SCAN_SHOW : 0
    this.flashHint(scanLine(found, range, (kind) => this.making.several(kind)))
  }

  private clearScan(): void {
    for (const m of [...this.scanGroup.children]) {
      const mesh = m as THREE.Mesh
      mesh.geometry.dispose()
      ;(mesh.material as THREE.Material).dispose()
      this.scanGroup.remove(m)
    }
  }

  // --- Swarm surges (V16) ---

  // Each frame: the countdown on the moon, and while a surge is on its
  // drones coming down at the player in the open; Q shoots
  private stepSurge(dt: number): void {
    const w = this.walker
    const onMoon = this.onMoon()
    if (onMoon && w && this.making.guard(this.progress?.tools) && this.input.locked && this.input.pressed('KeyY')) this.placeTurret()
    const surge = this.land.surge
    if (!surge) return
    const st = surgeAt(Date.now() + this.surgeOffset, surge)
    this.surgeTick -= dt
    if (this.surgeTick <= 0) {
      this.surgeTick = 0.5
      this.drawSurgeHud(surge, onMoon, st.active, st.startsIn)
    }
    if (!st.active || !onMoon || !w) {
      if (this.swarm.length && !st.active) this.endSurge()
      return
    }
    if (st.index !== this.surgeIndex) this.beginSurge(st.index, surge)
    const me = new THREE.Vector3(w.pos.x, w.pos.y, w.pos.z)
    const up = me.clone().normalize()
    const eye = this.fly.camera.position
    let changed = false
    for (const x of this.swarm) {
      if (x.gone) continue
      if (!x.at) {
        if (st.into < x.d.wakes) continue
        // it wakes: high in the sky on its side, 30 m off
        const side = new THREE.Vector3(Math.cos(x.d.azimuth), 0, Math.sin(x.d.azimuth)).projectOnPlane(up).normalize()
        x.at = me.clone().addScaledVector(up, 30).addScaledVector(side, 30)
        x.mesh.visible = true
        changed = true
        this.flashHint('A drone wakes in the black and drops toward you. Q: shoot it down')
      }
      const to = eye.clone().sub(x.at)
      const d = to.length()
      if (d < 1.4) {
        x.gone = true
        x.mesh.visible = false
        changed = true
        this.needs = { ...this.needs, health: Math.max(0, this.needs.health - surge.hit) }
        this.flashHint(`A drone slams into you: health -${surge.hit}`)
        continue
      }
      x.at.addScaledVector(to, Math.min(1, (x.d.speed * dt) / d))
      x.mesh.position.copy(x.at)
      x.mesh.rotation.y += dt * 3
    }
    if (this.stepTurrets(dt)) changed = true
    if (changed) this.updateHint()
    if (this.input.locked && this.input.pressed('KeyQ')) this.shoot()
  }

  private onMoon(): boolean {
    const w = this.walker
    return this.mode === 'walk' && !!w && Math.hypot(w.pos.x, w.pos.y, w.pos.z) < this.world.generator.params.radius + 60
  }

  // --- Sentry turrets (V17) ---

  // The players' turrets, as game.surges keeps them
  setTurrets(t: Record<string, { x: number; y: number; z: number }> | null | undefined): void {
    const next = t ?? {}
    for (const id of Object.keys(this.turrets)) if (!next[id]) {
      this.turretGroup.remove(this.turrets[id].mesh)
      delete this.turrets[id]
    }
    for (const [id, p] of Object.entries(next)) this.showTurret(id, new THREE.Vector3(p.x, p.y, p.z))
  }

  private showTurret(id: string, at: THREE.Vector3): void {
    const old = this.turrets[id]
    if (old) {
      if (old.at.distanceTo(at) < 0.01) return
      this.turretGroup.remove(old.mesh)
    }
    const up = at.clone().normalize()
    const g = new THREE.Group()
    g.name = `turret:${id}`
    const metal = new THREE.MeshStandardNodeMaterial({ color: id === this.myUserId ? 0x5f7f9a : 0x7a7f86, roughness: 0.5, metalness: 0.6 })
    const base = new THREE.Mesh(new THREE.CylinderGeometry(0.55, 0.7, 0.6, 10), metal)
    base.position.y = 0.3
    const head = new THREE.Group()
    head.position.y = 0.95
    const dome = new THREE.Mesh(new THREE.SphereGeometry(0.4, 12, 8), metal)
    const barrel = new THREE.Mesh(new THREE.CylinderGeometry(0.08, 0.08, 1.1, 8), new THREE.MeshStandardNodeMaterial({ color: 0x2a2f36, roughness: 0.4 }))
    barrel.rotation.x = Math.PI / 2
    barrel.position.z = 0.55
    const eye = new THREE.Mesh(new THREE.SphereGeometry(0.09, 8, 6), new THREE.MeshStandardNodeMaterial({ color: 0x103040, emissive: 0x4fd6ff }))
    eye.position.set(0, 0.18, 0.32)
    head.add(dome, barrel, eye)
    g.add(base, head)
    g.position.copy(at)
    g.quaternion.setFromUnitVectors(new THREE.Vector3(0, 1, 0), up)
    this.turretGroup.add(g)
    this.turrets[id] = { at, mesh: g, head, reload: old?.reload ?? 0 }
  }

  // Y on the moon: your turret stands where you are (moved if it stood elsewhere)
  placeTurret(): void {
    const w = this.walker
    if (!w) return
    const at = new THREE.Vector3(w.pos.x, w.pos.y, w.pos.z)
    const up = at.clone().normalize()
    const look = w.look()
    const fwd = new THREE.Vector3(look.x, look.y, look.z).projectOnPlane(up)
    if (fwd.lengthSq() > 1e-6) at.addScaledVector(fwd.normalize(), 3)
    this.showTurret(this.myUserId || 'me', at)
    this.opts.onShipIntent?.({ kind: 'placeTurret', x: round2(at.x), y: round2(at.y), z: round2(at.z) })
    this.flashHint(`Your sentry turret unfolds and starts to scan: it shoots drones within ${this.land.turret?.range} m`)
  }

  // While a surge is on, each turret turns to the nearest drone in reach
  // and fires as often as the game says; a drone it downs is yours
  private stepTurrets(dt: number): boolean {
    const guard = this.land.turret
    if (!guard) return false
    let changed = false
    for (const t of Object.values(this.turrets)) {
      t.reload = Math.max(0, t.reload - dt)
      const pick = turretPick(t.at, guard, this.swarm.map((x) => ({ id: x.d.id, at: x.at, gone: x.gone })))
      const x = pick === null ? null : this.swarm.find((s) => s.d.id === pick)
      if (!x?.at) continue
      t.head.lookAt(x.at)
      if (t.reload > 0) continue
      t.reload = guard.every
      const from = t.head.getWorldPosition(new THREE.Vector3())
      const bolt = new THREE.Line(new THREE.BufferGeometry().setFromPoints([from, x.at.clone()]), new THREE.LineBasicNodeMaterial({ color: 0xffd36b }))
      this.surgeGroup.add(bolt)
      setTimeout(() => this.surgeGroup.remove(bolt), 140)
      this.downed(x, 'Your turret barks: a drone tumbles out of the sky, and its scrap is yours')
      changed = true
    }
    return changed
  }

  private beginSurge(index: number, surge: Surge): void {
    this.endSurge()
    this.surgeIndex = index
    const geo = new THREE.OctahedronGeometry(0.55)
    const mat = new THREE.MeshStandardNodeMaterial({ color: 0x8a1c1c, emissive: 0xff3b2f, roughness: 0.4 })
    this.swarm = dronesOf(index, surge).map((d) => {
      const mesh = new THREE.Mesh(geo, mat)
      mesh.visible = false
      this.surgeGroup.add(mesh)
      return { d, mesh, at: null, gone: false }
    })
  }

  private endSurge(): void {
    for (const x of this.swarm) this.surgeGroup.remove(x.mesh)
    this.swarm = []
    this.updateHint()
  }

  // Q: a bolt along the look; the nearest drone close to its line falls
  shoot(): boolean {
    const w = this.walker
    if (!w) return false
    const eye = this.fly.camera.position
    const look = w.look()
    let best: { x: { d: Drone; mesh: THREE.Mesh; at: THREE.Vector3 | null; gone: boolean }; along: number } | null = null
    for (const x of this.swarm) {
      if (!x.at || x.gone) continue
      const along = shotHits(eye, look, x.at)
      if (along !== null && (!best || along < best.along)) best = { x, along }
    }
    const end = new THREE.Vector3(eye.x, eye.y, eye.z).addScaledVector(new THREE.Vector3(look.x, look.y, look.z), best?.along ?? 30)
    const bolt = new THREE.Line(new THREE.BufferGeometry().setFromPoints([new THREE.Vector3(eye.x, eye.y - 0.3, eye.z), end]), new THREE.LineBasicNodeMaterial({ color: 0x9fe8ff }))
    this.surgeGroup.add(bolt)
    setTimeout(() => this.surgeGroup.remove(bolt), 120)
    if (!best) return false
    this.downed(best.x, `Down it goes in a spray of sparks: ${listed(this.making.each(this.land.surge?.gives ?? {}))}`)
    return true
  }

  private downed(x: { d: Drone; mesh: THREE.Mesh; gone: boolean }, line: string): void {
    x.gone = true
    x.mesh.visible = false
    const c = this.carried
    const gives = this.land.surge?.gives ?? {}
    if (c && this.making.used(c) + this.making.roomOf(gives) <= c.capacity) this.carried = this.making.changed(c, gives)
    this.drawPack()
    this.opts.onShipIntent?.({ kind: 'downDrone', surge: this.surgeIndex, drone: x.d.id })
    this.flashHint(line)
  }

  private drawSurgeHud(surge: Surge, onMoon: boolean, active: boolean, startsIn: number): void {
    if (!this.surgeHud) {
      this.surgeHud = document.createElement('div')
      this.surgeHud.dataset.surge = ''
      this.surgeHud.style.cssText =
        'position:absolute;top:10px;left:50%;transform:translateX(-50%);padding:3px 12px;border-radius:12px;z-index:2;font:12px system-ui,sans-serif;pointer-events:none'
      this.container.appendChild(this.surgeHud)
    }
    const el = this.surgeHud
    el.style.display = onMoon ? 'block' : 'none'
    if (!onMoon) return
    const left = this.swarm.filter((x) => !x.gone).length
    el.textContent = active ? `${surge.title.toUpperCase()} · ${left} drone${left === 1 ? '' : 's'} left` : `Next ${surge.title} in ${countdown(startsIn)}`
    el.style.background = active ? 'rgba(160,24,20,0.85)' : 'rgba(0,0,0,0.55)'
    el.style.color = active ? '#fff' : startsIn < 60_000 ? '#ffb74d' : '#ddd'
  }

  // On foot: aim at outline blocks, and F sits in a cockpit within reach
  private stepShipsOnFoot(): void {
    const input = this.input
    let ghost: GhostHit | null = null
    if (input.locked && this.walker) {
      const l = this.walker.look()
      const p = this.fly.camera.position
      ghost = this.shipLayer.pickGhost({ x: p.x, y: p.y, z: p.z }, l, HAND_REACH)
    }
    const seat = this.walker ? this.shipLayer.cockpitNear(this.walker.eye()) : null
    if ((ghost?.index ?? -1) !== (this.ghostHit?.index ?? -1) || ghost?.ship !== this.ghostHit?.ship || seat !== this.nearSeat) {
      this.ghostHit = ghost
      this.nearSeat = seat
      this.shipLayer.aim(ghost)
      this.updateHint()
    }
    if (seat && input.locked && input.pressed('KeyF')) this.sit(seat)
    // V13: F by a cabin's bed sleeps in it
    const bed = this.walker && !seat ? this.shipLayer.useNear('bed', this.walker.pos) : null
    if (bed !== this.nearBed) {
      this.nearBed = bed
      this.updateHint()
    }
    if (bed && input.locked && input.pressed('KeyF')) this.sleepIn(bed)
    // V14: U at a cabin's field bench crafts
    // V20: U at a cabin's forge smelts ore, then takes the iron; nearer than the bench, it wins U
    const forge = this.walker && !seat ? this.shipLayer.useNear('forge', this.walker.pos, 1.7) : null
    const line = forge ? this.forgeHint() : ''
    if (forge !== this.nearForge || line !== this.forgeShown) {
      this.nearForge = forge
      this.forgeShown = line
      this.updateHint()
    }
    if (forge && input.locked && input.pressed('KeyU')) this.forgeAt(forge)
    // V36: U at storage puts the pack in, H takes components out
    const depot = this.walker && !seat && !forge ? this.shipLayer.useNear('store', this.walker.pos) : null
    if (depot !== this.nearDepot) {
      this.nearDepot = depot
      this.updateHint()
    }
    if (depot && input.locked && input.pressed('KeyU')) this.storeAt(depot)
    if (depot && input.locked && input.pressed('KeyH')) this.withdrawAt(depot)
    // V37: U at the block works' assembler makes blocks from nearby storage
    const works = this.walker && !seat && !forge && !depot ? this.shipLayer.useNear('assembler', this.walker.pos) : null
    if (works !== this.nearWorks) {
      this.nearWorks = works
      this.updateHint()
    }
    if (works && input.locked && input.pressed('KeyU')) this.assembleAt(works)
    // V38: U at a shipyard's crane sets its arms to the ship on its bay
    const yard = this.walker && !seat && !forge && !depot && !works ? this.shipLayer.useNear('arms', this.walker.pos, 2.6) : null
    if (yard !== this.nearYard) {
      this.nearYard = yard
      this.updateHint()
    }
    if (yard && input.locked && input.pressed('KeyU')) this.armsAt(yard)
    // V39: U at the spaceport tower's tanks opens the port
    const tower = this.walker && !seat && !forge && !depot && !works && !yard ? this.shipLayer.useNear('tower', this.walker.pos, 2.6) : null
    if (tower !== this.nearTower) {
      this.nearTower = tower
      this.updateHint()
    }
    if (tower && input.locked && input.pressed('KeyU')) this.openPortAt(tower)
    // V23: U at the fabricator, when the forge is not nearer
    const fab = this.walker && !seat && !forge && !depot ? this.shipLayer.useNear('fabricator', this.walker.pos, 1.7) : null
    const fabLine = fab ? this.fabHint() : ''
    if (fab !== this.nearFab || fabLine !== this.fabShown) {
      this.nearFab = fab
      this.fabShown = fabLine
      this.updateHint()
    }
    if (fab && input.locked) this.making.at('fabricator').forEach((r, i) => input.pressed(`Key${FAB_KEYS[i]}`) && this.fabAt(fab, r.id))
    const bench = this.walker && !seat && !forge && !depot && !fab ? this.shipLayer.useNear('bench', this.walker.pos) : null
    if (bench !== this.nearBench) {
      this.nearBench = bench
      this.updateHint()
    }
    if (bench && input.locked && input.pressed('KeyU')) this.craftAt(bench)
    const near = this.walker ? this.shipLayer.shipNear(this.walker.eye()) : null
    if (near?.id !== this.nearShip?.id || near?.seq !== this.nearShip?.seq) {
      this.nearShip = near
      this.updateHint()
      this.drawPack()
    }
    if (near && input.locked && input.pressed('KeyL')) this.opts.onShipIntent?.({ kind: 'load', id: near.id })
    if (near && input.locked && input.pressed('KeyR')) this.opts.onShipIntent?.({ kind: 'refine', id: near.id })
    if (near && input.locked && input.pressed('KeyB') && this.canBoard(near)) this.opts.onShipIntent?.({ kind: 'crew', id: near.id, aboard: true })
    if (near && input.locked && input.pressed('KeyO') && this.canFitKit(near)) this.fitKit(near.id)
    if (near && input.locked && input.pressed('KeyM') && this.canFitDrive(near)) this.fitDrive(near.id)
    this.stepOutpost()
  }

  // --- Landing and the saved place (V8) ---

  // Once a walk starts and the player's progress is known: back where they
  // last stood, or, the first time in this world, down in a drop pod
  private arrive(): void {
    const w = this.walker
    if (!w || this.placed || !this.progress || !this.known) return
    this.placed = true
    if (this.progress.needs) this.needs = { ...this.progress.needs }
    this.savedNeeds = this.progress.needs ? { ...this.progress.needs } : null
    const at = this.progress.at
    if (at) {
      w.pos = { x: at[0], y: at[1] + 0.3, z: at[2] }
      w.vel = { x: 0, y: 0, z: 0 }
      this.savedAt = { x: at[0], y: at[1], z: at[2] }
      return
    }
    const g = this.world.generator.params
    const ground = surfaceBelow(this.terrain(), { x: 22, y: g.radius + g.amplitude + 20, z: 14 }, 80)
    if (!ground) return
    const gr = this.terrain().gravity(ground.x, ground.y, ground.z, { x: 0, y: 0, z: 0 })
    const gl = Math.hypot(gr.x, gr.y, gr.z) || 1
    const up = { x: -gr.x / gl, y: -gr.y / gl, z: -gr.z / gl }
    if (this.land.landing) {
      this.pod.start(ground, up, this.land.landing)
      this.updateHint()
      return
    }
    w.pos = { x: ground.x + up.x * 0.3, y: ground.y + up.y * 0.3, z: ground.z + up.z * 0.3 }
    w.vel = { x: 0, y: 0, z: 0 }
    this.saveStand(true)
  }

  // The pod's fall, the camera watching it from beside the landing point
  private stepLanding(dt: number): void {
    const landed = this.pod.step(dt)
    const p = this.pod.position()
    const cam = this.fly.camera
    const g = this.terrain().gravity(p.x, p.y, p.z, { x: 0, y: 0, z: 0 })
    const gl = Math.hypot(g.x, g.y, g.z) || 1
    const up = { x: -g.x / gl, y: -g.y / gl, z: -g.z / gl }
    const base = this.pod.hatch()
    cam.position.set(base.x + up.x * 3 + 10, base.y + up.y * 3, base.z + up.z * 3 + 14)
    cam.up.set(up.x, up.y, up.z)
    cam.lookAt(p.x, p.y + 1.5, p.z)
    this.fly.position.copy(cam.position)
    this.input.takeMouse()
    if (landed && this.walker) {
      const out = this.pod.hatch()
      this.walker.pos = { ...out }
      this.walker.vel = { x: 0, y: 0, z: 0 }
      this.walker.forward = { x: -0.8, y: 0, z: -0.6 }
      this.saveStand(true)
      this.hint.textContent = this.land.outpost ? 'Landed. The beacon at the north pole is the outpost: walk there and press T by the quartermaster.' : 'Landed.'
      setTimeout(() => this.updateHint(), 5000)
    }
  }

  // --- The body's needs (V10) ---

  // Air fills in a planet's air, a ship's cockpit or crew seat, and the outpost's dome
  private canBreathe(): boolean {
    if (this.shipLayer.pilotOf || this.riding || this.airDepth > 0.3) return true
    if (!this.outpostPlaced || !this.walker) return false
    const g = this.outpost.giver()
    const p = this.walker.pos
    return Math.hypot(p.x - g.x, p.y - g.y, p.z - g.z) < 14
  }

  private stepNeeds(dt: number): void {
    const body = this.land.body
    const playing = !!body && !!this.walker && this.placed && !this.pod.falling && (this.mode === 'walk' || !!this.shipLayer.pilotOf || !!this.riding)
    if (!playing) {
      this.needsHud.show(null, { breathable: true })
      return
    }
    const before = this.breathable
    this.breathable = this.canBreathe()
    const rates = ratesFor(this.making, this.progress?.tools, body)
    this.needs = stepNeeds(this.needs, { breathable: this.breathable }, dt, rates)
    if (before !== this.breathable) this.updateHint()
    this.needsHud.show(this.needs, { breathable: this.breathable }, rates)
    if (this.needs.health <= 0) this.blackOut()
  }

  // V14: how digging goes on foot (bare hands, or the drill once crafted);
  // flying the camera digs as before
  private dig(): DigLimits {
    return digLimits(this.making, this.progress?.tools)
  }

  private maxBrush(): number {
    return this.mode === 'walk' ? Math.min(MAX_BRUSH, this.dig().maxBrush) : MAX_BRUSH
  }

  private benchHint(): string {
    if (!this.nearBench) return ''
    const r = nextRecipe(this.making, this.progress?.tools, this.progress?.manuals)
    if (r) return `U: craft ${aName(r.title)} (${this.making.each(r.takes, true).join(', ')}) · `
    return `The bench: everything it knows is made${moreToLearn(this.making, this.progress?.manuals) ? '; a wreck may hold a manual for more' : ''} · `
  }

  // V31: what the outline block under the cursor costs, for a chip design
  private ghostCost(): { type: string; cost: Cost; short: string[]; finished?: boolean } | null {
    const g = this.ghostHit
    if (!g) return null
    const b = blockCost(this.shipLayer.blocks(), this.shipLayer.ships().find((s) => s.id === g.ship)?.types, g.index, this.carried)
    return b ? { type: b.type, cost: b.cost, short: this.making.short(this.carried, b.cost), finished: b.finished } : null
  }

  private ghostHint(): string {
    if (!this.ghostHit) return ''
    const c = this.ghostCost()
    if (!c) return 'Left: place this block · '
    if (c.finished) return `Left: place a finished ${c.type} from your pack · `
    return c.short.length ? `This ${c.type} costs ${costLine(this.making, c.cost)}: refine more at a forge · ` : `Left: place this ${c.type} (${costLine(this.making, c.cost)}) · `
  }

  // V20 outline blocks; V31: a chip design's block is paid from the pack
  placeGhost(): void {
    const g = this.ghostHit
    if (!g) return
    const c = this.ghostCost()
    if (c && c.short.length) {
      this.flashHint(`The blueprint wants ${costLine(this.making, c.cost)} for this ${c.type}; your pack is short of ${listed(c.short.map((k) => this.making.several(k)))}`)
      return
    }
    if (c?.finished && this.carried) {
      this.carried = this.making.without(this.carried, { [`block:${c.type}`]: 1 })
      this.drawPack()
    } else if (c && this.carried) {
      this.carried = this.making.without(this.carried, c.cost)
      this.drawPack()
    }
    this.opts.onShipIntent?.({ kind: 'place', id: g.ship, index: g.index })
  }

  // V34: a ship resting on a finished bay floor, its helm idle, is held by
  // the docking clamp: no drift, no wheels needed
  private lastHelm: Helm = IDLE_HELM
  private clampedOn = ''
  private stepClamp(): void {
    const b = this.shipLayer.body
    if (!b) return
    const bay = clamped(b, Math.hypot(b.v.x, b.v.y, b.v.z), this.lastHelm, this.shipLayer.ships(), this.shipLayer.design)
    if (!bay) {
      this.clampedOn = ''
      return
    }
    if (this.clampedOn !== bay.id) this.flashHint('The docking clamp takes hold: thrust to lift off')
    this.clampedOn = bay.id
    b.v = { x: 0, y: 0, z: 0 }
  }

  // V33: a ship resting on a finished landing pad charges from its mains
  private onPadSince = 0
  private stepPad(dt: number): void {
    const b = this.shipLayer.body
    if (!b) return
    const pad = padUnder(b, Math.hypot(b.v.x, b.v.y, b.v.z), this.shipLayer.ships(), this.shipLayer.design)
    if (!pad || b.charge >= 1) {
      this.onPadSince = 0
      return
    }
    const port = portOf(pad, this.shipLayer.ships(), this.shipLayer.design)
    if (this.onPadSince === 0) this.flashHint(port ? 'The port\'s ground crew hook up fuel and mains: the battery charges fast' : 'The pad\'s mains clamp on: the battery is charging')
    this.onPadSince += dt
    b.charge = padCharge(b.charge, dt, port ? PORT_RATE : 1)
  }

  // V36: finished storage within 30 m of a forge that is fed from it
  private depotFor(id: string | null): ShipState | null {
    return id && this.canDo(id, 'forge')?.fed ? this.storageNear(id) : null
  }

  // V36: U at storage puts the pack in, H takes its components out
  private nearDepot: string | null = null
  private depotHint(): string {
    if (!this.nearDepot) return ''
    const stock = this.shipLayer.ships().find((s) => s.id === this.nearDepot)?.stock ?? {}
    const held = this.making.each(stock, true).join(', ')
    return `Storage holds ${held || 'nothing'} · U: put your pack in · H: take its components · `
  }
  storeAt(id: string): void {
    const stock = storable(this.making, this.carried)
    if (!Object.keys(stock).length) return this.flashHint('Your pack holds nothing the racks keep')
    this.opts.onShipIntent?.({ kind: 'store', id, stock })
    this.flashHint(`You stack ${this.making.each(stock, true).join(', ')} on the racks`)
  }
  withdrawAt(id: string): void {
    const stock = components(this.making, this.shipLayer.ships().find((s) => s.id === id)?.stock ?? {})
    if (!Object.keys(stock).length) return this.flashHint('The racks hold no components')
    this.opts.onShipIntent?.({ kind: 'withdraw', id, stock })
    this.flashHint(`You take ${this.making.each(stock, true).join(', ')} off the racks`)
  }

  // V37: the block works' assembler makes finished blocks from the
  // components in a finished storage building within 30 m
  private nearWorks: string | null = null
  private storageNear(id: string | null): ShipState | null {
    const ships = this.shipLayer.ships()
    const w = ships.find((s) => s.id === id)
    if (!w) return null
    return ships.find((s) => finished('store', s, this.shipLayer.design) && Math.hypot(s.x - w.x, s.y - w.y, s.z - w.z) <= DEPOT_REACH) ?? null
  }
  private worksHint(): string {
    if (!this.nearWorks) return ''
    const dep = this.storageNear(this.nearWorks)
    if (!dep) return 'The block works: build storage within 30 m to feed its assembler · '
    const next = nextAssembly(this.shipLayer.blocks(), dep.stock ?? {}, wantedBlocks(this.shipLayer.ships()))
    return next ? `U: assemble ${next.count} ${next.block} from storage · ` : 'The block works: storage holds no components for a block · '
  }
  assembleAt(id: string): void {
    const dep = this.storageNear(id)
    if (!dep) return this.flashHint('The assembler draws from storage: build a storage building within 30 m')
    const next = nextAssembly(this.shipLayer.blocks(), dep.stock ?? {}, wantedBlocks(this.shipLayer.ships()))
    if (!next) return this.flashHint('Storage holds no components the assembler can use: refine what blocks are made of and put it on the racks')
    this.opts.onShipIntent?.({ kind: 'assemble', id, block: next.block, count: next.count, from: dep.id })
    this.flashHint(`The arms swing: ${next.count} finished ${next.block} go onto storage's racks (H there takes them)`)
  }

  // V38: the shipyard's robot arms place the blocks of the ship laid out on
  // a bay in the yard, from finished blocks in storage within 30 m
  private nearYard: string | null = null
  private yardPlan(id: string) {
    const ships = this.shipLayer.ships()
    const y = ships.find((s) => s.id === id)
    if (!y) return null
    const ship = yardShip(y, ships, this.shipLayer.design)
    const dep = this.storageNear(id)
    return { ship, dep, picks: ship && dep ? armPicks(ship, dep.stock ?? {}) : [] }
  }
  private yardHint(): string {
    if (!this.nearYard) return ''
    const p = this.yardPlan(this.nearYard)
    if (!p?.ship) return 'The shipyard: lay out a ship that is built on a bay in the yard · '
    if (!p.dep) return 'The shipyard: its arms draw finished blocks from storage within 30 m · '
    return p.picks.length ? `U: the arms place ${p.picks.length} of the ${this.nameOf(p.ship)}'s blocks from storage · ` : `The shipyard: storage holds no finished blocks the ${this.nameOf(p.ship)} needs (assemble them at the block works) · `
  }
  armsAt(id: string): void {
    const p = this.yardPlan(id)
    if (!p?.ship) return this.flashHint('The arms have nothing to build: lay out a ship that is built on a bay in the yard')
    if (!p.dep) return this.flashHint('The arms draw finished blocks from storage: build a storage building within 30 m')
    if (!p.picks.length) return this.flashHint(`Storage holds no finished blocks the ${this.nameOf(p.ship)} needs: assemble them at the block works and put them in storage`)
    this.opts.onShipIntent?.({ kind: 'armBuild', id, ship: p.ship.id, from: p.dep.id })
    this.flashHint(`The cranes swing out: the arms set ${p.picks.length} blocks into the ${this.nameOf(p.ship)}`)
  }

  // V39: the spaceport tower opens a port over its landing pads once storage
  // within 30 m holds what its design burns
  private nearTower: string | null = null
  private portPlan(id: string) {
    const ships = this.shipLayer.ships()
    const t = ships.find((s) => s.id === id)
    if (!t) return null
    const dep = this.storageNear(id)
    const burns = this.canDo(id, 'tower')?.burns ?? {}
    const short = this.making.inOrder(burns).filter((k) => (dep?.stock?.[k] ?? 0) < burns[k])
    return { tower: t, pads: portPads(t, ships, this.shipLayer.design), dep, short: short.map((k) => this.making.amount(k, burns[k])) }
  }
  private towerHint(): string {
    if (!this.nearTower) return ''
    const p = this.portPlan(this.nearTower)
    if (!p) return ''
    if (p.tower.port?.length) return `The spaceport is open over ${p.tower.port.length} pad${p.tower.port.length > 1 ? 's' : ''}: land on one to refuel fast · `
    if (!p.pads.length) return 'The spaceport tower: finish a landing pad within 40 m · '
    if (!p.dep || p.short.length) return p.short.length ? `The spaceport tower: the port needs ${listed(p.short)} in storage within 30 m for fuel · ` : 'The spaceport tower: build storage within 30 m to fuel the port · '
    return `U: open the spaceport over ${p.pads.length} pad${p.pads.length > 1 ? 's' : ''} · `
  }
  openPortAt(id: string): void {
    const p = this.portPlan(id)
    if (!p) return
    if (p.tower.port?.length) return this.flashHint('The spaceport is open already')
    if (!p.pads.length) return this.flashHint('The port needs a finished landing pad within 40 m of the tower')
    if (!p.dep || p.short.length) return this.flashHint(p.short.length ? `The port needs ${listed(p.short)} in storage within 30 m: put it on the racks` : 'The port draws its fuel from storage: build a storage building within 30 m')
    this.opts.onShipIntent?.({ kind: 'openPort', id, pad: p.pads[0].id, pad2: p.pads[1]?.id, from: p.dep.id })
    this.flashHint('The tower lights come up and the beacon turns: the spaceport is open')
  }

  // V35: a refinery's kilns take bigger loads, faster
  private forgeSpecOf(id: string) {
    return forgeSpec(this.shipLayer.design(this.shipLayer.ships().find((s) => s.id === id)?.design ?? ''))
  }

  // What a building can do, as its design has it
  private canDo(id: string, use: UseName): Use | undefined {
    return this.shipLayer.design(this.shipLayer.ships().find((s) => s.id === id)?.design ?? '')?.can?.[use]
  }

  private forgeOf(id: string): ForgeState | null {
    return this.shipLayer.ships().find((s) => s.id === id)?.forge ?? null
  }

  private forgeAction(id: string) {
    const depot = this.depotFor(id)
    return forgeAction(this.making, this.forgeOf(id), this.carried, Date.now(), this.forgeSpecOf(id), depot ? (depot.stock ?? {}) : undefined)
  }

  private forgeHint(): string {
    if (!this.nearForge) return ''
    const a = this.forgeAction(this.nearForge)
    const kilns = this.canDo(this.nearForge, 'forge')?.fed
    if (a.kind === 'smelt') return `U: put ${a.load.toFixed(2)} m³ of ${this.making.several(a.recipe.load!)} in ${kilns ? `the ${this.nameOf(this.shipLayer.ships().find((s) => s.id === this.nearForge)!)}'s kilns` : 'the forge'} · `
    if (a.kind === 'wait') return `The forge is working: ${a.seconds} s left · `
    if (a.kind === 'take') return `U: take ${this.madeOf(a.what, a.count)} from the forge · `
    return `The forge: ${a.why} · `
  }

  // What came out of a forge, in words: 1.60 m³ of iron, 8 steel plates
  private madeOf(what: string, count: number): string {
    return this.making.room(what) ? `${count.toFixed(2)} m³ of ${this.making.several(what)}` : `${count} ${this.making.several(what)}`
  }

  private fabOf(id: string): FabState | null {
    return this.shipLayer.ships().find((s) => s.id === id)?.fab ?? null
  }

  private fabHint(): string {
    if (!this.nearFab) return ''
    const f = this.fabOf(this.nearFab)
    const powered = this.shipLayer.powered(this.nearFab, 'fabricator')
    const now = this.making.at('fabricator').map((r) => fabAction(this.making, f, this.carried, powered, Date.now(), r))
    // V24: each thing it can make now, by its key
    const makes = now.map((a, i) => (a.kind === 'make' ? `${FAB_KEYS[i]}: make ${aName(a.recipe.title)} (${this.making.each(a.recipe.takes, true).join(', ')}) · ` : '')).join('')
    const a = now[0]
    if (makes || !a) return makes
    if (a.kind === 'wait') return `The fabricator is at work: ${a.seconds} s left · `
    if (a.kind === 'take') return `U: take the ${a.recipe.title} · `
    return a.kind === 'none' ? `The fabricator: ${a.why} · ` : ''
  }

  // V23: a recipe's key at the fabricator starts it, or takes what is done
  fabAt(id: string, item: string): void {
    const recipe = recipeOf(this.making, item)
    if (!recipe) return
    const a = fabAction(this.making, this.fabOf(id), this.carried, this.shipLayer.powered(id, 'fabricator'), Date.now(), recipe)
    if (a.kind === 'make') {
      if (this.carried) this.carried = this.making.without(this.carried, recipe.takes)
      this.opts.onShipIntent?.({ kind: 'fabricate', id, item })
      this.flashHint(`${recipe.starts ?? `You feed ${listed(this.making.each(recipe.takes))} into the fabricator`}: ${recipe.seconds ?? 0} s`)
    } else if (a.kind === 'take') {
      if (this.carried) this.carried = this.making.changed(this.carried, a.recipe.gives ?? {})
      this.opts.onShipIntent?.({ kind: 'takeFabricated', id })
      this.flashHint(a.recipe.made ?? `You lift ${aName(a.recipe.title)} out of the fabricator`)
    } else if (a.kind === 'wait') this.flashHint(`The fabricator's arm is still etching: ${a.seconds} s left`)
    else this.flashHint(sentence(a.why))
    this.drawPack()
    this.updateHint()
  }

  // V24: O by a ship fits what adds thrust from the pack
  fitKit(id: string): void {
    const kit = this.making.fitting(this.carried, 'thrust')
    if (!kit) return
    if (this.carried) this.carried = this.making.without(this.carried, { [kit.id]: 1 })
    this.opts.onShipIntent?.({ kind: 'fitKit', id })
    this.flashHint(`You bolt the ${kit.title} into the ship's thruster bus: it will push ${Math.round((kit.fits?.thrust ?? 0) * 100)}% harder`)
    this.drawPack()
    this.updateHint()
  }

  // V27: M by a ship fits what lets it jump from the pack
  fitDrive(id: string): void {
    const drive = this.making.fitting(this.carried, 'jump')
    if (!drive) return
    if (this.carried) this.carried = this.making.without(this.carried, { [drive.id]: 1 })
    this.opts.onShipIntent?.({ kind: 'fitDrive', id })
    this.flashHint(`You bolt the ${drive.title} behind the cockpit and run its cable to the battery. From the seat, M jumps`)
    this.drawPack()
    this.updateHint()
  }

  // V27: M in the cockpit jumps to the other body, spending half the battery
  jump(): boolean {
    const b = this.shipLayer.body
    const id = this.shipLayer.pilotOf
    if (!b || !id) return false
    const ok = canJump(this.shipLayer.ships().find((s) => s.id === id), b.charge, this.land.jump)
    if (!ok.ok) {
      this.flashHint(ok.why[0].toUpperCase() + ok.why.slice(1))
      return false
    }
    if (!this.globe || !this.land.jump) return false
    const out = jumpTarget(b, this.opts.params.radius, this.globe, this.land.jump)
    b.x = out.at.x
    b.y = out.at.y
    b.z = out.at.z
    b.v = { x: 0, y: 0, z: 0 }
    b.charge = Math.max(0, b.charge - this.land.jump.charge)
    this.sendFly(true)
    this.flashHint(out.to === 'planet' ? 'The drive whines, the stars smear, and the green planet fills the canopy' : 'The drive whines, the stars smear, and the grey moon hangs below you again')
    this.drawPack()
    return true
  }

  // V20: U at the forge puts a load in, or takes what it made
  forgeAt(id: string): void {
    const depot = this.depotFor(id)
    const a = this.forgeAction(id)
    if (a.kind === 'smelt') {
      const what = a.recipe.load!
      const fuel = a.fuel ? this.making.materials[a.fuel] : undefined
      // V36: storage feeds the load, the pack its fuel
      const takes: Amounts = a.fromStock ? {} : taken(this.making, a.recipe, a.load)
      if (this.carried) this.carried = this.making.without(this.making.without(this.carried, takes), fuel ? { [fuel.id]: fuel.fuel!.takes } : {})
      this.opts.onShipIntent?.({ kind: 'smelt', id, what, ...(a.fromStock && depot ? { from: depot.id } : {}) })
      const secs = Math.round(smeltMs(a.recipe, a.load, (fuel?.fuel?.rate ?? 1) * this.forgeSpecOf(id).rate) / 1000)
      const load = `${a.load.toFixed(2)} m³ of ${this.making.several(what)}`
      const said = a.fromStock
        ? `The storage's chute feeds ${load} into the kilns${fuel ? `, your ${fuel.title} under them` : ''}`
        : `${told(a.recipe.starts ?? `You feed ${load} into the forge to refine`, { ...takes, load: a.load.toFixed(2) })}${fuel ? `; a shovel of ${fuel.title} under it makes the fire ${fuel.fuel!.rate} times as hot` : ''}`
      this.flashHint(`${said}. It will take ${secs} s`)
    } else if (a.kind === 'take' && depot) {
      // V36: a storage building near takes what the forge made
      this.opts.onShipIntent?.({ kind: 'takeIngots', id, into: depot.id })
      this.flashHint(`${this.madeOf(a.what, a.count)} ${this.making.room(a.what) ? 'goes' : 'go'} down the chute into storage`)
    } else if (a.kind === 'take') {
      if (this.carried) this.carried = this.making.changed(this.carried, { [a.what]: a.count })
      this.opts.onShipIntent?.({ kind: 'takeIngots', id })
      const gives = this.making.room(a.what) ? a.count.toFixed(2) : a.count
      this.flashHint(a.count > 0 ? told(a.recipe.made ?? `You lift ${this.madeOf(a.what, a.count)} out of the forge`, { gives }) : 'The forge gave nothing worth keeping')
    } else if (a.kind === 'wait') this.flashHint(`The forge is still glowing: ${a.seconds} s left`)
    else this.flashHint(sentence(a.why))
    this.drawPack()
    this.updateHint()
  }

  // V14: U at the bench makes the next tool when the pack holds what it takes
  craftAt(id: string): void {
    const r = nextRecipe(this.making, this.progress?.tools, this.progress?.manuals)
    if (!r) {
      this.flashHint('The bench has nothing more to teach you yet')
      return
    }
    const why = missing(this.making, r, this.carried)
    if (why) {
      this.flashHint(sentence(why))
      return
    }
    if (this.carried) this.carried = this.making.without(this.carried, r.takes)
    this.drawPack()
    const tool = this.making.tools[r.tool ?? '']
    if (this.progress && tool) this.progress = { ...this.progress, tools: { ...this.progress.tools, [tool.id]: true } }
    this.opts.onShipIntent?.({ kind: 'craft', id, item: r.id })
    // a new digging tool opens the brush to half its bite
    if (tool?.digs) this.brushRadius = Math.max(this.brushRadius, Math.min(tool.digs.bite / 2, this.maxBrush()))
    this.flashHint(r.made ?? `You bolt the parts together at the bench: ${aName(r.title)}. It ${tool?.line ?? 'is yours'}`)
    this.updateHint()
  }

  // V13: a night in a cabin's bed: full health, and the cabin is home
  sleepIn(id: string): void {
    this.needs = { ...this.needs, health: 100 }
    this.opts.onShipIntent?.({ kind: 'sleep', id })
    this.saveStand(true)
    this.flashHint('You sleep a while in the cabin. You wake rested; this cabin is home now')
  }

  // E: one ration from the pack, when there is one and it would help
  private eatRation(): void {
    const { body, crop } = this.land
    if (!body) return
    if ((this.carried?.food ?? 0) < 1) {
      this.flashHint(`No food in your pack${crop ? `: harvest ${crop.title} on the planet` : ''}`)
      return
    }
    if (!hungry(this.needs)) {
      this.flashHint('You are not hungry')
      return
    }
    this.needs = eat(this.needs, body)
    if (this.carried) this.carried = { ...this.carried, food: (this.carried.food ?? 0) - 1 }
    this.drawPack()
    this.opts.onShipIntent?.({ kind: 'eat' })
    this.flashHint(crop ? `You eat a ration of ${crop.title} bread` : 'You eat a ration')
  }

  private flashHint(text: string): void {
    this.hint.textContent = text
    setTimeout(() => this.updateHint(), 2500)
  }

  // Health gone: wake at the outpost, its medics having brought you round
  private blackOut(): void {
    this.blackouts++
    if (this.shipLayer.pilotOf) this.leaveSeat()
    if (this.riding) this.opts.onShipIntent?.({ kind: 'crew', id: this.riding, aboard: false })
    const w = this.walker
    this.needs = { air: 100, fed: Math.max(this.needs.fed, 40), health: 60 }
    // V13: home is the cabin whose bed they last slept in, while it stands
    const home = this.progress?.home ? this.shipLayer.bedPoint(this.progress.home) : null
    if (w && home) {
      w.pos = home
      w.vel = { x: 0, y: 0, z: 0 }
    } else if (w && this.outpostPlaced) {
      const g = this.outpost.giver()
      w.pos = { x: g.x + 3, y: g.y + 0.5, z: g.z + 3 }
      w.vel = { x: 0, y: 0, z: 0 }
    }
    this.saveStand(true)
    const fade = document.createElement('div')
    fade.dataset.blackout = ''
    fade.style.cssText = 'position:absolute;inset:0;background:#000;opacity:1;transition:opacity 2.5s;z-index:3;display:flex;align-items:center;justify-content:center;font:16px Georgia,serif;color:#ddd'
    fade.textContent = home ? 'You black out, and come round in your own bed.' : !this.outpostPlaced ? 'You black out, and come round where you fell.' : 'You black out. The outpost\'s medic brings you round.'
    this.container.appendChild(fade)
    setTimeout(() => (fade.style.opacity = '0'), 1200)
    setTimeout(() => fade.remove(), 4000)
  }

  // Saves where the player stands now and then, when they have moved
  private saveStand(force = false): void {
    const w = this.walker
    if (!w || this.pod.falling) return
    const s = this.savedAt
    const n = rounded(this.needs)
    const sn = this.savedNeeds
    const needsMoved = !sn || Math.abs(sn.air - n.air) + Math.abs(sn.fed - n.fed) + Math.abs(sn.health - n.health) >= 5
    if (!force && !needsMoved && s && Math.hypot(w.pos.x - s.x, w.pos.y - s.y, w.pos.z - s.z) < 3) return
    if (!force && !w.grounded) return
    const r = (v: number) => Math.round(v * 100) / 100
    this.savedAt = { ...w.pos }
    this.savedNeeds = n
    this.opts.onShipIntent?.({ kind: 'stand', x: r(w.pos.x), y: r(w.pos.y), z: r(w.pos.z), needs: n })
  }

  // --- The first hour (V8) ---

  private journalSteps() {
    const blocks: Record<string, number> = {}
    for (const id of ['skiff', 'prospector', 'hauler']) {
      const d = this.shipLayer.design(id)
      if (d) blocks[id] = d.blocks.length
    }
    return firstHour({ walked: this.walked, flew: this.flew, pack: this.carried, ships: this.shipLayer.ships(), blocks, progress: this.progress })
  }

  private drawJournal(): void {
    if (this.mode === 'walk') this.walked = true
    if (this.shipLayer.pilotOf && this.shipLayer.body && Math.hypot(this.shipLayer.body.v.x, this.shipLayer.body.v.y, this.shipLayer.body.v.z) > 1) this.flew = true
    const playing = this.mode === 'walk' || !!this.shipLayer.pilotOf || !!this.riding
    this.journal.show(this.journalSteps(), playing && !this.contracts.open)
  }

  // --- Crew (V7) ---

  // A finished ship someone else may fly with its crew seat free
  private canBoard(s: ShipState): boolean {
    const me = this.opts.userId ?? ''
    const d = this.shipLayer.design(s.design)
    return !!d && s.placed.length >= d.blocks.length && s.pilot !== me && !(s.crew ?? []).length
  }

  // Riding as crew: the camera on the ship as it is flown, R refines, B leaves
  private stepRider(dt: number): void {
    const id = this.riding as string
    const input = this.input
    if (input.locked && input.pressed('KeyB')) this.opts.onShipIntent?.({ kind: 'crew', id, aboard: false })
    if (input.locked && input.pressed('KeyR')) this.opts.onShipIntent?.({ kind: 'refine', id })
    input.takeMouse()
    this.packTick -= dt
    if (this.packTick <= 0) {
      this.packTick = 0.2
      this.drawPack()
    }
  }

  // Follows the ship's eased pose each frame, smoother than the fixed step
  private placeRider(): void {
    const c = this.riding ? this.shipLayer.ride(this.riding) : null
    if (!c) return
    const cam = this.fly.camera
    cam.position.set(c.eye.x, c.eye.y, c.eye.z)
    cam.up.set(c.up.x, c.up.y, c.up.z)
    cam.lookAt(c.look.x, c.look.y, c.look.z)
    this.fly.position.copy(cam.position)
  }

  // Boarding or leaving, as the server's ships say
  private followCrew(ships: readonly ShipState[]): void {
    const me = this.opts.userId ?? ''
    const now = me ? (ships.find((s) => (s.crew ?? []).includes(me))?.id ?? null) : null
    if (now === this.riding) return
    const was = this.riding
    this.riding = now
    if (!now && was) {
      const out = this.shipLayer.exitOf(was)
      if (this.walker && out) {
        this.walker.pos = { ...out }
        this.walker.vel = { x: 0, y: 0, z: 0 }
      }
    }
    if (now) {
      this.ghostHit = null
      this.shipLayer.aim(null)
      this.brushHit = null
      this.contracts.hide()
    }
    this.updateHint()
    this.drawPack()
  }

  // --- The outpost (V6) ---

  // Stands the beacon on the ground at the north pole, once the terrain is
  // there and if the game has an outpost
  private placeOutpost(): void {
    this.outpost.group.visible = this.outpostPlaced
    if (this.outpostPlaced || !this.land.outpost) return
    const g = this.world.generator.params
    const t = this.terrain()
    const at = surfaceBelow(t, { x: 0, y: g.radius + g.amplitude + 10, z: 0 }, 60)
    if (!at) return
    this.outpost.place(at, { x: 0, y: 1, z: 0 })
    this.outpostPlaced = true
  }

  // T beside the quartermaster opens or closes the contracts
  private stepOutpost(): void {
    const w = this.walker
    let near = false
    if (w && this.outpostPlaced) {
      const g = this.outpost.giver()
      const e = w.eye()
      near = Math.hypot(e.x - g.x, e.y - g.y, e.z - g.z) < 4
    }
    if (near !== this.nearGiver) {
      this.nearGiver = near
      if (!near) this.contracts.hide()
      this.updateHint()
    }
    if (near && this.input.locked && this.input.pressed('KeyT')) {
      if (this.contracts.open) this.contracts.hide()
      else this.openContracts()
    }
  }

  // The panel, its rows worked out from the ship parked nearest the beacon
  openContracts(): boolean {
    const list = this.contractList
    if (!list) return false
    const g = this.world.generator.params
    const parked = this.shipLayer.ships().filter((s) => atOutpost(s, g.radius, g.amplitude))
    const rows = list.contracts.map((c) => {
      // the first ship that qualifies, else the first parked, decides the row
      const ok = parked.find((s) => !handInProblem(this.making, c, s, this.progress, this.shipLayer.design, this.carried))
      const s = ok ?? parked[0] ?? null
      return { id: c.id, ship: s?.id ?? '', problem: handInProblem(this.making, c, s, this.progress, this.shipLayer.design, this.carried) }
    })
    // what their skills have opened to them
    const yours = this.shipLayer.all().filter((d) => d.opens?.skill && !d.static && opened(d, this.progress)).sort((a, b) => (a.opens?.level ?? 0) - (b.opens?.level ?? 0)).map((d) => d.title.toLowerCase())
    this.contracts.show(list, rows, this.progress, yours, (id) => {
      const r = rows.find((x) => x.id === id)
      if (r?.ship) this.opts.onShipIntent?.({ kind: 'handIn', id: r.ship, contract: id })
    })
    return true
  }

  // The player's progress, from the server
  setProgress(p: Progress | null): void {
    const before = this.progress
    // a player who has only stood or slept somewhere has no contracts, xp or levels yet
    if (p) p = { ...p, done: p.done ?? {}, xp: p.xp ?? {}, levels: p.levels ?? {} }
    this.progress = p
    if (before && p) {
      for (const [skill, lv] of Object.entries(p.levels)) {
        if (lv > (before.levels[skill] ?? 1)) {
          this.hint.textContent = `Your ${skill} is now level ${lv}${skill === 'piloting' ? ': your thrusters answer you harder' : ''}.`
          setTimeout(() => this.updateHint(), 3000)
        }
      }
    }
    if (this.shipLayer.body && this.shipLayer.pilotOf) this.shipLayer.body.thrustScale = this.thrustOf(this.shipLayer.pilotOf)
    this.brushRadius = Math.min(this.brushRadius, this.maxBrush())
    if (this.mode === 'walk') this.arrive()
    if (this.contracts.open) this.openContracts()
  }

  // Sits in a ship's cockpit and flies it from here on
  sit(id: string): boolean {
    const st = this.shipLayer.ships().find((s) => s.id === id)
    if (!st || (st.pilot && st.pilot !== (this.opts.userId ?? ''))) return false
    // V40: a ship still on its bay floor is launched first; the clamp lets go
    if (docked(st)) {
      const plan = launchPlan(st, this.shipLayer.ships(), this.shipLayer.design)
      if (!plan.ok) {
        this.flashHint(`The docking clamp holds the ${this.nameOf(st)}: ${plan.why}`)
        return false
      }
      this.opts.onShipIntent?.({ kind: 'launch', id, ...(plan.tower ? { tower: plan.tower } : {}) })
      this.flashHint(plan.tower ? `The spaceport clears the ${this.nameOf(st)}: the clamp lets go` : `The docking clamp lets the ${this.nameOf(st)} go`)
    }
    const body = this.shipLayer.sit(id, this.terrain())
    if (!body) return false
    body.thrustScale = this.thrustOf(id)
    this.contracts.hide()
    this.ghostHit = null
    this.shipLayer.aim(null)
    this.brushHit = null
    this.sendFly(true)
    this.updateHint()
    return true
  }

  // V40: F at a clamped ship's cockpit launches it from its bay floor
  private seatHint(): string {
    if (!this.nearSeat) return ''
    const st = this.shipLayer.ships().find((s) => s.id === this.nearSeat)
    if (!st || !docked(st)) return 'F: sit in the cockpit · '
    const plan = launchPlan(st, this.shipLayer.ships(), this.shipLayer.design)
    return plan.ok ? `F: launch the ${this.nameOf(st)} from its bay${plan.tower ? ' through the spaceport' : ''} and fly · ` : `The docking clamp holds the ${this.nameOf(st)}: ${plan.why} · `
  }

  private lastParkHint = ''

  // V41: what parking the flown ship on a bay floor needs right now
  private parkNow() {
    const id = this.shipLayer.pilotOf
    const b = this.shipLayer.body
    const st = id ? this.shipLayer.ships().find((s) => s.id === id) : undefined
    if (!id || !b || !st) return null
    const s = b.state()
    return { id, st, plan: parkPlan(st, s, Math.hypot(b.v.x, b.v.y, b.v.z), this.shipLayer.ships(), this.shipLayer.design) }
  }

  // V41: P while flying over a free bay floor parks the ship on it
  private parkHint(): string {
    const p = this.parkNow()
    if (!p || !p.plan.ok) return p && /slow down/.test(p.plan.ok ? '' : p.plan.why) ? 'Slow down to park on the bay · ' : ''
    return `P: park the ${this.nameOf(p.st)} on the bay · `
  }

  // V41: the clamp takes the ship back and the pilot stands up beside it
  park(): boolean {
    const p = this.parkNow()
    if (!p) return false
    if (!p.plan.ok) {
      this.flashHint(`Can't park: ${p.plan.why}`)
      return false
    }
    const bay = p.plan.bay
    this.leaveSeat()
    this.opts.onShipIntent?.({ kind: 'dock', id: p.id, bay })
    this.flashHint(`The docking clamp takes the ${this.nameOf(p.st)}`)
    return true
  }

  // Leaves the seat, standing beside the cockpit
  leaveSeat(): void {
    const id = this.shipLayer.pilotOf
    if (!id) return
    const out = this.shipLayer.exitPoint()
    this.sendFly(false)
    this.shipLayer.leave()
    if (this.walker && out) {
      this.walker.pos = { ...out }
      this.walker.vel = { x: 0, y: 0, z: 0 }
    }
    this.updateHint()
  }

  private sendFly(pilot: boolean): void {
    const b = this.shipLayer.body
    const id = this.shipLayer.pilotOf
    if (!b || !id) return
    const s = b.state()
    const r = (v: number) => Math.round(v * 1000) / 1000
    this.opts.onShipIntent?.({
      kind: 'fly',
      id,
      x: r(s.x),
      y: r(s.y),
      z: r(s.z),
      q: s.q.map((c) => Math.round(c * 1e5) / 1e5) as Quat,
      v: s.v.map(r) as [number, number, number],
      pilot,
      ...(b.powered ? { charge: Math.round(b.charge * 1e4) / 1e4 } : {}),
    })
  }

  // A hard landing broke blocks (V5): tell the server, throw the pieces,
  // and put the pilot out when the cockpit broke; true when they were
  private crashed(): boolean {
    const b = this.shipLayer.body
    const id = this.shipLayer.pilotOf
    if (!b || !id) return false
    const broken = b.takeBroken()
    if (!broken.length) return false
    this.opts.onShipIntent?.({ kind: 'damage', id, blocks: broken })
    const at = { x: b.x, y: b.y, z: b.z }
    this.shipLayer.debris(id, broken, this.terrain().gravity(at.x, at.y, at.z, { x: 0, y: 0, z: 0 }))
    this.crashes++
    const d = this.shipLayer.design(this.shipLayer.ships().find((s) => s.id === id)?.design ?? '')
    const cockpit = d?.blocks.findIndex((x) => this.shipLayer.blocks()[x.type]?.does === 'seat') ?? -1
    this.hint.textContent = `Crunch: ${broken.length} block${broken.length === 1 ? '' : 's'} broken. Place them again from the outline.`
    if (broken.includes(cockpit)) {
      // thrown out: the server already seats nobody, so no flight is sent
      const out = this.shipLayer.exitPoint()
      this.shipLayer.leave()
      if (this.walker && out) {
        this.walker.pos = { ...out }
        this.walker.vel = { x: 0, y: 0, z: 0 }
      }
      this.hint.textContent = 'The cockpit is smashed and you are thrown clear. Place it again from the outline.'
      return true
    }
    setTimeout(() => this.updateHint(), 2500)
    return false
  }
  private crashes = 0

  // The helm from the keys and mouse: the mouse turns at a rate
  private helm(): Helm {
    const input = this.input
    if (!input.locked) return IDLE_HELM
    const k = (code: string) => (input.isDown(code) ? 1 : 0)
    const { dx, dy } = input.takeMouse()
    const c = (v: number) => Math.max(-1, Math.min(1, v))
    return {
      forward: k('KeyW') - k('KeyS'),
      right: k('KeyD') - k('KeyA'),
      up: k('Space') - k('KeyC') - k('ControlLeft'),
      yaw: c(dx * 0.08),
      pitch: c(-dy * 0.08),
      roll: k('KeyE') - k('KeyQ'),
    }
  }

  private stepPilot(dt: number): void {
    const input = this.input
    if (input.locked && input.pressed('KeyF')) {
      this.leaveSeat()
      return
    }
    if (input.locked && input.pressed('KeyM')) this.jump()
    if (input.locked && input.pressed('KeyP')) {
      this.park()
      return
    }
    this.lastHelm = this.helm()
    this.shipLayer.step(dt, this.lastHelm)
    if (this.crashed()) return
    this.packTick -= dt
    if (this.packTick <= 0) {
      this.packTick = 0.2
      this.drawPack()
      // V41: show P to park as the ship comes over a free bay floor
      const park = this.parkHint()
      if (park !== this.lastParkHint) {
        this.lastParkHint = park
        this.updateHint()
      }
    }
    this.flyTick -= dt
    if (this.flyTick <= 0) {
      this.flyTick = 0.25
      this.sendFly(true)
    }
    const c = this.shipLayer.chase()
    if (c) {
      const cam = this.fly.camera
      cam.position.set(c.eye.x, c.eye.y, c.eye.z)
      cam.up.set(c.up.x, c.up.y, c.up.z)
      cam.lookAt(c.look.x, c.look.y, c.look.z)
      this.fly.position.copy(cam.position)
    }
  }

  // What the world is made of: the game's ships, buildings, blocks and jobs,
  // and the world itself
  setPackage(p: WorldPackage | null): void {
    this.shipLayer.setDesigns(Object.values(p?.designs ?? {}), p?.blocks ?? {})
    this.contractList = contractList(p)
    this.making = new Making(p)
    this.world.setGround(groundOf(p, this.making.veins))
    this.setLand(p)
    this.drawPack()
    this.updateHint()
    if (this.contracts.open) this.openContracts()
    if (this.mode === 'walk') this.arrive()
  }

  // What is in the world, made again where the game says otherwise than before
  private setLand(p: WorldPackage | null): void {
    const was = this.land
    const now = p?.world ?? {}
    const same = (a: unknown, b: unknown) => JSON.stringify(a) === JSON.stringify(b)
    this.land = now
    this.known ||= !!p
    if (!same(was.planet, now.planet)) {
      this.globe = globeOf(now.planet)
      this.buildPlanet()
      for (const c of this.crops.values()) c.group.quaternion.setFromUnitVectors(new THREE.Vector3(0, 1, 0), this.planetUp(c.state))
    }
    if (!same([was.herd, was.planet], [now.herd, now.planet])) this.buildHerd()
    const wreck = now.wrecks && p?.designs?.[now.wrecks.design]
    if (!same([was.wrecks, this.wreckOf], [now.wrecks, wreck])) {
      this.wreckOf = wreck
      this.wrecks = []
      this.wreckGroup.clear()
    }
    if (!same(was.surge, now.surge)) {
      this.endSurge()
      this.surgeIndex = -1
      if (this.surgeHud) this.surgeHud.style.display = 'none'
    }
    this.cropsGroup.visible = !!now.crop
    if (!now.outpost) this.outpostPlaced = false
    this.growCrops()
  }
  private wreckOf: ShipDesign | undefined

  // What a ship is called in a sentence
  private nameOf(s: ShipState): string {
    return nameOf(this.shipLayer.design, s.design)
  }

  // The world's ships from the server
  setShips(ships: readonly ShipState[]): void {
    this.shipLayer.setShips(ships)
    this.followCrew(ships)
    // Someone else took the seat (or the ship is gone): stand up
    const id = this.shipLayer.pilotOf
    if (id) {
      const st = ships.find((s) => s.id === id)
      if (!st || (st.pilot && st.pilot !== (this.opts.userId ?? ''))) this.leaveSeat()
    }
  }

  // Starts a ship of a design a few metres ahead, on the ground, facing
  // the way the player faces; gives its id, or null without a design
  startShip(design: string): string | null {
    const d = this.shipLayer.design(design)
    if (!d) return null
    const t = this.terrain()
    const w = this.walker
    const f = w ? w.forward : (({ x, y, z }) => ({ x, y, z }))(this.fly.forward())
    const from = w ? w.pos : (({ x, y, z }) => ({ x, y, z }))(this.fly.position)
    const ahead = { x: from.x + f.x * 7, y: from.y + f.y * 7, z: from.z + f.z * 7 }
    const g = t.gravity(ahead.x, ahead.y, ahead.z, { x: 0, y: 0, z: 0 })
    const gl = Math.hypot(g.x, g.y, g.z) || 1
    const up = { x: -g.x / gl, y: -g.y / gl, z: -g.z / gl }
    const lift = { x: ahead.x + up.x * 20, y: ahead.y + up.y * 20, z: ahead.z + up.z * 20 }
    // V34: a chip ship is laid out on a finished bay floor near, standing on its deck
    let bay: ShipState | null = null
    if (d.needsBay) {
      bay = bayNear(ahead, this.shipLayer.ships(), this.shipLayer.design) ?? bayNear(from, this.shipLayer.ships(), this.shipLayer.design)
      if (!bay) {
        this.flashHint('A ship from a design chip is hand-built on a finished bay floor: lay one out and stand by it')
        return null
      }
    }
    const ground = bay ? { x: bay.x + up.x * BAY_TOP, y: bay.y + up.y * BAY_TOP, z: bay.z + up.z * BAY_TOP } : (surfaceBelow(t, lift, 80) ?? ahead)
    // its lowest blocks are one below block 0 0 0: stand them on the ground;
    // the pad's and the bay floor's lowest blocks are block 0 0 0's
    const lift0 = d.can?.pad || d.can?.bay ? 0.55 : 2.05
    const at = { x: ground.x + up.x * lift0, y: ground.y + up.y * lift0, z: ground.z + up.z * lift0 }
    const q = lookQuat(f, up)
    const id = 's' + Date.now().toString(36) + Math.floor(Math.random() * 1296).toString(36)
    const r = (v: number) => Math.round(v * 1000) / 1000
    this.opts.onShipIntent?.({ kind: 'start', id, design, x: r(at.x), y: r(at.y), z: r(at.z), q: q.map((c) => Math.round(c * 1e5) / 1e5) as Quat, ...(bay ? { bay: bay.id } : {}) })
    return id
  }

  private sendEdit(kind: EditKind, at: THREE.Vector3): void {
    // A fill sits on the surface; a dig is centred a little above it, so a
    // click carves a bowl rather than a buried bubble (up being away from
    // the pull of the body it is on)
    const { centre, radius } = this.editCentre(kind, at)
    this.sendEditAt(kind, centre, radius, this.world.contentsOf(centre.x, centre.y, centre.z, radius))
  }

  private sendEditAt(kind: EditKind, c: THREE.Vector3, radius: number, has: Contents & { empty: number }): void {
    const r2 = (v: number) => Math.round(v * 100) / 100
    this.sentAt.push(performance.now())
    if (this.sentAt.length > 64) this.sentAt.shift()
    this.opts.onEditIntent?.({
      kind,
      x: c.x,
      y: c.y,
      z: c.z,
      radius,
      ...(kind === 'dig' ? { took: { dust: r2(has.dust), rock: r2(has.rock), ...(has.ore > 0 ? { ore: r2(has.ore) } : {}), ...(mineralsIn(has).total > 0 ? { minerals: Object.fromEntries(Object.entries(has.minerals ?? {}).map(([k, v]) => [k, r2(v)])) } : {}) } } : { needs: r2(has.empty) }),
    })
  }

  private lastFrame = performance.now()
  private render(alpha: number): void {
    if (this.mode === 'fly' && !this.shipLayer.pilotOf && !this.riding) this.fly.apply(alpha)
    const now = performance.now()
    this.shipLayer.frame(Math.min(0.1, (now - this.lastFrame) / 1000))
    this.placeOutpost()
    this.placeRider()
    if (now - this.journalAt > 500) {
      this.journalAt = now
      this.drawJournal()
      this.growCrops()
    }
    this.stepSky()
    this.outpost.blink(now / 1000)
    this.lastFrame = now
    this.world.update(this.fly.camera.position)
    if (this.brushHit) {
      this.brush.visible = true
      this.brush.position.copy(this.brushHit)
      this.brush.scale.setScalar(this.brushRadius)
      ;(this.brush.material as THREE.MeshBasicNodeMaterial).color.set(this.brushKind === 'fill' ? 0x66bb6a : 0xff7043)
    } else {
      this.brush.visible = false
    }
    this.placeRemoteLabels()
    this.renderer.render(this.scene, this.fly.camera)
    this.reportCamera()
    if (this.overlay) this.updateOverlay()
  }

  private cameraTick = 0
  private reportCamera(): void {
    const now = performance.now()
    if (!this.opts.onCameraMove || now - this.cameraTick < 100) return
    const p = this.fly.position
    let yaw = this.fly.yaw
    let pitch = this.fly.pitch
    if (this.walker) {
      const l = this.walker.look()
      yaw = Math.atan2(-l.x, -l.z)
      pitch = Math.asin(Math.max(-1, Math.min(1, l.y)))
    }
    const c: CameraState = { x: round(p.x), y: round(p.y), z: round(p.z), yaw: round(yaw, 3), pitch: round(pitch, 3) }
    const l = this.lastCamera
    if (l && l.x === c.x && l.y === c.y && l.z === c.z && l.yaw === c.yaw && l.pitch === c.pitch) return
    this.cameraTick = now
    this.lastCamera = c
    this.opts.onCameraMove(c)
  }

  private updateOverlay(): void {
    const s = this.stats()
    const o = this.overlay as StatsOverlay
    o.set('backend', s.backend)
    o.set('fps', `${s.fps}  frame ${s.frameMs.toFixed(1)} ms  worst ${s.worstMs.toFixed(0)} ms  cpu ${s.workMs.toFixed(1)} ms`)
    o.set('draw', `${s.drawCalls} calls  ${(s.triangles / 1000).toFixed(0)}k tris`)
    o.set('chunks', `${s.chunksMeshed}/${s.chunksLoaded} meshed  ${s.queued} queued`)
    o.set('worker', `sample ${s.sampleMs.toFixed(1)} ms  mesh ${s.meshMs.toFixed(1)} ms per chunk`)
    o.set('memory', `mesh ${s.meshMB.toFixed(1)} MB${s.heapMB !== null ? `  heap ${s.heapMB.toFixed(0)} MB` : ''}`)
    o.set('load', s.firstLoadMs !== null ? `${(s.firstLoadMs / 1000).toFixed(2)} s to mesh the view` : 'loading…')
    o.set('edits', `${s.edits}${s.editRoundTripMs !== null ? `  round trip ${s.editRoundTripMs.toFixed(0)} ms` : ''}`)
  }

  // --- The host's side ---

  setParams(params: MoonParams): void {
    this.world.setParams(params)
  }

  setEdits(edits: readonly VoxelEdit[]): void {
    this.world.setEdits(edits)
  }

  // New edits from the server. mine counts those this viewport asked for,
  // to measure the round trip from the click to the edit coming back.
  addEdits(edits: readonly VoxelEdit[], mine = 0): void {
    for (let i = 0; i < mine; i++) {
      const t = this.sentAt.shift()
      if (t !== undefined) this.editRoundTripMs = performance.now() - t
    }
    this.world.addEdits(edits)
  }

  setRemoteCameras(cams: readonly RemoteCamera[]): void {
    const keep = new Set(cams.map((c) => c.id))
    for (const [id, r] of this.remotes) {
      if (keep.has(id)) continue
      this.scene.remove(r.mesh)
      r.mesh.geometry.dispose()
      r.label.remove()
      this.remotes.delete(id)
    }
    for (const c of cams) {
      let r = this.remotes.get(c.id)
      if (!r) {
        const mesh = new THREE.Mesh(new THREE.ConeGeometry(0.8, 2.2, 12), new THREE.MeshBasicNodeMaterial({ color: c.color }))
        const label = document.createElement('div')
        label.style.cssText =
          'position:absolute;transform:translate(-50%,-130%);padding:1px 6px;border-radius:3px;font:12px system-ui,sans-serif;' +
          `color:#fff;background:${c.color};pointer-events:none;white-space:nowrap;z-index:2`
        this.container.appendChild(label)
        this.scene.add(mesh)
        r = { mesh, label, state: c }
        this.remotes.set(c.id, r)
      }
      r.state = c
      r.label.textContent = c.name
      r.mesh.position.set(c.x, c.y, c.z)
      // Point the cone along the camera's view
      const f = new THREE.Vector3(-Math.sin(c.yaw) * Math.cos(c.pitch), Math.sin(c.pitch), -Math.cos(c.yaw) * Math.cos(c.pitch))
      r.mesh.quaternion.setFromUnitVectors(new THREE.Vector3(0, -1, 0), f.negate())
    }
  }

  private placeRemoteLabels(): void {
    const w = this.renderer.canvas.clientWidth
    const h = this.renderer.canvas.clientHeight
    const v = new THREE.Vector3()
    for (const r of this.remotes.values()) {
      v.copy(r.mesh.position).project(this.fly.camera)
      const visible = v.z < 1 && Math.abs(v.x) <= 1.1 && Math.abs(v.y) <= 1.1
      r.label.style.display = visible ? 'block' : 'none'
      if (visible) {
        r.label.style.left = `${((v.x + 1) / 2) * w}px`
        r.label.style.top = `${((1 - v.y) / 2) * h}px`
      }
    }
  }

  cameraState(): CameraState {
    const p = this.fly.position
    return { x: p.x, y: p.y, z: p.z, yaw: this.fly.yaw, pitch: this.fly.pitch }
  }

  setCamera(c: CameraState): void {
    this.fly.position.set(c.x, c.y, c.z)
    this.fly.yaw = c.yaw
    this.fly.pitch = c.pitch
    this.fly.lookFrom(this.fly.position.clone(), this.fly.position.clone().add(this.fly.forward()))
  }

  // A PNG data URL of the current view, rendered now
  screenshot(): string {
    this.renderer.render(this.scene, this.fly.camera)
    return this.renderer.screenshot()
  }

  stats(): ViewportStats {
    const l = this.loop.stats()
    const w = this.world.stats()
    const info = this.renderer.info()
    const mem = (performance as unknown as { memory?: { usedJSHeapSize: number } }).memory
    return {
      backend: this.renderer.backend,
      fps: l.fps,
      frameMs: l.frameMs,
      worstMs: l.worstMs,
      workMs: l.workMs,
      drawCalls: info.drawCalls,
      triangles: info.triangles,
      chunksLoaded: w.loaded,
      chunksMeshed: w.meshed,
      queued: w.queued + w.inFlight,
      sampleMs: w.sampleMs,
      meshMs: w.meshMs,
      meshMB: w.meshBytes / 1048576,
      heapMB: mem ? mem.usedJSHeapSize / 1048576 : null,
      firstLoadMs: w.firstFullLoadMs,
      edits: w.edits,
      editRoundTripMs: this.editRoundTripMs,
      mode: this.mode,
      grounded: this.walker?.grounded ?? false,
      thrustPack: this.walker?.thrustPack ?? false,
      gravity: this.walker ? Math.hypot(this.walker.gravity.x, this.walker.gravity.y, this.walker.gravity.z) : 0,
      speed: this.shipLayer.body
        ? Math.hypot(this.shipLayer.body.v.x, this.shipLayer.body.v.y, this.shipLayer.body.v.z)
        : this.walker
          ? Math.hypot(this.walker.vel.x, this.walker.vel.y, this.walker.vel.z)
          : 0,
      ships: this.shipLayer.ships().length,
      crashes: this.crashes,
      piloting: this.shipLayer.pilotOf,
      outpost: this.contracts.open,
      levels: { ...(this.progress?.levels ?? {}) },
      crew: this.riding,
      firstHour: this.journalSteps().filter((x) => x.done).map((x) => x.id),
      landing: this.pod.falling,
      crops: this.crops.size,
      air: Math.round(this.airDepth * 100) / 100,
      needs: this.placed && this.walker ? rounded(this.needs) : null,
      breathable: this.breathable,
      blackouts: this.blackouts,
      grazers: this.herd.filter((h) => h.model.visible).length,
      fishing: this.fishing.state,
    }
  }

  dispose(): void {
    if (this.mode === 'walk' && !this.shipLayer.pilotOf && !this.riding) this.saveStand()
    this.loop.stop()
    this.surgeHud?.remove()
    this.renderer.canvas.removeEventListener('click', this.onCanvasClick)
    document.removeEventListener('pointerlockchange', this.onLockChange)
    this.input.dispose()
    this.world.dispose()
    this.shipLayer.dispose()
    this.contracts.dispose()
    this.journal.dispose()
    this.setRemoteCameras([])
    this.overlay?.dispose()
    this.crosshair.remove()
    this.workRing.remove()
    this.workLabel.remove()
    this.hint.remove()
    this.pack.remove()
    this.renderer.canvas.remove()
    this.renderer.dispose()
  }
}

function round(v: number, places = 2): number {
  const f = 10 ** places
  return Math.round(v * f) / f
}

// A crop: a few stalks with heads, green until ripe, then gold
function cropModel(): THREE.Group {
  const g = new THREE.Group()
  const mat = new THREE.MeshStandardNodeMaterial({ color: 0x6f9a3c, roughness: 0.9 })
  for (let i = 0; i < 5; i++) {
    const a = (i / 5) * Math.PI * 2
    const stalk = new THREE.Mesh(new THREE.CylinderGeometry(0.02, 0.03, 0.9, 5), mat)
    stalk.position.set(Math.cos(a) * 0.12, 0.45, Math.sin(a) * 0.12)
    stalk.rotation.set(Math.sin(a) * 0.12, 0, Math.cos(a) * 0.12)
    const head = new THREE.Mesh(new THREE.CylinderGeometry(0.04, 0.03, 0.22, 5), mat)
    head.position.set(Math.cos(a) * 0.17, 0.98, Math.sin(a) * 0.17)
    g.add(stalk, head)
  }
  return g
}

// So many of something in words: one ration, three rations
function counted(n: number, what: string): string {
  return `${['no', 'one', 'two', 'three', 'four', 'five', 'six', 'seven', 'eight', 'nine', 'ten'][n] ?? n} ${what}${n === 1 ? '' : 's'}`
}

function round2(v: number): number {
  return Math.round(v * 100) / 100
}
