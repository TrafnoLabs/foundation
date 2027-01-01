import * as THREE from 'three/webgpu'
import { OrbitCamera } from '../camera/OrbitCamera.ts'
import { Loop } from '../core/Loop.ts'
import { StatsOverlay } from '../debug/StatsOverlay.ts'
import { Input } from '../input/Input.ts'
import { codeOf, Keys, type ActionId, type ContextId, type OwnKeys } from '../input/Keys.ts'
import { KeysButton, KeysPage } from '../input/KeysPage.ts'
import { Pace } from '../render/Pace.ts'
import { Renderer } from '../render/Renderer.ts'
import { WalkGrid, type Point } from '../nav/WalkGrid.ts'
import { moonLight, moons, type MoonPhase } from '../sky/Moons.ts'
import { Combat, HERO_HP, WEAPONS, type CombatEvent, type CreatureKind, type Skills, type Stance } from '../combat/Combat.ts'
import { CombatHud } from '../combat/CombatHud.ts'
import { HearthNight, WATCHER_HP } from '../defence/HearthNight.ts'
import { NightHud } from '../defence/NightHud.ts'
import { whistle } from '../defence/Whistle.ts'
import { DialoguePanel } from './DialoguePanel.ts'
import { Lore, type Knows, type Learned } from '../story/Lore.ts'
import { MapPage, timeText } from '../story/MapPage.ts'
import { PeoplePage } from '../story/PeoplePage.ts'
import { journey, pinOf } from '../story/WorldMap.ts'
import { StepsPanel } from '../objectives/Steps.ts'
import { JournalScene } from '../story/Journal.ts'
import { nextGreaterFull, nextLesserFull, nextNoMoon, type CardDef, type NightDef, type PagesDef, type Rules } from '../story/Rules.ts'
import { edgePoint, SensesLayer, senseCues, spread, type Source } from '../story/Senses.ts'
import { showHerbal } from '../story/Herbal.ts'
import { howl } from '../story/Howl.ts'
import { wordsOf, type Say, type WordScene } from '../story/Words.ts'
import { dialogueNow, fill, holds, Story, type StoryPackage } from '../story/Package.ts'
import { condition, type StoryState } from '../story/Condition.ts'
import { aching, cookWith, drawCard, showCard, spendWith, together, type Effect } from '../story/DayCard.ts'
import { showDream } from '../story/Remember.ts'
import { companionStep } from '../story/Companion.ts'
import { FIND_REACH, Ground, type Play, type Thing } from '../story/Ground.ts'
import { isArea, type Deed, type P, type PlaceDef, type Saying } from '../story/Places.ts'
import { GameFiles } from '../story/Files.ts'
import { buildParts, dispose, glowAt } from '../story/Props.ts'
import { waitForNewMoon } from '../story/NewMoon.ts'
import { clarity, ReadingScene } from '../story/Reading.ts'
import { after, arrived, canSleep, clockStart, clockText, dayOf, isDay, nightOf, showAlmanac, sleep, stepClock, type Clock } from '../story/Clock.ts'
import { BodyHud, breathe, BreathPrompt, humPool, rounded as roundBody, showCooking, stepBody, type Body } from '../story/Hum.ts'
import { levelled } from './Ground.ts'
import { entryOf } from './Entry.ts'
import { EYES, Eyes, Gaze } from './Eyes.ts'
import { fitted, LandGround, MOST_DABS, shape, type Brush, type Land, type Stroke } from './Land.ts'
import type { Laid } from './GroundMap.ts'
import { drawLand, putOnLand, type LandLook } from './LandMesh.ts'
import type { Lamp } from './LightMap.ts'
import { weather } from './Look.ts'
import { Scenery, type Standing } from './Scenery.ts'
import { airAt, between, Falling, fogReach, lookOf, usual, type Look } from './Air.ts'
import { ashPile, buildModel, CharacterModel, interiorCeiling, interiorShell } from './Models.ts'
import { material } from './Parts.ts'
import { drawPhase, Sky } from './Sky.ts'
import { Things } from './Things.ts'
import { fit, pieceOf, turned, type AreaDef, type Dialogue, type Npc, type PieceSet, type Placement } from './PieceSet.ts'

// What the editor asks for; the host sends it to the server, which decides
export type AreaIntent =
  | { kind: 'place'; piece: string; x: number; z: number; rot: number }
  | { kind: 'move'; id: string; x?: number; z?: number; rot?: number }
  | { kind: 'remove'; id: string }
  // people, in metres
  | { kind: 'placeNpc'; npcKind: string; x: number; z: number }
  | { kind: 'moveNpc'; id: string; x: number; z: number }
  | { kind: 'removeNpc'; id: string }
  // the game's own models, in metres and radians
  | { kind: 'placeThing'; model: string; x: number; z: number; facing: number }
  | { kind: 'moveThing'; id: string; x?: number; z?: number; facing?: number }
  | { kind: 'removeThing'; id: string }
  // the land, by a drag over it
  | ({ kind: 'shape' } & Stroke)

// Where this viewport's person is: the cell under the pointer, the piece
// in hand and its turn, the selected placement and the camera
export interface AreaCursor {
  x: number | null
  z: number | null
  piece?: string
  rot?: number
  selected?: string
  thing?: string // the game's own model selected
  camera: { x: number; z: number; yaw: number; pitch: number; distance: number }
}

export interface RemoteCursor extends AreaCursor {
  id: string
  name: string
  color: string
}

export type { Brush, Land, LandTool } from './Land.ts'

export type Lighting = 'day' | 'night'

type Door = { id: string; link: string; at: Point }
type LookedAt = { kind: 'foe' | 'talk'; id: string } | { kind: 'door'; id: string; door: Door }

export interface AreaViewportOptions {
  set: PieceSet
  area: AreaDef
  onIntent?: (i: AreaIntent) => void
  // A placement refused before it was sent, with why
  onRefused?: (message: string) => void
  // At most 10 times a second while the cursor or camera moves
  onCursor?: (c: AreaCursor) => void
  // The piece in hand or the selection changed (Escape, a click)
  onToolChange?: (t: { piece: string | null; rot: number; selected: string | null; brush: Brush | null }) => void
  // Fetches a file of the game by its hash (game.package's assets)
  openFile?: (sha256: string) => Promise<ArrayBuffer>
  forceWebGL?: boolean
  stats?: boolean
  lighting?: Lighting
  // The calendar night, which sets the moons' phases (default 11)
  night?: number
  // Play: the character walked through a linked door; the host
  // fetches the area it leads to and gives it back with travel()
  onTravel?: (area: string) => void
  // The story's foretold night has come: the host starts the night of hearth defence at a house
  onStoryNight?: () => void
  // A person was selected in the editor (null: none)
  onNpcSelect?: (id: string | null) => void
  // One of the game's models standing here was selected, or put in hand
  onThingSelect?: (t: { id: string | null; model: string | null }) => void
  // The weapon in hand in play (WEAPONS: sword, pitchfork) and the character's skills
  weapon?: string
  skills?: Skills
  // The player's own keys, and what the host does when they change one
  keys?: OwnKeys
  onKeys?: (own: OwnKeys) => void
  // A step of the story reached (step empty: only the place, saved
  // now and then); the host sends it as game.reachStory to the story's area.
  // Item and spot, a herb gathered
  onStory?: (s: { step: string; area: string; x: number; z: number; item?: string; spot?: string; use?: string; told?: string; body?: Body; clock?: Clock; knows?: Learned }) => void
}

// A player's place in a story as the server keeps it (game.story)
export interface StoryPlace {
  done: Record<string, boolean>
  last?: string
  area?: string
  at?: [number, number]
  // Herbs gathered, and the spots they came from
  items?: Record<string, number>
  picked?: Record<string, boolean>
  // The Hum, Chill and Hunger when last saved
  body?: Body
  // The story's day and hour when last saved
  clock?: Clock
  // what the player told somebody after a reading
  told?: string
  // what they learned of the world
  knows?: Knows
}

// A beginner's skills, for a host that gives none
export const STARTING_SKILLS: Skills = { blade: 2, polearm: 1, reading: 1 }

export type Sight = 'above' | 'entered'

export interface AreaStats {
  backend: string
  fps: number
  frameMs: number
  share: number // of the full resolution it is drawn with, each way
  worstMs: number
  drawCalls: number
  triangles: number
  pieces: number
  things: number
  air: { shown: number; haze: number; falling: number; bright: number } // which entry of its air is seen, and what it does
  lights: number
  heapMB: number | null
  // Playing: the character on the area
  playing: boolean
  // Seen through the character's eyes, and who or what they rest on
  eyes: { yaw: number; pitch: number; on: string } | null
  // How long the walk grid took to build from the pieces, last time
  navMs: number
  // The area shown (another while play has gone through a door), the people in it and the talk
  areaShown: string
  npcs: number
  talking: { dialogue: string; node: string } | null
  // The fight in play, if the area holds foes
  combat: { hp: number; stance: Stance; weapon: string; foes: number; alive: number; over: 'won' | 'fallen' | null; target: string | null } | null
  // A night of hearth defence
  hearth: { house: string; time: number; left: number; watcherHp: number; barrel: boolean; inside: number; outcome: 'held' | 'taken' | null; signals: number[] } | null
  // The story: its area, the steps done and the next, and the card drawn
  story: { area: string; done: string[]; next: string | null; card: string | null; items: Record<string, number> } | null
}

const GOOD = 0x4caf50
const BAD = 0xe53935
const SELECT = 0xffd54f
const EDGE_COLORS: Record<string, number> = { road: 0xff9800, grass: 0x8bc34a }
// Where the lights of the sky stand
const DIRECTIONS = {
  sun: new THREE.Vector3(0.7, 0.66, 0.42).normalize(),
  greater: new THREE.Vector3(-0.6, 0.8, -0.2).normalize(),
  lesser: new THREE.Vector3(0.3, 0.9, -0.7).normalize(),
}
const ROOM = new THREE.Color(0x8a6244)
const BREEZE = new THREE.Vector2(0.35, 0.12) // where nothing is said of the wind
const AIM = { foe: [14, 0.8], talk: [10, 0.7], door: [9, 1.5] } as const // how far off each can be looked at, and half its width, in metres
const AIR_TURNS = 4 // seconds one light takes to become the next in play

// A viewport onto a story game area: the renderer, the
// loop, a top-down orbit camera, the grid and the placed pieces, a piece
// in hand with its footprint preview (green when it fits, red when it does
// not, with its edges marked), selection, others' cursors, and day or
// night lighting. It knows nothing of React or the live connection: the
// host sends its intents as commands and gives it the area back.
export class AreaViewport {
  readonly orbit = new OrbitCamera()
  readonly scene = new THREE.Scene()
  private readonly loop: Loop
  private readonly input: Input
  // Which key does what, and the page to change it
  readonly keys: Keys
  private readonly keysPage: KeysPage
  private readonly keysButton: KeysButton
  // The character's eyes, what they rest on, and what is seen only from there
  private readonly eyes = new Eyes()
  private readonly gaze: Gaze
  private looked: LookedAt | null = null
  private lookTick = 0
  private sky: Sky | null = null
  private readonly ceiling = new THREE.Group()
  private faces: Point | null = null // who the player talks with
  private striding = false // walking by the keys
  private wasBusy = false
  private relock = false // the mouse was caught before something was opened
  private pressedAt: Point | null = null
  private readonly overlay: StatsOverlay | null
  private readonly container: HTMLElement
  private readonly renderer: Renderer
  private readonly opts: AreaViewportOptions
  private set: PieceSet
  private area: AreaDef
  private readonly pieces = new Map<string, { key: string; group: THREE.Group; laid: Laid[] }>()
  // What stands still as it is drawn: the pieces are not in the scene themselves
  private readonly scenery = new Scenery()
  private readonly pace = new Pace()
  private lamps: Lamp[] = []
  private readonly grid = new THREE.Group()
  private readonly ground: THREE.Mesh // about a room or a piece of land
  private readonly preview = new THREE.Group()
  private readonly selection: THREE.LineSegments
  private readonly remotes = new Map<string, { group: THREE.Group; label: HTMLDivElement; key: string }>()
  private readonly hint: HTMLDivElement
  private readonly raycaster = new THREE.Raycaster()
  private readonly plane = new THREE.Plane(new THREE.Vector3(0, 1, 0), 0)
  // The land as it is walked on, none where the area is flat, and what is
  // drawn of it; the brush that shapes it, the drag under way and, until the
  // server has it, the land as that drag leaves it
  private land: LandGround | null = null
  private landKey = ''
  private landDrawn = ''
  private look: LandLook | null = null
  private readonly landGroup = new THREE.Group()
  private brush: Brush | null = null
  private readonly brushRing: THREE.Line
  private stroke: { is: Stroke; land: Land; to: number | undefined; done: number; sent: number } | null = null
  private wasDown = false
  private tool: string | null = null
  private rot = 0
  private selected: string | null = null
  private hover: { x: number; z: number } | null = null
  private previewKey = ''
  private cursorTick = 0
  private lastCursor = ''
  private lighting: Lighting
  private readonly sun = new THREE.DirectionalLight(0xfff1dc, 2.4)
  private readonly greaterMoon = new THREE.DirectionalLight(0xe8e2d4, 0.0)
  private readonly lesserMoon = new THREE.DirectionalLight(0xb8c8ff, 0.0)
  // The light and weather as they are drawn, what they are changing from and
  // how much of that is done, and the entry shown for whoever edits it
  private readonly falling = new Falling()
  private lit: Look = usual(false)
  private lookWas: Look | null = null
  private turned = 1
  private airNow = ''
  private readonly shadowAt = new THREE.Vector3()
  private airTick = 0
  private airShown: number | null = null
  private readonly fog = new THREE.Fog(0x9fb6cf, 100, 1000)
  private fogUsual: [number, number] = [100, 1000]
  private pointLights = 0
  // the last frame's draw calls and triangles (the renderer resets them each frame)
  private lastInfo = { drawCalls: 0, triangles: 0 }
  private night: number
  private moonHud: HTMLDivElement | null = null
  // Play: the character, where it may walk and the path it follows
  private playing = false
  private walk: WalkGrid | null = null
  private navMs = 0
  private character: CharacterModel | null = null
  private path: Point[] = []
  private stride = 0
  private moving = 0
  private readonly marker: THREE.Mesh
  private editCamera: { target: THREE.Vector3; yaw: number; pitch: number; distance: number } | null = null
  // An interior's floor and walls, the people, the talk, and the area
  // being edited while play has gone through a door into another
  private readonly shell = new THREE.Group()
  private readonly ghost = new THREE.Group() // the model in hand
  private readonly npcs = new Map<string, { key: string; model: CharacterModel; label: HTMLDivElement }>()
  private npcTool: string | null = null
  // The game's own models standing here: the one in hand and its turn, the
  // one selected, and one being dragged
  private readonly stood: Things
  private thingTool: string | null = null
  private thingFacing = Math.PI
  private thingGhost = ''
  private selectedThing: string | null = null
  private drag: { id: string; dx: number; dz: number; x: number; z: number; moved: boolean } | null = null
  private selectedNpc: string | null = null
  private dialogues: Readonly<Record<string, Dialogue>> = {}
  private readonly talk: DialoguePanel
  private arrival: { kind: 'talk'; id: string } | { kind: 'travel'; area: string } | null = null
  private home: { area: AreaDef; set: PieceSet } | null = null
  // The fight, its panel, the foes' ash and where the character was last sent toward its target
  private combat: Combat | null = null
  private hearth: HearthNight | null = null
  private hearthSignals: number[] = []
  private readonly nightHud: NightHud
  private readonly hud: CombatHud
  private readonly ash = new THREE.Group()
  private weapon: string
  private skills: Skills
  private approachTick = 0
  private loopTime = 0
  // The story being played: its area, the steps done, the marks the
  // raid left, where to stand after resuming in another area, the door last
  // taken, the last place saved and the card drawn
  private story: { area: string; done: Record<string, boolean>; card: string | null; items: Record<string, number>; picked: Record<string, boolean>; body: Body; clock: Clock; told: string } | null = null
  // what the story is, as data: its steps, texts, items and dialogues
  private book: Story | null = null
  private pack: StoryPackage | null = null // as it was given, its keys not filled in
  private almanacEl: HTMLDivElement | null = null
  private storyDay: boolean | null = null // the light the clock last set
  private slept = false
  // The Hum, Chill and Hunger, stillness and the hearth's cooking
  private bodyHud!: BodyHud
  private breath!: BreathPrompt
  private cooking: HTMLDivElement | null = null
  // the reading for somebody while it is shown
  reading: ReadingScene | null = null
  private wasNearHearth = false
  private bodySaved: Body | null = null
  private herbal: HTMLDivElement | null = null
  private journal: JournalScene | null = null // The notes
  // What the player has learned of the world, and its page (forge 394b-4)
  private lore: Lore | null = null
  private loreTick = 0
  private readonly people: PeoplePage
  private readonly map: MapPage
  private senses: SensesLayer | null = null // The smells and sounds at the screen's edge
  private focus = false // F held
  private readonly storyPanel: StepsPanel
  // What the story has set in the area, by key, and the places there (forge 393b-3)
  private readonly things = new THREE.Group()
  private readonly files: GameFiles
  private readonly drawn = new Map<string, THREE.Object3D[]>()
  private known: Ground | null = null
  private readonly near = new Set<string>() // the places the character is at
  private readonly begun = new Set<string>() // what has been said to have begun
  private readonly seen = new Set<string>() // finds looked at
  private telling = false // a place's captions or pages are being shown
  private offer = '' // what resting here does, for the hint
  private dreamt: string | null = null // The pages a dish drunk will bring the next sleep
  private resumeAt: { area: string; at: Point } | null = null
  private via = ''
  private talkingWith = ''
  private welcomed = false // the story's welcome said this session
  // The first companion, walking with the character once joined
  private companion: { model: CharacterModel; at: { x: number; z: number }; cooldown: number } | null = null
  private ateHot = false // Something hot eaten since the last sleep (a warm night heals a dream wound)
  private saved = { x: 0, z: 0, t: 0 }
  private readonly caption: HTMLDivElement

  private constructor(container: HTMLElement, renderer: Renderer, opts: AreaViewportOptions) {
    this.container = container
    this.renderer = renderer
    this.opts = opts
    this.set = opts.set
    this.area = opts.area
    this.files = new GameFiles(opts.openFile)
    this.stood = new Things(this.files, () => this.syncPieces())
    this.lighting = opts.lighting ?? 'day'
    this.night = opts.night ?? 11
    const canvas = renderer.canvas
    canvas.tabIndex = 0
    renderer.three.shadowMap.enabled = true
    renderer.three.shadowMap.type = THREE.PCFShadowMap
    // as film takes light: what is bright pales slowly instead of being cut off
    renderer.three.toneMapping = THREE.ACESFilmicToneMapping
    this.input = new Input(canvas)
    this.keys = new Keys(opts.keys)
    this.keys.onChange = (own) => {
      this.keysChanged()
      opts.onKeys?.(own)
    }
    this.orbit.keys = this.keys
    this.keysPage = new KeysPage(container, this.keys)
    this.keysButton = new KeysButton(container, () => this.keysPage.toggle())
    this.gaze = new Gaze(container)
    this.ceiling.visible = false
    this.scene.add(this.ceiling)
    renderer.track(this.orbit.camera)

    this.ground = new THREE.Mesh(new THREE.PlaneGeometry(1, 1), material(0x2c3424))
    this.ground.rotation.x = -Math.PI / 2
    this.ground.position.y = -0.32
    this.ground.receiveShadow = true
    this.scene.add(this.ground, this.grid, this.scenery.group, this.preview, this.landGroup, this.stood.group)
    for (const l of [this.sun, this.greaterMoon, this.lesserMoon]) {
      l.shadow.mapSize.set(2048, 2048)
      l.shadow.bias = -0.0004
      l.shadow.normalBias = 0.04
      this.scene.add(l, l.target)
    }
    this.scene.add(this.ghost, this.falling.group)

    this.selection = new THREE.LineSegments(new THREE.BufferGeometry(), new THREE.LineBasicNodeMaterial({ color: SELECT }))
    this.selection.visible = false
    this.brushRing = new THREE.Line(new THREE.BufferGeometry(), new THREE.LineBasicNodeMaterial({ color: SELECT, depthTest: false, transparent: true }))
    this.brushRing.frustumCulled = false
    this.brushRing.visible = false
    this.scene.add(this.brushRing)
    this.scene.add(this.selection)
    this.marker = new THREE.Mesh(new THREE.RingGeometry(0.35, 0.55, 24).rotateX(-Math.PI / 2), new THREE.MeshBasicNodeMaterial({ color: 0xffd54f, transparent: true, opacity: 0.9 }))
    this.marker.visible = false
    this.scene.add(this.marker)

    this.overlay = opts.stats === false ? null : new StatsOverlay(container)
    this.hint = document.createElement('div')
    this.hint.style.cssText =
      'position:absolute;bottom:10px;left:50%;transform:translateX(-50%);padding:4px 10px;border-radius:4px;z-index:2;' +
      'font:13px system-ui,sans-serif;color:#eee;background:rgba(0,0,0,0.55);pointer-events:none;width:max-content;max-width:calc(100% - 40px);text-align:center'
    container.appendChild(this.hint)
    this.people = new PeoplePage(container, this.spoken(wordsOf('people', () => this.book?.pack.scenes.people?.texts)), { closes: (e) => this.keys.of('people').includes(codeOf(e)), model: (id) => this.book?.pack.models[id], item: (id) => this.book?.pack.items[id], files: this.files, forceWebGL: opts.forceWebGL, closed: () => this.savePlace(true) })
    this.map = new MapPage(container, { closes: (e) => this.keys.of('map').includes(codeOf(e)), words: this.spoken(wordsOf('map', () => this.book?.pack.scenes.map?.texts)), open: (id) => this.people.open(id), picture: (id) => this.files.address(id) })
    this.talk = new DialoguePanel(container, () => this.talkEnded(), (t) => this.people.named(t))
    this.hud = new CombatHud(container, (s) => this.setStance(s))
    this.nightHud = new NightHud(container)
    this.weapon = opts.weapon ?? 'sword'
    this.skills = opts.skills ?? STARTING_SKILLS
    this.scene.add(this.ash, this.things)
    this.storyPanel = new StepsPanel(container, 96, (name, vars) => (name === 'foot' ? this.keys.say('{key.steps} hides this') : wordsOf('goals')(name, vars)))
    this.bodyHud = new BodyHud(container, 116)
    this.breath = new BreathPrompt(container)
    this.caption = document.createElement('div')
    this.caption.dataset.storyCaption = ''
    this.caption.style.cssText =
      'position:absolute;left:50%;bottom:44px;transform:translateX(-50%);width:min(560px,calc(100% - 32px));z-index:3;display:none;pointer-events:none;' +
      'padding:8px 12px;border-radius:6px;background:rgba(16,14,12,0.85);border:1px solid #6b5a43;font:italic 14px Georgia,serif;color:#eadfc8;line-height:1.4;text-align:center'
    container.appendChild(this.caption)

    canvas.addEventListener('pointerdown', this.onPointerDown)
    canvas.addEventListener('pointerup', this.onPointerUp)
    canvas.addEventListener('keydown', this.onKey)
    canvas.addEventListener('keyup', this.onKeyUp)
    canvas.addEventListener('blur', this.onKeyUp)
    this.groundNow()
    this.layout(true)
    this.syncPieces()
    this.syncNpcs()
    this.applyLighting()
    this.updateHint()

    this.loop = new Loop({ step: (dt) => this.step(dt), render: (_, dt) => this.frame(dt) })
    this.loop.start()
  }

  static async create(container: HTMLElement, opts: AreaViewportOptions): Promise<AreaViewport> {
    if (getComputedStyle(container).position === 'static') container.style.position = 'relative'
    const canvas = document.createElement('canvas')
    canvas.style.cssText = 'width:100%;height:100%;display:block;outline:none'
    container.appendChild(canvas)
    const renderer = await Renderer.create(canvas, { forceWebGL: opts.forceWebGL })
    return new AreaViewport(container, renderer, opts)
  }

  // The area as the server has it now
  setArea(area: AreaDef): void {
    if (this.home) {
      // play has gone through a door: the edited area waits until play stops
      if (area.id === this.home.area.id) this.home.area = area
      return
    }
    const resized = area.width !== this.area.width || area.depth !== this.area.depth
    this.area = area
    // a drag under way goes on over what the others have made of it; one that
    // was sent is in it now
    if (this.stroke?.sent) this.stroke = null
    else if (this.stroke) {
      this.stroke.land = fitted(area.land, area.width, area.depth)
      this.stroke.done = 0
      this.stroke.to = undefined
      this.drawStroke()
    }
    const other = this.groundNow()
    if (resized || other) this.layout(false)
    this.syncPieces()
    this.syncNpcs()
    if (this.airOf().key !== this.airNow) this.applyLighting()
    this.previewKey = ''
    if (this.selected && !area.pieces[this.selected]) this.select(null)
    if (this.selectedNpc && !area.npcs?.[this.selectedNpc]) this.selectNpc(null)
    if (this.selectedThing && !area.things?.[this.selectedThing]) this.selectThing(null)
  }

  setPieceSet(set: PieceSet): void {
    if (this.home) {
      this.home.set = set
      return
    }
    const relayout = set.cell !== this.set.cell || !!set.interior !== !!this.set.interior
    this.set = set
    this.groundNow()
    if (relayout) this.layout(true)
    this.pieces.clear()
    this.syncPieces()
  }

  // The piece in hand (null for none: clicking selects)
  setTool(piece: string | null, rot = this.rot): void {
    if (this.playing && piece) return // no building while playing
    this.tool = piece
    this.rot = ((rot % 4) + 4) % 4
    if (piece) {
      this.select(null)
      this.npcTool = null
      this.dropThing()
      this.dropBrush()
    }
    this.previewKey = ''
    this.updateHint()
    this.toolChanged()
  }

  // A person in hand (their kind, e.g. farmer): clicking stands one there
  setNpcTool(kind: string | null): void {
    if (this.playing && kind) return
    this.npcTool = kind
    if (kind) {
      this.tool = null
      this.dropThing()
      this.dropBrush()
      this.select(null)
    }
    this.previewKey = ''
    this.updateHint()
    this.toolChanged()
  }

  // The game's models and their files, those of a game with nothing to play
  // too (game.package)
  setModels(models: StoryPackage['models'], assets: StoryPackage['assets']): void {
    this.stood.setModels(models)
    if (this.files.setAssets(assets)) {
      this.stood.refresh()
      if (this.story) this.redrawThings()
    }
    this.thingGhost = ''
    this.syncPieces()
  }

  // One of the game's models in hand: clicking stands it there
  setThingTool(model: string | null, facing = this.thingFacing): void {
    if (this.playing && model) return
    if (model) {
      this.tool = null
      this.npcTool = null
      this.dropBrush()
      this.select(null)
      this.selectNpc(null)
      this.selectedThing = null
      this.drawSelection()
    }
    this.thingTool = model
    this.thingFacing = round2(turnOf(facing))
    this.previewKey = ''
    this.updateHint()
    this.toolChanged()
    this.thingChanged()
  }

  selectThing(id: string | null): void {
    if (id) {
      this.setTool(null)
      this.select(null)
      this.selectNpc(null)
      this.dropBrush()
    }
    this.thingTool = null
    this.selectedThing = id
    this.drag = null
    this.drawSelection()
    this.updateHint()
    this.thingChanged()
  }

  private dropThing(): void {
    if (this.thingTool || this.selectedThing) this.selectThing(null)
  }

  private thingChanged(): void {
    this.opts.onThingSelect?.({ id: this.selectedThing, model: this.thingTool })
  }

  // The server would not have it moved: it is where it was
  putBack(id: string): void {
    this.stood.release(id)
    this.syncPieces()
  }

  // Each frame of a model dragged, or in hand
  private stepThing(): void {
    if (this.playing) return
    const hit = this.drag || this.thingTool ? this.groundAt(this.input.pointerX, this.input.pointerY) : null
    const W = this.area.width * this.set.cell
    const D = this.area.depth * this.set.cell
    const d = this.drag
    if (d) {
      if (this.input.isButtonDown(0)) {
        if (!hit) return
        const x = round2(Math.min(W, Math.max(0, hit.x + d.dx)))
        const z = round2(Math.min(D, Math.max(0, hit.z + d.dz)))
        d.moved ||= Math.hypot(x - d.x, z - d.z) > 0.25
        if (!d.moved) return
        Object.assign(d, { x, z })
        this.stood.hold(d.id, x, z)
        this.drawSelection()
      } else {
        this.drag = null
        if (d.moved) this.opts.onIntent?.({ kind: 'moveThing', id: d.id, x: d.x, z: d.z })
      }
      return
    }
    const at = this.thingTool && hit && hit.x >= 0 && hit.z >= 0 && hit.x <= W && hit.z <= D ? hit : null
    const ghost = at ? this.thingTool! : ''
    if (ghost !== this.thingGhost) {
      this.ghost.clear()
      const g = ghost && this.stood.ghost(ghost)
      if (g) this.ghost.add(g)
      this.thingGhost = g ? ghost : ''
    }
    if (!at) return
    this.ghost.position.set(at.x, this.up(at.x, at.z), at.z)
    this.ghost.rotation.y = Math.PI - this.thingFacing
  }

  // What shapes the land where it is dragged; null puts it down
  setBrush(b: Brush | null): void {
    if (b && (this.playing || this.set.interior)) return
    if (!b) this.dropBrush()
    else {
      this.brush = b
      this.tool = null
      this.npcTool = null
      this.dropThing()
      this.select(null)
      this.selectNpc(null)
    }
    this.previewKey = ''
    this.updateHint()
    this.toolChanged()
  }

  private dropBrush(): void {
    this.brush = null
    this.brushRing.visible = false
    if (this.stroke && !this.stroke.sent) this.unshape()
  }

  // The server would not have the last drag, or it was given up: the land is
  // as it was
  unshape(): void {
    if (!this.stroke) return
    this.stroke = null
    this.groundChanged()
  }

  // The ground at a point, in metres: 0 where the area is flat
  private up(x: number, z: number): number {
    return this.land?.at(x, z) ?? 0
  }

  // Works out the ground from the land and what stands level on it; says
  // whether it is another
  private groundNow(): boolean {
    const { width, depth } = this.area
    const land = this.stroke?.land ?? (this.set.interior ? undefined : this.area.land)
    const level = land ? levelled(this.area, this.set) : []
    const key = land ? JSON.stringify([land, level, width, depth, this.set.cell]) : ''
    if (key === this.landKey) return false
    this.landKey = key
    this.land = land ? new LandGround(land, width, depth, this.set.cell, level) : null
    this.orbit.ground = this.land && ((x, z) => this.up(x, z))
    return true
  }

  // The ground is another: all that stands on it follows
  private groundChanged(): void {
    if (!this.groundNow()) return
    this.layout(false)
    this.syncPieces()
    this.previewKey = ''
    if (this.story) this.redrawThings()
  }

  // What stands still, for its drawing and its light
  private standing(): Standing {
    const c = this.set.cell
    const smoke: THREE.Vector3[] = []
    const streets: { x: number; z: number; size: number }[] = []
    for (const { group } of this.pieces.values()) {
      group.updateMatrixWorld(true)
      if (group.children[0].userData.street) streets.push({ x: group.position.x, z: group.position.z, size: c })
      for (const at of (group.children[0].userData.smoke ?? []) as [number, number, number][]) {
        const v = group.children[0].localToWorld(new THREE.Vector3(...at))
        smoke.push(v.setY(v.y + this.up(v.x, v.z)))
      }
    }
    const pieces: THREE.Object3D[] = [...this.pieces.values()].map((p) => p.group)
    if (this.set.interior) pieces.push(this.shell)
    return { width: this.area.width * c, depth: this.area.depth * c, inside: !!this.set.interior, land: this.land, pieces, things: this.stood.group, lamps: this.lamps, smoke, streets }
  }

  // Draws the pieces and the ground with what lies on it
  private drawGround(): void {
    for (const m of [this.look?.land, this.look?.water]) m?.geometry.dispose()
    this.landGroup.clear()
    this.look = null
    this.scenery.slabs = [...this.pieces.values()].flatMap((p) => p.laid)
    this.scenery.draw(this.standing())
    if (this.land) {
      this.look = drawLand(this.land, this.scenery.groundMaterial!)
      this.landGroup.add(this.look.land)
      if (this.look.water) this.landGroup.add(this.look.water)
    }
    this.ground.visible = !!this.land || !!this.set.interior
    this.ground.position.y = this.look?.floor ?? -0.32
  }

  // A rectangle's outline over the ground
  private outline(x: number, z: number, w: number, d: number, y: number): THREE.BufferGeometry {
    if (!this.land) return rectLines(x, z, w, d, y)
    return this.around([{ x, z }, { x: x + w, z }, { x: x + w, z: z + d }, { x, z: z + d }], y)
  }

  // Lines round some corners, over the ground between them too
  private around(corners: readonly Point[], y: number): THREE.BufferGeometry {
    const c = this.set.cell
    const at: number[] = []
    const side = (x0: number, z0: number, x1: number, z1: number) => {
      const n = Math.max(1, Math.round(Math.hypot(x1 - x0, z1 - z0) / c))
      for (let i = 0; i < n; i++) {
        for (const k of [i, i + 1]) {
          const px = x0 + ((x1 - x0) * k) / n
          const pz = z0 + ((z1 - z0) * k) / n
          at.push(px, this.up(px, pz) + y, pz)
        }
      }
    }
    corners.forEach((a, i) => {
      const b = corners[(i + 1) % corners.length]
      side(a.x, a.z, b.x, b.z)
    })
    const g = new THREE.BufferGeometry()
    g.setAttribute('position', new THREE.Float32BufferAttribute(at, 3))
    return g
  }

  // Each frame of a brush in hand: its ring on the land, and a dab of it
  // where the pointer is dragged
  private stepBrush(): void {
    const down = this.input.isButtonDown(0)
    const begins = down && !this.wasDown
    this.wasDown = down
    const { stroke, brush } = this
    // the server says nothing of a drag that changed nothing
    if (stroke?.sent && performance.now() - stroke.sent > 4000) this.unshape()
    if (!brush || this.playing) return
    const { width, depth } = this.area
    const c = this.set.cell
    const hit = this.groundAt(this.input.pointerX, this.input.pointerY)
    const on = !!hit && hit.x >= 0 && hit.z >= 0 && hit.x <= width * c && hit.z <= depth * c
    this.brushRing.visible = on
    if (hit && on) {
      const at: number[] = []
      for (let i = 0; i <= 64; i++) {
        const x = hit.x + Math.sin((i * Math.PI) / 32) * brush.reach * c
        const z = hit.z + Math.cos((i * Math.PI) / 32) * brush.reach * c
        at.push(x, this.up(x, z) + 0.3, z)
      }
      this.brushRing.geometry.setAttribute('position', new THREE.Float32BufferAttribute(at, 3))
    }
    if (begins && hit && on && !(stroke && !stroke.sent)) {
      const base = stroke?.land ?? this.area.land // over what was just sent
      this.stroke = { is: { ...brush, at: [] }, land: fitted(base, width, depth), to: undefined, done: 0, sent: 0 }
    }
    const now = this.stroke
    if (!now || now.sent) return
    if (down && hit && on) {
      const p: [number, number] = [round2(hit.x / c), round2(hit.z / c)]
      const last = now.is.at.at(-1)
      const apart = last ? Math.hypot(p[0] - last[0], p[1] - last[1]) : Infinity
      if (apart >= Math.max(0.25, now.is.reach / 4) && now.is.at.length < MOST_DABS) {
        now.is.at.push(p)
        this.drawStroke()
        this.groundChanged()
      }
    }
    if (!down) {
      if (!now.is.at.length) return this.unshape()
      now.sent = performance.now()
      this.opts.onIntent?.({ kind: 'shape', ...now.is })
    }
  }

  // Does to the land shown what the drag has done since it was last drawn
  private drawStroke(): void {
    const s = this.stroke
    if (!s?.is.at.length) return
    s.to = shape(s.land, s.is, s.done, s.to)
    s.done = s.is.at.length
  }

  // What people say: the story's dialogues
  setDialogues(d: Readonly<Record<string, Dialogue>>): void {
    this.dialogues = d
  }

  // The story playStory plays: the game.package query. The engine holds none.
  // Given again while it is played, it goes on as the story is now.
  setStory(pack: StoryPackage): void {
    this.pack = pack
    // the models and files are as they were: nothing of them is read
    this.book = new Story({ ...this.keys.sayAll({ ...pack, models: {}, assets: {} }), models: pack.models, assets: pack.assets })
    pack = this.book.pack
    this.setModels(pack.models, pack.assets)
    this.setDialogues(pack.dialogues)
    this.lore?.setPack(pack)
    this.known = null
    this.syncNpcs(true) // its creatures have a look of their own
    if (this.story) this.showStory()
  }

  // One scene's words: the story's where it has them, else the engine's
  private words<S extends WordScene>(scene: S): Say<S> {
    return this.spoken(this.book ? this.book.words(scene) : wordsOf(scene))
  }

  // Words with the keys they name as the player has them
  private spoken<S extends WordScene>(say: Say<S>): Say<S> {
    return (name, vars) => this.keys.say(say(name, vars))
  }

  // The player's own keys, as the host keeps them
  setKeys(own: OwnKeys): void {
    if (JSON.stringify(own) === JSON.stringify(this.keys.mine)) return
    this.keys.setOwn(own)
    this.keysPage.draw()
    this.keysChanged()
  }

  private keysChanged(): void {
    if (this.pack && JSON.stringify(this.pack.scenes).includes('{key.')) this.setStory(this.pack)
    if (this.combat) this.hud.show(true, this.words('fight'), (x) => this.keys.name(x))
    if (this.story) this.showStory()
    this.updateHint()
  }

  // The groups of keys that hold now
  private holdKeys(): void {
    const holds: ContextId[] = this.eyes.on ? ['play', 'eyes'] : this.playing ? ['camera', 'play'] : ['camera']
    if (this.combat) holds.push('fight')
    this.keys.use(...holds)
  }

  // The kind of creature somebody is, or nothing for a person
  private creature(n: Npc | undefined): CreatureKind | undefined {
    return this.book?.pack.creatures[n?.kind ?? '']
  }

  private get tale(): Story {
    if (!this.book) throw new Error('no story was given to play (setStory)')
    return this.book
  }

  // The numbers of the story's mechanics
  private get rules(): Rules {
    return this.tale.rules
  }

  // What the story's conditions read
  private storyState(): StoryState | null {
    const st = this.story
    if (!st) return null
    const night = nightOf(st.clock, this.rules)
    const m = this.tale.moons(night)
    return { done: st.done, items: st.items, told: st.told, ...st.clock, night, dark: !isDay(st.clock, this.rules), greater: m.greater.lit, lesser: m.lesser.lit }
  }

  // Whether a step can be reached now, as its file says
  private ready(step: string): boolean {
    const s = this.storyState()
    return !!s && this.tale.ready(step, s)
  }

  selectNpc(id: string | null): void {
    this.selectedNpc = id
    if (id) {
      this.select(null)
      this.dropThing()
    }
    for (const [nid, n] of this.npcs) n.label.style.outline = nid === id ? '2px solid #ffd54f' : ''
    this.updateHint()
    this.opts.onNpcSelect?.(id)
  }

  // The weapon in hand (WEAPONS) and the character's skills; a fight under way restarts with them
  setWeapon(id: string): void {
    if (!WEAPONS[id] || id === this.weapon) return
    this.weapon = id
    if (this.combat) this.startCombat()
  }

  setSkills(s: Skills): void {
    this.skills = s
    if (this.combat) this.startCombat()
  }

  // Strike, Pivot or Guard, as keys 1 to 3 or the panel's buttons
  setStance(s: Stance): void {
    this.combat?.setStance(s)
  }

  // Orders the character to fight a foe (as clicking it in play does)
  fight(id: string): boolean {
    if (!this.combat?.foes.get(id)?.alive) return false
    this.combat.attack(id)
    this.talk.end()
    this.arrival = null
    return true
  }

  // Talks to a person now, as walking up to them does in play
  talkTo(id: string): boolean {
    const n = this.area.npcs?.[id]
    // what they say can change as the story goes: the dialogues' own conditions
    const d = n?.dialogue ? dialogueNow(this.dialogues, n.dialogue, this.storyState()) : undefined
    if (!n || !d) return false
    const s = this.storyState()
    const reading = s && this.tale.readingWith(d.id, s)
    if (reading) return this.openReading(reading, n.name)
    this.talkingWith = d.id
    this.faces = { x: n.x, z: n.z }
    this.caption.style.display = 'none'
    this.talk.start(d, n.name)
    this.updateHint()
    return true
  }

  // Answers the talk shown (0 the first answer)
  answer(i: number): void {
    this.talk.choose(i)
  }

  // Play went through a door (onTravel): the area it leads to and its
  // piece set. The character comes in by the door that leads back to the
  // area it left, else at the area's spawn point.
  travel(area: AreaDef, set: PieceSet): void {
    if (!this.playing) return
    const from = this.area.id
    this.home ??= { area: this.area, set: this.set }
    this.talk.end()
    this.area = this.withNight(area)
    this.set = set
    this.pieces.clear()
    this.groundNow()
    this.layout(true)
    this.syncPieces()
    this.syncNpcs()
    this.buildWalk()
    const resume = this.resumeAt?.area === area.id ? this.resumeAt.at : null
    this.resumeAt = null
    const at = resume ?? this.doorTo(from) ?? this.spawnPoint()
    this.path = []
    this.arrival = null
    this.character?.group.position.set(at.x, 0, at.z)
    if (this.companion) this.companion.at = { x: at.x - 1, z: at.z - 1 }
    this.orbit.target.set(at.x, this.up(at.x, at.z), at.z)
    this.orbit.distance = this.set.interior ? 16 : 32
    this.grid.visible = false
    this.faceIn(at)
    this.startCombat()
    this.forgetPlaces()
    const took = resume ? '' : this.journeyed()
    if (took) {
      this.learn()
      this.savePlace(true)
      this.say(took)
    }
    const bySign = this.via === 'signpost'
    this.via = ''
    if (!bySign || !this.story) return
    const { road, greets } = this.tale.play
    if (road) this.reach(road.step)
    if (greets && holds(greets.when, this.storyState()!) && !this.welcomed) {
      this.welcomed = true
      this.say(greets.says)
    }
  }

  setLighting(l: Lighting): void {
    this.lighting = l
    this.applyLighting()
  }

  // The calendar night: the moons' phases follow from it
  setNight(night: number): void {
    this.night = night
    this.applyLighting()
  }

  get isPlaying(): boolean {
    return this.playing
  }

  // Play in editor: a character stands on the area and walks where
  // it is clicked, the camera following; off returns to editing where the
  // camera was
  play(on: boolean): void {
    if (on === this.playing) return
    this.playing = on
    const canvas = this.renderer.canvas
    if (on) {
      this.setTool(null)
      this.setBrush(null)
      this.select(null)
      this.editCamera = { target: this.orbit.target.clone(), yaw: this.orbit.yaw, pitch: this.orbit.pitch, distance: this.orbit.distance }
      this.buildWalk()
      this.character = new CharacterModel(0x5b6f8f)
      const at = this.spawnPoint()
      this.character.group.position.set(at.x, 0, at.z)
      this.scene.add(this.character.group)
      this.orbit.keyPan = false
      this.orbit.target.set(at.x, this.up(at.x, at.z), at.z)
      this.orbit.distance = this.set.interior ? 16 : 32
      this.setNpcTool(null)
      this.selectNpc(null)
      this.selectThing(null)
      this.startCombat()
      this.grid.visible = false
      if (this.story) {
        this.saved = { x: at.x, z: at.z, t: this.loopTime }
        const begins = this.tale.play.begins
        if (begins) this.reach(begins.step)
      }
    } else {
      this.seeThroughEyes(false)
      this.keysPage.close()
      if (this.story) this.savePlace(true)
      if (this.character) this.scene.remove(this.character.group)
      this.character = null
      this.walk = null
      this.path = []
      this.arrival = null
      this.marker.visible = false
      this.talk.end()
      this.endCombat()
      this.hearth = null
      this.nightHud.show(false)
      this.story = null
      this.resumeAt = null
      this.drawThings([])
      this.forgetPlaces()
      this.seen.clear()
      this.telling = false
      this.offer = ''
      this.herbal?.remove()
      this.herbal = null
      this.senses?.dispose()
      this.senses = null
      this.journal?.el.remove()
      this.journal = null
      this.lore = null
      this.people.setLore(null)
      this.map.set({}, null)
      this.focus = false
      this.storyPanel.show('', [], false)
      this.caption.style.display = 'none'
      if (this.home) {
        // back to the area being edited
        const { area, set } = this.home
        this.home = null
        this.area = area
        this.set = set
        this.pieces.clear()
        this.groundNow()
        this.layout(false)
        this.syncPieces()
      }
      this.syncNpcs(true)
      this.orbit.keyPan = true
      if (this.editCamera) {
        this.orbit.target.copy(this.editCamera.target)
        this.orbit.yaw = this.editCamera.yaw
        this.orbit.pitch = this.editCamera.pitch
        this.orbit.distance = this.editCamera.distance
      }
      this.grid.visible = true
      canvas.style.cursor = ''
    }
    this.keysButton.show(on)
    this.striding = false
    this.holdKeys()
    this.airNow = '' // seen at once, not turned into
    this.applyLighting()
    this.previewKey = ''
    this.updateHint()
  }

  // Where the character is, while playing
  player(): { x: number; z: number; heading: number; moving: boolean } | null {
    const c = this.character
    if (!c) return null
    return { x: c.group.position.x, z: c.group.position.z, heading: c.group.rotation.y, moving: this.going }
  }

  private get going(): boolean {
    return this.striding || this.path.length > 0
  }

  // Walks the character to a point on the ground, as a click does; false
  // when there is no way there
  walkTo(x: number, z: number): boolean {
    if (!this.walk || !this.character) return false
    const from = { x: this.character.group.position.x, z: this.character.group.position.z }
    const path = this.walk.findPath(from, { x, z })
    if (!path) return false
    this.path = path.slice(1)
    const end = path[path.length - 1]
    this.marker.position.set(end.x, 0.08, end.z)
    this.marker.visible = this.path.length > 0
    return true
  }

  // Walks to the walkable cell nearest a point (a person, a door)
  private walkNear(p: Point): boolean {
    if (this.walkTo(p.x, p.z)) return true
    const near = this.walk?.nearestWalkable(p, 6)
    if (!near || !this.walk) return false
    const c = this.walk.centre(near[0], near[1])
    return this.walkTo(c.x, c.z)
  }

  select(id: string | null): void {
    this.selected = id
    if (id) this.dropThing()
    this.drawSelection()
    this.updateHint()
    this.toolChanged()
  }

  setRemoteCursors(cursors: readonly RemoteCursor[]): void {
    const seen = new Set<string>()
    for (const c of cursors) {
      seen.add(c.id)
      const key = JSON.stringify([c.x, c.z, c.piece, c.rot, c.selected, c.thing && this.area.things?.[c.thing], c.color, c.name])
      let r = this.remotes.get(c.id)
      if (r && r.key === key) continue
      if (r) this.scene.remove(r.group)
      const group = this.remoteGroup(c)
      this.scene.add(group)
      const label = r?.label ?? document.createElement('div')
      label.textContent = c.name
      label.style.cssText =
        'position:absolute;z-index:2;padding:1px 6px;border-radius:3px;font:12px system-ui,sans-serif;color:#fff;pointer-events:none;' +
        `background:${c.color};transform:translate(-50%,-140%);white-space:nowrap`
      if (!r) this.container.appendChild(label)
      r = { group, label, key }
      this.remotes.set(c.id, r)
    }
    for (const [id, r] of this.remotes) {
      if (seen.has(id)) continue
      this.scene.remove(r.group)
      r.label.remove()
      this.remotes.delete(id)
    }
  }

  cursor(): AreaCursor {
    return { x: this.hover?.x ?? null, z: this.hover?.z ?? null, piece: this.tool ?? undefined, rot: this.rot, selected: this.selected ?? undefined, thing: this.selectedThing ?? undefined, camera: this.orbit.state() }
  }

  // A PNG data URL of the current view, rendered now
  screenshot(): string {
    this.render()
    return this.renderer.screenshot()
  }

  // Everything here drawn, files that had to come first too
  async whole(): Promise<void> {
    await this.files.ready()
    this.filesCame()
    this.buildWalk() // so that nobody comes in inside a barn
  }

  // The area with nothing of the editor over it, seen by a person who comes
  // in, or from above with north up: for a picture of it (AreaSheet)
  see(from: Sight): HTMLCanvasElement {
    const c = this.set.cell
    const [W, D] = [this.area.width * c, this.area.depth * c]
    const had = [this.grid.visible, this.selection.visible, this.scene.fog] as const
    this.grid.visible = this.selection.visible = false
    const eye = this.orbit.camera.clone()
    if (from === 'above') {
      const back = Math.max(W, D) / 2 / Math.tan((eye.fov * Math.PI) / 360)
      eye.position.set(W / 2, this.up(W / 2, D / 2) + back * 1.06, D / 2)
      eye.up.set(0, 0, -1)
      eye.far = back * 4
      eye.lookAt(W / 2, 0, D / 2)
      // what is seen in fog is for the one who stands in it
      this.scene.fog = null
    } else {
      const at = entryOf(this.doors(), this.spawnPoint(), W, D)
      const near = this.walk?.nearestWalkable(at, 40)
      if (near) Object.assign(at, this.walk!.centre(near[0], near[1]))
      const y = this.up(at.x, at.z) + 1.7
      eye.fov = 70
      eye.near = 0.1
      // Right over a corner of the land, what is under one's feet is drawn black
      eye.position.set(at.x + 0.31, y, at.z + 0.17)
      eye.lookAt(at.to.x, Math.max(this.up(at.to.x, at.to.z) + 1.7, y - 1), at.to.z)
      ;[this.fog.near, this.fog.far] = fogReach(this.lit.haze, 0, ...this.fogUsual)
    }
    eye.updateProjectionMatrix()
    this.fitShadow(true)
    this.renderer.render(this.scene, eye)
    ;[this.grid.visible, this.selection.visible, this.scene.fog] = had
    return this.renderer.canvas
  }

  stats(): AreaStats {
    const l = this.loop.stats()
    const info = this.lastInfo
    const mem = (performance as unknown as { memory?: { usedJSHeapSize: number } }).memory
    return {
      backend: this.renderer.backend,
      fps: l.fps,
      frameMs: l.frameMs,
      share: this.pace.share,
      worstMs: l.worstMs,
      drawCalls: info.drawCalls,
      triangles: info.triangles,
      pieces: this.pieces.size,
      things: this.stood.size,
      eyes: this.eyes.on ? { yaw: this.eyes.yaw, pitch: this.eyes.pitch, on: this.looked?.id ?? '' } : null,
      lights: this.pointLights,
      air: { shown: this.airOf().at, haze: this.lit.haze, falling: this.falling.count, bright: this.lit.bright },
      heapMB: mem ? mem.usedJSHeapSize / 1048576 : null,
      playing: this.playing,
      navMs: this.navMs,
      areaShown: this.area.id,
      npcs: this.npcs.size,
      talking: this.talk.state(),
      combat: this.combat
        ? {
            hp: this.combat.hp,
            stance: this.combat.stance,
            weapon: this.combat.weapon.id,
            foes: this.combat.foes.size,
            alive: [...this.combat.foes.values()].filter((f) => f.alive).length,
            over: this.combat.over,
            target: this.combat.target,
          }
        : null,
      hearth: this.hearth
        ? {
            house: this.hearth.house,
            time: Math.round(this.hearth.time * 10) / 10,
            left: Math.round(this.hearth.left),
            watcherHp: this.hearth.watcherHp,
            barrel: this.hearth.barrel,
            inside: this.hearth.inside.size,
            outcome: this.hearth.outcome,
            signals: [...this.hearthSignals],
          }
        : null,
      story: this.story
        ? { area: this.story.area, done: Object.keys(this.story.done).filter((k) => this.story!.done[k]), next: this.book?.next(this.story.done) ?? null, card: this.story.card, items: { ...this.story.items } }
        : null,
    }
  }

  dispose(): void {
    this.loop.stop()
    this.renderer.canvas.removeEventListener('pointerdown', this.onPointerDown)
    this.renderer.canvas.removeEventListener('pointerup', this.onPointerUp)
    this.renderer.canvas.removeEventListener('keydown', this.onKey)
    this.renderer.canvas.removeEventListener('keyup', this.onKeyUp)
    this.renderer.canvas.removeEventListener('blur', this.onKeyUp)
    this.senses?.dispose()
    this.input.dispose()
    this.stood.dispose()
    this.files.dispose()
    this.overlay?.dispose()
    for (const r of this.remotes.values()) r.label.remove()
    for (const n of this.npcs.values()) n.label.remove()
    this.talk.dispose()
    this.people.dispose()
    this.map.dispose()
    this.keysPage.close()
    this.keysButton.dispose()
    this.gaze.dispose()
    this.sky?.dispose()
    this.hud.dispose()
    this.nightHud.dispose()
    this.falling.dispose()
    this.scenery.dispose()
    this.storyPanel.dispose()
    this.caption.remove()
    this.hint.remove()
    this.moonHud?.remove()
    this.renderer.dispose()
    this.renderer.canvas.remove()
  }

  // The world size and the grid, and on first layout the camera
  private layout(first: boolean): void {
    const c = this.set.cell
    const W = this.area.width * c
    const D = this.area.depth * c
    this.ground.scale.set(W + 400, D + 400, 1)
    this.ground.position.set(W / 2, this.look?.floor ?? -0.32, D / 2)
    this.ground.material = material(this.set.interior ? 0x121010 : 0x2c3424)
    this.shell.clear()
    this.ceiling.clear()
    if (this.set.interior) {
      this.shell.add(interiorShell(W, D))
      this.ceiling.add(interiorCeiling(W, D))
    }
    this.scene.remove(this.grid)
    this.grid.clear()
    const pts: number[] = []
    const { width, depth } = this.area
    if (this.land) {
      const on = (x: number, z: number) => pts.push(x * c, this.land!.corner(x, z) / 10 + 0.08, z * c)
      for (let i = 0; i <= width; i++) {
        for (let j = 0; j < depth; j++) {
          on(i, j)
          on(i, j + 1)
        }
      }
      for (let j = 0; j <= depth; j++) {
        for (let i = 0; i < width; i++) {
          on(i, j)
          on(i + 1, j)
        }
      }
    } else {
      for (let i = 0; i <= width; i++) pts.push(i * c, 0.05, 0, i * c, 0.05, D)
      for (let j = 0; j <= depth; j++) pts.push(0, 0.05, j * c, W, 0.05, j * c)
    }
    const g = new THREE.BufferGeometry()
    g.setAttribute('position', new THREE.Float32BufferAttribute(pts, 3))
    this.grid.add(new THREE.LineSegments(g, new THREE.LineBasicNodeMaterial({ color: 0x000000, transparent: true, opacity: 0.25 })))
    this.scene.add(this.grid)
    this.applyLighting()
    if (first) {
      this.orbit.target.set(W / 2, this.up(W / 2, D / 2), D / 2)
      this.orbit.distance = Math.max(this.set.interior ? 18 : 40, Math.max(W, D) * 1.1)
      this.orbit.maxDistance = Math.max(400, Math.max(W, D) * 3)
      this.orbit.apply()
    }
  }

  private applyLighting(): void {
    const c = this.set.cell
    const far = Math.max(this.area.width, this.area.depth) * c * 2
    const night = this.lighting === 'night'
    const inside = !!this.set.interior
    // The sun stands low enough for what it lights to have a side in shade.
    // The greater moon: wide, soft; the lesser: small, cool, hard.
    const m = moons(this.night, this.story ? this.rules.moons : undefined)
    this.sun.intensity = night ? 0 : 3.4
    this.greaterMoon.intensity = night ? 1.5 * moonLight(m.greater) : 0
    this.lesserMoon.intensity = night ? 1.1 * moonLight(m.lesser) : 0
    // a room has a roof, though one looks in over its walls
    for (const l of [this.sun, this.greaterMoon, this.lesserMoon]) if (inside) l.intensity *= 0.3
    // One of them casts shadows, and one that gives no light is not worked out
    const key = !night ? this.sun : this.greaterMoon.intensity >= this.lesserMoon.intensity ? this.greaterMoon : this.lesserMoon
    for (const l of [this.sun, this.greaterMoon, this.lesserMoon]) {
      l.castShadow = l === key
      l.visible = l.intensity > 0
    }
    // What the area's own light and weather make of it
    const now = this.airOf()
    const [area, was] = [this.area.id, this.airNow.split(' ')[0]]
    if (this.airNow && this.airNow !== now.key && this.playing && area === was) {
      this.lookWas = this.lit
      this.turned = 0
    } else if (area !== was || !this.playing) this.lookWas = null
    this.airNow = now.key
    const to = lookOf(this.area.air?.[now.at], night)
    const look = (this.lit = this.lookWas ? between(this.lookWas, to, this.turned) : to)
    this.sun.color.copy(look.light)
    const { sky } = this.scenery
    sky.color.copy(look.above)
    sky.ground.copy(look.below)
    if (inside) {
      // what comes back from its boards and walls
      sky.color.lerp(ROOM, 0.6)
      sky.ground.lerp(ROOM, 0.5)
    }
    sky.intensity = (inside ? 1 : night ? 1.15 : 1.5) * look.bright
    // who stands between the houses has more of their shade before them than one who looks at the roofs
    if (this.eyes.on && !inside) {
      sky.intensity *= 1.45
      sky.ground.multiplyScalar(1.8)
    }
    this.renderer.three.toneMappingExposure = night ? 1.15 : 0.95
    weather.snow.value = look.lies
    weather.night.value = night && !inside ? 0.45 : 0
    weather.wind.value.copy(look.wind).multiplyScalar(0.09).add(BREEZE)
    weather.sky.value.copy(look.sky)
    weather.glint.value.copy(key.color).multiplyScalar(key.intensity * look.bright * 0.5)
    weather.sun.value.copy(DIRECTIONS[key === this.sun ? 'sun' : key === this.greaterMoon ? 'greater' : 'lesser'])
    for (const l of [this.sun, this.greaterMoon, this.lesserMoon]) l.intensity *= look.bright
    this.scene.background = look.sky
    this.fog.color.copy(look.fog)
    this.fogUsual = night ? [far * 0.35, far * 1.4] : [far * 0.6, far * 2.5]
    this.scene.fog = this.fog
    this.sky?.set(look, night, DIRECTIONS.sun, m, look.rain > 0 || look.snow > 0)
    this.fitShadow()
    this.drawMoonHud(night ? m : null)
  }

  // The shadow is drawn about what the camera looks at, no wider than is seen,
  // so that the same few pixels of it are sharp. It moves by whole pixels, or
  // its edges would crawl as the camera goes.
  private fitShadow(all = false): void {
    const c = this.set.cell
    const [W, D] = [this.area.width * c, this.area.depth * c]
    const whole = Math.hypot(W, D) / 2 + 4
    const eyes = this.eyes.on && !all
    const r = all ? whole : Math.min(whole, eyes ? 36 : Math.max(14, this.orbit.distance * 1.15))
    for (const [l, way] of [[this.sun, DIRECTIONS.sun], [this.greaterMoon, DIRECTIONS.greater], [this.lesserMoon, DIRECTIONS.lesser]] as const) {
      const at = this.shadowAt
      if (all || r === whole) at.set(W / 2, 0, D / 2)
      else at.copy(this.orbit.target)
      // one who stands there sees more of what is ahead than of what is behind
      if (eyes && r !== whole) at.add(new THREE.Vector3(this.eyes.ahead.x, 0, this.eyes.ahead.z).multiplyScalar(r * 0.65))
      const texel = (2 * r) / l.shadow.mapSize.x
      const right = new THREE.Vector3(0, 1, 0).cross(way).normalize()
      const up = new THREE.Vector3().crossVectors(way, right)
      for (const axis of [right, up]) at.addScaledVector(axis, Math.round(at.dot(axis) / texel) * texel - at.dot(axis))
      l.target.position.copy(at)
      l.position.copy(at).addScaledVector(way, r * 2 + 40)
      const cam = l.shadow.camera as THREE.OrthographicCamera
      if (cam.right === r) continue
      cam.left = cam.bottom = -r
      cam.right = cam.top = r
      cam.near = 1
      cam.far = r * 4 + 80
      cam.updateProjectionMatrix()
    }
  }

  // Which entry of the area's air is seen now. Whoever edits an area sees it
  // as it is at noon or at midnight before anything has happened, or the
  // entry they look at.
  private airOf(): { at: number; key: string } {
    const { air } = this.area
    let at = this.airShown ?? -1
    if (this.story) {
      const state = this.storyState()!
      at = airAt(air, state.hour, (when) => condition(when)(state))
    } else if (this.playing || this.airShown === null) at = airAt(air, this.lighting === 'night' ? 0 : 12, () => false)
    return { at, key: `${this.area.id} ${JSON.stringify(air?.[at] ?? null)}` }
  }

  // An entry of the area's air to look at while it is edited; null as the
  // hour has it
  showAir(at: number | null): void {
    this.airShown = at
    this.applyLighting()
  }

  // Each frame: one light turns into the next over a few seconds, the fog
  // keeps to what the camera looks at, and what falls falls
  private stepAir(dt: number): void {
    if (this.area.air?.length && this.playing && this.loopTime >= this.airTick) {
      this.airTick = this.loopTime + 0.25
      if (this.airOf().key !== this.airNow) this.applyLighting()
    }
    if (this.lookWas) {
      this.turned = Math.min(1, this.turned + dt / AIR_TURNS)
      this.applyLighting()
      if (this.turned === 1) this.lookWas = null
    }
    if (this.eyes.on) {
      const night = this.lighting === 'night'
      const wide = Math.max(this.area.width, this.area.depth) * this.set.cell
      ;[this.fog.near, this.fog.far] = fogReach(this.lit.haze, 0, ...(night ? [25, 220] : [40, Math.max(450, wide * 2)]) as [number, number])
      this.falling.step(dt, this.lit, this.orbit.camera.position, 17, night ? 0.35 : 1, this.orbit.camera.position)
      return
    }
    const { distance, target } = this.orbit
    ;[this.fog.near, this.fog.far] = fogReach(this.lit.haze, distance, ...this.fogUsual)
    this.falling.step(dt, this.lit, target, distance, this.lighting === 'night' ? 0.35 : 1, this.orbit.camera.position)
  }

  // The two moons' phases in a corner at night: the top-down camera never
  // sees the sky, so the moons are shown here
  private drawMoonHud(m: { greater: MoonPhase; lesser: MoonPhase } | null): void {
    if (!m) {
      this.moonHud?.remove()
      this.moonHud = null
      return
    }
    if (!this.moonHud) {
      this.moonHud = document.createElement('div')
      this.moonHud.style.cssText =
        'position:absolute;top:10px;right:10px;z-index:2;display:flex;gap:10px;padding:6px 10px;border-radius:4px;' +
        'background:rgba(0,0,0,0.55);font:11px system-ui,sans-serif;color:#ddd;pointer-events:none'
      this.moonHud.dataset.moons = ''
      this.container.appendChild(this.moonHud)
    }
    this.moonHud.replaceChildren()
    for (const [name, phase, size, tint] of [
      ['Greater moon', m.greater, 34, '#efe6d2'],
      ['Lesser moon', m.lesser, 22, '#c8d6ff'],
    ] as const) {
      const box = document.createElement('div')
      box.style.cssText = 'display:flex;flex-direction:column;align-items:center;justify-content:flex-end;gap:3px'
      const c = document.createElement('canvas')
      c.width = c.height = size * 2
      c.style.cssText = `width:${size}px;height:${size}px`
      drawPhase(c, phase, tint)
      const label = document.createElement('div')
      label.textContent = `${name} · ${phaseName(phase)}`
      box.append(c, label)
      this.moonHud.appendChild(box)
    }
  }

  private shellDrawn: THREE.Object3D | undefined

  // Adds, replaces and removes piece groups to match the area
  private syncPieces(): void {
    const c = this.set.cell
    let changed = this.groundNow() || this.landKey !== this.landDrawn
    for (const [id, pl] of Object.entries(this.area.pieces ?? {})) {
      const p = this.land && pieceOf(this.set, pl.piece)
      const key = JSON.stringify(pl) + (this.land && p ? this.land.under({ x: pl.x, z: pl.z, ...size(turned(p, pl.rot)) }) : '')
      const have = this.pieces.get(id)
      if (have?.key === key) continue
      const group = this.placedModel(pl, c)
      if (!group) continue
      group.userData.placement = id
      this.pieces.set(id, { key, group, laid: this.land ? putOnLand(group, this.land) : [] })
      changed = true
    }
    for (const id of this.pieces.keys()) {
      if (this.area.pieces?.[id]) continue
      this.pieces.delete(id)
      changed = true
    }
    const water = this.land?.water
    const other = this.stood.sync(this.area.things, (x, z) => this.up(x, z), water === undefined ? undefined : water / 10)
    if (this.set.interior && this.shellDrawn !== this.shell.children[0]) {
      this.shellDrawn = this.shell.children[0]
      changed = true
    }
    if (changed || other) {
      this.rebuildLights()
      if (changed) {
        this.landDrawn = this.landKey
        this.drawGround()
      } else this.scenery.light(this.standing())
      this.drawSelection()
      if (this.playing) this.buildWalk()
    }
  }

  private placedModel(pl: Placement, c: number, seed?: number): THREE.Group | null {
    const p = pieceOf(this.set, pl.piece)
    if (!p) return null
    const model = buildModel(p.model, p.size[0], p.size[1], c, seed ?? hash(pl.id))
    const t = turned(p, pl.rot)
    model.rotation.y = -pl.rot * (Math.PI / 2)
    const g = new THREE.Group()
    g.add(model)
    g.position.set((pl.x + t.w / 2) * c, 0, (pl.z + t.d / 2) * c)
    g.userData.lights = model.userData.lights
    g.userData.door = model.userData.door
    return g
  }

  // The lamps of the pieces that name them (hearths, windows, a well's lamp)
  // and of the things; their light is worked out once, for all of the area
  private rebuildLights(): void {
    this.lamps = []
    const v = new THREE.Vector3()
    const lamp = (at: THREE.Vector3, c: THREE.Color, strength: number, reach: number) => this.lamps.push({ x: at.x, y: at.y, z: at.z, color: [c.r * strength, c.g * strength, c.b * strength], reach })
    const fire = new THREE.Color(0xff9a45)
    for (const { group } of this.pieces.values()) {
      const pts = group.userData.lights as [number, number, number][] | undefined
      if (!pts) continue
      group.updateMatrixWorld(true)
      for (const at of pts) {
        group.children[0].localToWorld(v.set(...at))
        v.y += this.up(v.x, v.z)
        lamp(v, fire, this.set.interior ? 60 : 34, this.set.interior ? 20 : 18)
      }
    }
    for (const l of this.stood.lights()) lamp(l.position, l.color, l.intensity, l.distance || 20)
    this.pointLights = this.lamps.length
  }

  // Adds, moves and removes the people to match the area
  private syncNpcs(force = false): void {
    const hide = this.foesHidden()
    const want = Object.fromEntries(Object.entries(this.area.npcs ?? {}).filter(([, n]) => !(hide && this.creature(n))))
    if (force) {
      for (const have of this.npcs.values()) {
        this.scene.remove(have.model.group)
        have.label.remove()
      }
      this.npcs.clear()
    }
    for (const [id, n] of Object.entries(want)) {
      const key = JSON.stringify(n)
      let have = this.npcs.get(id)
      if (have?.key === key) continue
      if (this.combat?.foes.has(id)) continue // a foe in a fight moves by the fight, not the definition
      if (!have) {
        const foe = this.creature(n)
        const model = new CharacterModel(foe ? parseInt(foe.color.slice(1), 16) : npcColor(n), !!foe)
        this.scene.add(model.group)
        const label = document.createElement('div')
        label.dataset.npc = id
        label.style.cssText =
          'position:absolute;z-index:2;padding:1px 6px;border-radius:3px;font:12px Georgia,serif;color:#f3e7cf;pointer-events:none;' +
          `background:${foe ? 'rgba(90,20,14,0.8)' : 'rgba(20,16,12,0.75)'};transform:translate(-50%,-160%);white-space:nowrap`
        this.container.appendChild(label)
        have = { key, model, label }
        this.npcs.set(id, have)
      }
      have.key = key
      have.label.textContent = n.name
      have.model.group.position.set(n.x, 0, n.z)
      // facing 0 is north (-z), turning clockwise; the model faces +z at rotation 0
      have.model.group.rotation.y = Math.PI - (n.facing ?? 0)
    }
    for (const [id, have] of this.npcs) {
      if (want[id]) continue
      this.scene.remove(have.model.group)
      have.label.remove()
      this.npcs.delete(id)
    }
    if (this.playing) this.buildWalk()
  }

  // Starts the fight with the area's foes, if it has any (play, travel, a new weapon)
  private startCombat(): void {
    this.endCombat()
    if (this.foesHidden()) return
    const foes = Object.values(this.area.npcs ?? {}).filter((n) => this.creature(n))
    if (!foes.length || !this.playing) return
    const walk = this.walk
    this.combat = new Combat(
      foes.map((n) => ({ id: n.id, kind: n.kind!, x: n.x, z: n.z })),
      {
        creatures: this.book?.pack.creatures ?? {},
        skills: this.story ? this.tale.skills(this.skills, this.story.done) : this.skills,
        weapon: WEAPONS[this.weapon] ?? WEAPONS.sword,
        seed: hash(this.area.id + this.area.version),
        walkable: walk ? (x, z) => walk.walkable(...walk.cellOf({ x, z })) : undefined,
        cadenceAllowed: () => this.cadenceAllowed(),
      },
    )
    this.holdKeys()
    this.hud.show(true, this.words('fight'), (x) => this.keys.name(x))
    this.hud.say(this.words('fight')(foes.length === 1 ? 'one' : 'many', { foes: foes.length }))
    this.updateHud()
    this.updateHint()
  }

  private endCombat(): void {
    if (!this.combat) return
    this.combat = null
    this.holdKeys()
    this.ash.clear()
    this.hud.show(false)
    this.syncNpcs(true)
    this.updateHint()
  }

  private foeAt(x: number, z: number): string | null {
    let best: string | null = null
    let bestD = 1.6
    for (const f of this.combat?.foes.values() ?? []) {
      const d = Math.hypot(f.x - x, f.z - z)
      if (f.alive && d < bestD) {
        best = f.id
        bestD = d
      }
    }
    return best
  }

  private updateHud(): void {
    const c = this.combat
    if (!c) return
    const k = this.story ? this.tale.skills(this.skills, this.story.done) : this.skills
    const skill = c.weapon.kind === 'polearm' ? `polearm ${k.polearm}` : `blade ${k.blade}`
    this.hud.update(c.hp, HERO_HP, c.stance, c.weapon.title, `${skill}, reading ${k.reading}`)
  }

  // One step of the fight: the character closes on its target or circles it
  // when pivoting, the foes move and claw, and what happened is shown
  private stepCombat(dt: number): void {
    const c = this.combat!
    const ch = this.character
    if (!ch || c.over === 'fallen') return
    const pos = ch.group.position
    const t = c.target ? c.foes.get(c.target) : undefined
    const want = c.wantsApproach(pos)
    this.approachTick -= dt
    if (this.striding) {
      // the player goes where they want to, and strikes what is in reach
    } else if (want && this.approachTick <= 0) {
      this.approachTick = 0.3
      this.walkNear(want)
    } else if (t?.alive && !want && this.path.length) {
      this.path = [] // in reach: stand and fight
      this.marker.visible = false
    }
    if (t?.alive && !want && !this.striding) {
      ch.group.rotation.y = Math.atan2(t.x - pos.x, t.z - pos.z)
      if (c.stance === 'pivot') {
        // circle the target toward its flank
        const a = Math.atan2(pos.x - t.x, pos.z - t.z) + dt * 1.6
        const r = Math.hypot(pos.x - t.x, pos.z - t.z)
        const nx = t.x + Math.sin(a) * r
        const nz = t.z + Math.cos(a) * r
        if (this.walk?.walkable(...this.walk.cellOf({ x: nx, z: nz }))) pos.set(nx, 0, nz)
      }
    }
    for (const e of c.step(dt, pos)) this.showEvent(e)
    // the foes follow the fight, lurching
    let i = 0
    for (const f of c.foes.values()) {
      const have = this.npcs.get(f.id)
      i++
      if (!have || !f.alive) continue
      const g = have.model.group
      const moved = Math.hypot(f.x - g.position.x, f.z - g.position.z)
      g.position.set(f.x + Math.sin(this.loopTime * 23 + i) * 0.03, 0, f.z)
      g.rotation.y = Math.atan2(pos.x - f.x, pos.z - f.z) + Math.sin(this.loopTime * 9 + i) * 0.15
      have.model.walk(this.loopTime * 14 + i, moved > 0.001 ? 1 : f.telling > 0 ? 0.6 : 0)
    }
    this.updateHud()
  }

  private showEvent(e: CombatEvent): void {
    const words = this.words('fight')
    const name = (id: string) => ({ foe: this.area.npcs?.[id]?.name ?? words('it') })
    switch (e.kind) {
      case 'tell':
        this.floatText(e.foe, '!', '#ffcc66')
        break
      case 'miss':
        this.hud.say(words('wide'))
        break
      case 'futile':
        this.floatText(e.foe, words('hacked'), '#b9ad94')
        this.hud.say(words('futile', name(e.foe)))
        break
      case 'hurt':
        this.floatText(e.foe, `-${e.damage}`, '#ff8a65')
        break
      case 'kill': {
        this.hearth?.slay(e.foe)
        this.hud.say(words(e.vital === 'heart' ? 'heart' : 'neck', name(e.foe)))
        const have = this.npcs.get(e.foe)
        if (have) {
          const pile = ashPile()
          pile.position.copy(have.model.group.position)
          this.ash.add(pile)
          this.scene.remove(have.model.group)
          have.label.remove()
          this.npcs.delete(e.foe)
        }
        if (this.combat?.over === 'won') {
          this.hud.say(words('won'))
          const fight = this.story && this.tale.play.fight
          if (fight && this.area.id === this.story!.area) this.tell(fight.step)
        }
        break
      }
      case 'claw':
        if (e.blocked) this.hud.say(words(e.read ? 'read' : 'guarded', { damage: e.damage }))
        else if (e.dodged) this.hud.say(words('dodged'))
        else this.hud.say(words('clawed', { damage: e.damage }))
        break
      case 'cadence':
        if (this.story && this.stills()) {
          this.story.body = spendWith(this.story.body, this.dayEffect(), this.rules)
          this.hud.say(words('spent'))
          break
        }
        this.hud.say(words('cadence'))
        break
      case 'fallen':
        this.hud.say(words('fallen'))
        this.path = []
        this.flash(words('overwhelmed'))
        break
    }
  }

  // A word over a foe's head that rises and fades
  private floatText(id: string, text: string, color: string): void {
    const have = this.npcs.get(id)
    if (!have) return
    const el = document.createElement('div')
    el.textContent = text
    el.style.cssText = `position:absolute;z-index:3;pointer-events:none;font:700 14px system-ui,sans-serif;color:${color};text-shadow:0 1px 2px #000;transition:transform 0.8s,opacity 0.8s`
    const v = have.model.group.position.clone()
    v.y += 2.6
    v.project(this.orbit.camera)
    el.style.left = `${((v.x + 1) / 2) * this.renderer.canvas.clientWidth}px`
    el.style.top = `${((1 - v.y) / 2) * this.renderer.canvas.clientHeight}px`
    this.container.appendChild(el)
    requestAnimationFrame(() => {
      el.style.transform = 'translateY(-24px)'
      el.style.opacity = '0'
    })
    setTimeout(() => el.remove(), 900)
  }

  // The person standing nearest a point on the ground, within reach
  private npcAt(x: number, z: number, reach = 1.2): Npc | null {
    let best: Npc | null = null
    let bestD = reach
    for (const n of Object.values(this.area.npcs ?? {})) {
      const d = Math.hypot(n.x - x, n.z - z)
      if (d < bestD) {
        best = n
        bestD = d
      }
    }
    return best
  }

  // Every door with where a character stands to go through it, linked or not
  doorPoints(): Door[] {
    return this.doors()
  }

  // The linked doors with where a character stands to go through each
  private doors(): Door[] {
    const out: Door[] = []
    const v = new THREE.Vector3()
    for (const [id, { group }] of this.pieces) {
      const d = group.userData.door as [number, number] | undefined
      const pl = this.area.pieces[id]
      if (!d || !pl) continue
      group.updateMatrixWorld(true)
      v.set(d[0], 0, d[1])
      group.children[0].localToWorld(v)
      out.push({ id, link: pl.link ?? '', at: { x: v.x, z: v.z } })
    }
    return [...out, ...this.stood.doors()]
  }

  // Where a character comes in from another area: the door leading back there
  private doorTo(area: string): Point | null {
    const d = this.doors().find((x) => x.link === area)
    if (!d) return null
    const near = this.walk?.nearestWalkable(d.at, 6)
    return near && this.walk ? this.walk.centre(near[0], near[1]) : d.at
  }

  private drawSelection(): void {
    const round = this.selectedThing ? this.stood.corners(this.selectedThing) : null
    if (round) {
      this.selection.geometry.dispose()
      this.selection.geometry = this.around(round, 0.4)
      this.selection.visible = true
      return
    }
    const pl = this.selected ? this.area.pieces[this.selected] : undefined
    const p = pl && pieceOf(this.set, pl.piece)
    if (!pl || !p) {
      this.selection.visible = false
      return
    }
    const t = turned(p, pl.rot)
    this.selection.geometry.dispose()
    this.selection.geometry = this.outline(pl.x * this.set.cell, pl.z * this.set.cell, t.w * this.set.cell, t.d * this.set.cell, 0.4)
    this.selection.visible = true
  }

  private onPointerDown = (e: PointerEvent) => {
    this.renderer.canvas.focus()
    if (e.button !== 0) {
      const id = this.playing ? this.keys.action(`Mouse${e.button}`) : null
      if (id) this.act(id)
      return
    }
    if (this.playing && this.eyes.on) {
      // the first click catches the mouse; where it cannot be caught, a click
      // that did not drag the view is one all the same
      if (this.input.locked) this.useLooked()
      else {
        this.pressedAt = { x: e.clientX, z: e.clientY }
        this.input.lock()
      }
      return
    }
    if (this.playing) {
      let hit = this.groundAt(e.offsetX, e.offsetY)
      const on = this.stood.under(this.raycaster)
      // what is walked on is clicked where it is seen, as a quay over the water
      if (on && this.stood.over(on.at.x, on.at.z) && on.at.y < this.stood.floor(on.at.x, on.at.z) + 0.1) hit = on.at
      if (!hit) return
      this.talk.end()
      this.arrival = null
      // a foe: fight it
      const foe = this.foeAt(hit.x, hit.z)
      if (foe) {
        this.fight(foe)
        return
      }
      this.combat?.attack(null)
      // a person: walk up to them and talk
      const n = this.npcAt(hit.x, hit.z)
      if (n && !this.creature(n)) return this.goTalk(n)
      // a linked door: walk to it and go through
      const doors = this.doors()
      const door = doors.find((d) => d.id === on?.id) ?? doors.find((d) => Math.hypot(d.at.x - hit.x, d.at.z - hit.z) < 3.5)
      if (door) return this.goThrough(door)
      if (!this.walkTo(hit.x, hit.z)) this.flash('No way there')
      return
    }
    if (this.brush) return // stepBrush draws the drag
    if (this.npcTool) {
      const hit = this.groundAt(e.offsetX, e.offsetY)
      const W = this.area.width * this.set.cell
      const D = this.area.depth * this.set.cell
      if (!hit || hit.x < 0 || hit.z < 0 || hit.x > W || hit.z > D) return
      this.opts.onIntent?.({ kind: 'placeNpc', npcKind: this.npcTool, x: round1(hit.x), z: round1(hit.z) })
      return
    }
    if (this.thingTool) {
      const hit = this.groundAt(e.offsetX, e.offsetY)
      if (!hit || hit.x < 0 || hit.z < 0 || hit.x > this.area.width * this.set.cell || hit.z > this.area.depth * this.set.cell) return
      this.opts.onIntent?.({ kind: 'placeThing', model: this.thingTool, x: round2(hit.x), z: round2(hit.z), facing: this.thingFacing })
      return
    }
    {
      const hit = this.groundAt(e.offsetX, e.offsetY)
      const n = hit && !this.tool ? this.npcAt(hit.x, hit.z) : null
      if (n) {
        this.selectNpc(n.id)
        return
      }
      if (this.selectedNpc) this.selectNpc(null)
      const on = this.tool ? null : this.stood.under(this.raycaster)
      const t = on && this.area.things?.[on.id]
      if (t) {
        this.selectThing(t.id)
        if (hit) this.drag = { id: t.id, dx: t.x - hit.x, dz: t.z - hit.z, x: t.x, z: t.z, moved: false }
        return
      }
      if (this.selectedThing) this.selectThing(null)
    }
    const cell = this.cellAt(e.offsetX, e.offsetY)
    if (!cell) return
    if (this.tool) {
      const pl: Placement = { id: '', piece: this.tool, x: cell.x, z: cell.z, rot: this.rot }
      const why = fit(this.set, this.area.width, this.area.depth, this.area.pieces, pl)
      if (why) this.opts.onRefused?.(why)
      else this.opts.onIntent?.({ kind: 'place', piece: this.tool, x: cell.x, z: cell.z, rot: this.rot })
      return
    }
    this.select(this.placementAt(cell.x, cell.z))
  }

  private readonly onPointerUp = (e: PointerEvent) => {
    const at = this.pressedAt
    this.pressedAt = null
    if (!at || e.button !== 0 || !this.eyes.on || this.input.locked) return
    if (Math.hypot(e.clientX - at.x, e.clientY - at.z) < 5) this.useLooked()
  }

  private goTalk(n: Npc): void {
    if (!this.walkNear({ x: n.x, z: n.z })) this.flash('No way there')
    else this.arrival = { kind: 'talk', id: n.id }
  }

  private goThrough(door: Door): void {
    if (!door.link) {
      this.flash('This door leads nowhere yet')
      return
    }
    if (!this.walkNear(door.at)) this.flash('No way there')
    else {
      this.arrival = { kind: 'travel', area: door.link }
      this.via = this.area.pieces[door.id]?.piece ?? this.area.things?.[door.id]?.model ?? ''
    }
  }

  // --- Through the character's eyes ---

  // First person, or the view from above
  seeThroughEyes(on: boolean): void {
    if (on === this.eyes.on || (on && !this.character)) return
    const { camera } = this.orbit
    if (on) {
      this.eyes.open(camera, this.orbit.yaw)
      if (!this.sky) {
        this.sky = new Sky(DIRECTIONS.greater, DIRECTIONS.lesser)
        this.scene.add(this.sky.group)
      }
      this.input.takeMouse()
      this.input.lock()
    } else {
      this.eyes.close(camera)
      this.orbit.yaw = this.eyes.yaw
      this.input.unlock()
      this.relock = false
      this.looked = null
      this.gaze.show(null)
    }
    // One's own body is not seen, only its shadow
    this.character?.group.traverse((o) => o.layers.set(on ? 1 : 0))
    for (const l of [this.sun, this.greaterMoon, this.lesserMoon]) l.shadow.camera.layers.enable(1)
    this.holdKeys()
    this.applyLighting()
    this.updateHint()
  }

  // Coming in, one looks into the area and not at the door behind one
  private faceIn(at: Point): void {
    if (!this.eyes.on) return
    const c = this.set.cell
    const { to } = entryOf([{ id: '', link: '-', at }], at, this.area.width * c, this.area.depth * c)
    this.eyes.moved()
    this.eyes.yaw = Math.atan2(at.x - to.x, at.z - to.z)
    this.eyes.pitch = -0.04
  }

  // Something is open that the player reads or answers
  private get busy(): boolean {
    return (
      this.talk.open ||
      this.keysPage.shown ||
      this.people.shown ||
      this.map.shown ||
      [this.herbal, this.cooking, this.almanacEl, this.journal?.el, this.reading?.el].some((el) => el?.isConnected) ||
      !!this.container.querySelector('[data-card],[data-dream]')
    )
  }

  // The mouse is let go while something is open and caught again after it
  private stepBusy(): boolean {
    const busy = this.busy
    if (busy !== this.wasBusy) {
      this.wasBusy = busy
      if (busy) {
        this.relock = this.input.locked
        this.input.unlock()
      } else if (this.eyes.on && this.relock) {
        this.renderer.canvas.focus()
        this.input.lock()
      }
    }
    return busy
  }

  private stepEyes(dt: number, busy: boolean): void {
    const { eyes } = this
    const at = this.character!.group.position
    eyes.look(dt, this.input, this.keys, !busy)
    // Going by itself, one looks where one goes; in a talk or a fight, at the other
    const foe = this.combat?.target ? this.combat.foes.get(this.combat.target) : undefined
    const to = this.talk.open ? this.faces : foe?.alive ? foe : this.path[0]
    if (to && !this.striding) eyes.toward(to.x - at.x, to.z - at.z, dt)
    // near enough to talk, before one's face is in the other's
    const a = this.arrival
    const n = a?.kind === 'talk' ? this.area.npcs?.[a.id] : undefined
    if (n && Math.hypot(n.x - at.x, n.z - at.z) < 1.9) this.path = []
    eyes.place(this.orbit.camera, at, dt, this.stride, this.moving)
    this.orbit.yaw = eyes.yaw
    if (this.loopTime >= this.lookTick) {
      this.lookTick = this.loopTime + 0.12
      this.looked = busy ? null : this.lookedAt()
    }
    this.gaze.show(busy ? null : (this.looked?.id ?? ''))
  }

  // Who or what stands in the middle of the view and can be seen there
  private lookedAt(): LookedAt | null {
    const me = this.character!.group.position
    const all: (LookedAt & { off: number; x: number; z: number; d: number })[] = []
    const add = (on: LookedAt, at: Point) => {
      const [dx, dz] = [at.x - me.x, at.z - me.z]
      const d = Math.hypot(dx, dz)
      const [far, half] = AIM[on.kind]
      const off = Math.abs(this.eyes.aside(dx, dz))
      if (d < far && off < Math.max(0.05, Math.atan2(half, Math.max(d, 0.5)))) all.push({ ...on, off, x: at.x, z: at.z, d })
    }
    for (const f of this.combat?.foes.values() ?? []) if (f.alive) add({ kind: 'foe', id: f.id }, f)
    for (const n of Object.values(this.area.npcs ?? {})) if (!this.creature(n)) add({ kind: 'talk', id: n.id }, n)
    for (const door of this.doors()) add({ kind: 'door', id: door.id, door }, door.at)
    all.sort((a, b) => (a.kind === 'door' ? 1 : 0) - (b.kind === 'door' ? 1 : 0) || a.off - b.off)
    return all.find((t) => this.sees(t, t.d - (t.kind === 'door' ? 1 : 0.5))) ?? null
  }

  // Whether no wall stands between the eyes and a place on the ground
  private sees(to: Point, far: number): boolean {
    if (far <= 0.3) return true
    const me = this.character!.group.position
    const from = new THREE.Vector3(me.x, me.y + EYES, me.z)
    const way = new THREE.Vector3(to.x, this.stood.floor(to.x, to.z) + 1.3, to.z).sub(from).normalize()
    this.raycaster.set(from, way)
    this.raycaster.near = 0
    this.raycaster.far = far
    const hit = [...this.pieces.values()].some(({ group }) => this.raycaster.intersectObject(group, true).length > 0)
    this.raycaster.far = Infinity
    return !hit
  }

  // A click or the key for it: whoever is looked at is talked to or attacked,
  // and a door gone through
  private useLooked(): void {
    const t = (this.looked = this.lookedAt())
    this.talk.end()
    if (!t) return
    this.arrival = null
    if (t.kind === 'foe') this.fight(t.id)
    else if (t.kind === 'door') this.goThrough(t.door)
    else this.goTalk(this.area.npcs![t.id])
  }

  // Focus, which sharpens the senses, lasts as long as its key is held
  private onKeyUp = (e: Event) => {
    if (!this.focus || (e instanceof KeyboardEvent && !this.keys.of('focus').includes(codeOf(e)))) return
    this.focus = false
    this.updateHint()
  }

  // What a key does in play
  private act(id: ActionId): void {
    switch (id) {
      case 'view':
        return this.seeThroughEyes(!this.eyes.on)
      case 'keys':
        return this.keysPage.toggle()
      case 'act':
        return this.useLooked()
      case 'strike':
      case 'pivot':
      case 'guard':
        if (!this.talk.open) this.setStance(id)
        return
    }
    if (!this.story) return
    switch (id) {
      case 'steps':
        this.storyPanel.shown = !this.storyPanel.shown
        return this.showStory()
      case 'rest':
        return this.rest()
      case 'herbal':
        return this.openHerbal()
      case 'stillness':
        return this.startStillness()
      case 'cook':
        return this.openCooking()
      case 'almanac':
        return this.openAlmanac()
      case 'notes':
        return this.openJournal()
      case 'people':
        return this.people.open()
      case 'map':
        return this.map.toggle()
      case 'focus':
        if (this.focus) return
        this.focus = true
        this.updateHint()
    }
  }

  private onKey = (e: KeyboardEvent) => {
    if (this.playing) {
      if (e.key === 'Escape') this.path = []
      const id = e.ctrlKey || e.metaKey || e.altKey ? null : this.keys.action(codeOf(e))
      if (!id) return
      e.preventDefault() // or a page's search has it typed in, and the arrows scroll
      if (!e.repeat) this.act(id)
      return
    }
    if (this.selectedNpc) {
      const n = this.area.npcs?.[this.selectedNpc]
      if (!n) return
      if (e.key === 'Delete' || e.key === 'Backspace') this.opts.onIntent?.({ kind: 'removeNpc', id: n.id })
      else if (e.key === 'Escape') this.selectNpc(null)
      else if (e.key.startsWith('Arrow') && e.altKey) {
        const d = { ArrowLeft: [-1, 0], ArrowRight: [1, 0], ArrowUp: [0, -1], ArrowDown: [0, 1] }[e.key] ?? [0, 0]
        const W = this.area.width * this.set.cell
        const D = this.area.depth * this.set.cell
        const x = Math.min(W, Math.max(0, n.x + d[0] * 0.5))
        const z = Math.min(D, Math.max(0, n.z + d[1] * 0.5))
        this.opts.onIntent?.({ kind: 'moveNpc', id: n.id, x, z })
        e.preventDefault()
      }
      return
    }
    if (this.thingTool || this.selectedThing) {
      if (this.thingKey(e)) e.preventDefault()
      return
    }
    if (e.key === 'Escape' && this.brush) {
      // first the drag under way, then the brush
      if (this.stroke && !this.stroke.sent) this.unshape()
      else this.setBrush(null)
      return
    }
    if (e.key === 'Escape' && this.npcTool) {
      this.setNpcTool(null)
      return
    }
    if (e.key === 'r' || e.key === 'R') {
      if (this.tool) {
        this.setTool(this.tool, this.rot + (e.shiftKey ? 3 : 1))
      } else if (this.selected) {
        const pl = this.area.pieces[this.selected]
        const rot = (pl.rot + (e.shiftKey ? 3 : 1)) % 4
        const why = fit(this.set, this.area.width, this.area.depth, this.area.pieces, { ...pl, rot })
        if (why) this.opts.onRefused?.(why)
        else this.opts.onIntent?.({ kind: 'move', id: pl.id, rot })
      }
    } else if ((e.key === 'Delete' || e.key === 'Backspace') && this.selected) {
      this.opts.onIntent?.({ kind: 'remove', id: this.selected })
    } else if (e.key === 'Escape') {
      if (this.tool) this.setTool(null)
      else this.select(null)
    } else if (this.selected && e.key.startsWith('Arrow') && e.altKey) {
      // Alt + arrows move the selection a cell
      const pl = this.area.pieces[this.selected]
      const d = { ArrowLeft: [-1, 0], ArrowRight: [1, 0], ArrowUp: [0, -1], ArrowDown: [0, 1] }[e.key] ?? [0, 0]
      const next = { ...pl, x: pl.x + d[0], z: pl.z + d[1] }
      const why = fit(this.set, this.area.width, this.area.depth, this.area.pieces, next)
      if (why) this.opts.onRefused?.(why)
      else this.opts.onIntent?.({ kind: 'move', id: pl.id, x: next.x, z: next.z })
      e.preventDefault()
    }
  }

  // A key for the model in hand or the one selected; whether it did anything
  private thingKey(e: KeyboardEvent): boolean {
    const t = this.selectedThing ? this.area.things?.[this.selectedThing] : undefined
    const turn = e.shiftKey ? -Math.PI / 4 : Math.PI / 4
    if (e.key === 'Escape') {
      if (t && this.drag) {
        this.drag = null
        this.putBack(t.id)
        this.drawSelection()
      } else this.selectThing(null)
    } else if (e.key === 'r' || e.key === 'R') {
      if (this.thingTool) this.setThingTool(this.thingTool, this.thingFacing + turn)
      else if (t) this.opts.onIntent?.({ kind: 'moveThing', id: t.id, facing: round2(turnOf((t.facing ?? 0) + turn)) })
    } else if (t && (e.key === 'Delete' || e.key === 'Backspace')) this.opts.onIntent?.({ kind: 'removeThing', id: t.id })
    else if (t && e.altKey && e.key.startsWith('Arrow')) {
      const d = { ArrowLeft: [-0.5, 0], ArrowRight: [0.5, 0], ArrowUp: [0, -0.5], ArrowDown: [0, 0.5] }[e.key] ?? [0, 0]
      const x = round2(Math.min(this.area.width * this.set.cell, Math.max(0, t.x + d[0])))
      const z = round2(Math.min(this.area.depth * this.set.cell, Math.max(0, t.z + d[1])))
      this.opts.onIntent?.({ kind: 'moveThing', id: t.id, x, z })
    } else return false
    return true
  }

  // The point on the ground under a pixel
  private groundAt(px: number, py: number): THREE.Vector3 | null {
    const canvas = this.renderer.canvas
    const ndc = new THREE.Vector2((px / canvas.clientWidth) * 2 - 1, -(py / canvas.clientHeight) * 2 + 1)
    this.raycaster.setFromCamera(ndc, this.orbit.camera)
    const hit = new THREE.Vector3()
    if (this.land) {
      const { origin: o, direction: d } = this.raycaster.ray
      const at = this.land.hit([o.x, o.y, o.z], [d.x, d.y, d.z])
      return at && hit.set(...at)
    }
    return this.raycaster.ray.intersectPlane(this.plane, hit)
  }

  private cellAt(px: number, py: number): { x: number; z: number } | null {
    const hit = this.groundAt(px, py)
    if (!hit) return null
    const x = Math.floor(hit.x / this.set.cell)
    const z = Math.floor(hit.z / this.set.cell)
    if (x < 0 || z < 0 || x >= this.area.width || z >= this.area.depth) return null
    return { x, z }
  }

  private placementAt(x: number, z: number): string | null {
    for (const pl of Object.values(this.area.pieces)) {
      const p = pieceOf(this.set, pl.piece)
      if (!p) continue
      const t = turned(p, pl.rot)
      if (x >= pl.x && x < pl.x + t.w && z >= pl.z && z < pl.z + t.d) return pl.id
    }
    return null
  }

  // The walk grid from the placed pieces' blockers, each turned and moved
  // with its piece
  private buildWalk(): void {
    const t0 = performance.now()
    const c = this.set.cell
    // rooms (2 m cells) need a finer grid than a field to pass between furniture
    const grid = new WalkGrid(this.area.width * c, this.area.depth * c, c < 5 ? 0.25 : 1)
    const v = new THREE.Vector3()
    for (const { group } of this.pieces.values()) {
      const model = group.children[0]
      const rects = model?.userData.blockers as [number, number, number, number][] | undefined
      if (!rects) continue
      group.updateMatrixWorld(true)
      for (const [x0, z0, x1, z1] of rects) {
        let minX = Infinity
        let minZ = Infinity
        let maxX = -Infinity
        let maxZ = -Infinity
        for (const [x, z] of [
          [x0, z0],
          [x1, z0],
          [x0, z1],
          [x1, z1],
        ]) {
          v.set(x, 0, z)
          model.localToWorld(v)
          minX = Math.min(minX, v.x)
          minZ = Math.min(minZ, v.z)
          maxX = Math.max(maxX, v.x)
          maxZ = Math.max(maxZ, v.z)
        }
        grid.block(minX, minZ, maxX - minX, maxZ - minZ)
      }
    }
    for (const n of Object.values(this.area.npcs ?? {})) if (!this.creature(n)) grid.block(n.x - 0.4, n.z - 0.4, 0.8, 0.8)
    // Nobody climbs a cliff or wades out of their depth
    if (this.land) {
      for (let r = 0; r < grid.rows; r++) {
        for (let k = 0; k < grid.cols; k++) {
          const p = grid.centre(k, r)
          if (!this.land.walk(p.x, p.z) && !this.stood.over(p.x, p.z)) grid.blocked[r * grid.cols + k] = 1
        }
      }
    }
    this.stood.block(grid)
    this.walk = grid
    this.navMs = performance.now() - t0
    // A piece laid on the character, or on its way, moves it aside or finds another way
    const ch = this.character
    if (ch) {
      const at = { x: ch.group.position.x, z: ch.group.position.z }
      const [col, row] = grid.cellOf(at)
      if (!grid.walkable(col, row)) {
        const near = grid.nearestWalkable(at)
        if (near) {
          const p = grid.centre(near[0], near[1])
          ch.group.position.set(p.x, 0, p.z)
        }
      }
      const end = this.path[this.path.length - 1]
      if (end) this.walkTo(end.x, end.z)
    }
  }

  // Where the character starts: the middle of a yard if there is one, else the area's
  private spawnPoint(): Point {
    const c = this.set.cell
    let at: Point = { x: (this.area.width * c) / 2, z: (this.area.depth * c) / 2 }
    for (const pl of Object.values(this.area.pieces)) {
      const p = pieceOf(this.set, pl.piece)
      if (p?.model !== 'yard') continue
      const t = turned(p, pl.rot)
      at = { x: (pl.x + t.w / 2) * c + 2, z: (pl.z + t.d / 2) * c + 2 }
      break
    }
    const near = this.walk?.nearestWalkable(at, 40)
    return near && this.walk ? this.walk.centre(near[0], near[1]) : at
  }

  // Moves the character along its path at walking pace, facing its way
  private stepCharacter(dt: number): void {
    const ch = this.character
    if (!ch) return
    const speed = 4 * this.dayEffect().speed
    this.stepByKeys(ch, speed * dt)
    let budget = speed * dt
    const pos = ch.group.position
    while (budget > 0 && this.path.length) {
      const next = this.path[0]
      const dx = next.x - pos.x
      const dz = next.z - pos.z
      const d = Math.hypot(dx, dz)
      if (d > 1e-4) ch.group.rotation.y = Math.atan2(dx, dz)
      if (d <= budget) {
        pos.x = next.x
        pos.z = next.z
        budget -= d
        this.path.shift()
      } else {
        pos.x += (dx / d) * budget
        pos.z += (dz / d) * budget
        budget = 0
      }
    }
    if (!this.path.length) {
      this.marker.visible = false
      const a = this.arrival
      this.arrival = null
      if (a?.kind === 'talk') {
        const n = this.area.npcs?.[a.id]
        if (n) ch.group.rotation.y = Math.atan2(n.x - pos.x, n.z - pos.z)
        if (!this.talkTo(a.id)) this.flash(`${n?.name ?? 'They'} has nothing to say`)
      } else if (a?.kind === 'travel') {
        this.opts.onTravel?.(a.area)
      }
    }
    const target = this.going ? 1 : 0
    this.moving += (target - this.moving) * Math.min(1, dt * 10)
    this.stride += dt * speed * 2.4 * (this.going ? 1 : 0)
    ch.walk(this.stride, this.moving)
    // The camera follows
    const k = Math.min(1, dt * 4)
    this.orbit.target.x += (pos.x - this.orbit.target.x) * k
    this.orbit.target.z += (pos.z - this.orbit.target.z) * k
  }

  // Walks the character by the keys, as the view has forward and back, and
  // along whatever is in the way
  private stepByKeys(ch: CharacterModel, much: number): void {
    const { keys, input, walk } = this
    const right = keys.axis(input, 'left', 'right')
    const fwd = keys.axis(input, 'back', 'forward')
    this.striding = false
    if (!walk || (!right && !fwd) || this.busy || this.combat?.over === 'fallen') return
    this.striding = true
    this.path = []
    this.arrival = null
    const yaw = this.eyes.on ? this.eyes.yaw : this.orbit.yaw
    const long = Math.hypot(right, fwd)
    const dx = (right * Math.cos(yaw) - fwd * Math.sin(yaw)) / long
    const dz = (-right * Math.sin(yaw) - fwd * Math.cos(yaw)) / long
    const pos = ch.group.position
    // an arm's length is kept, or the eyes would be in the wall
    const free = (x: number, z: number, ax: number, az: number) => walk.walkable(...walk.cellOf({ x, z })) && walk.walkable(...walk.cellOf({ x: x + ax, z: z + az }))
    if (free(pos.x + dx * much, pos.z, Math.sign(dx) * 0.3, 0)) pos.x += dx * much
    if (free(pos.x, pos.z + dz * much, 0, Math.sign(dz) * 0.3)) pos.z += dz * much
    ch.group.rotation.y = this.eyes.on ? yaw + Math.PI : Math.atan2(dx, dz)
  }

  // --- Hearth defence ---

  // Starts a night of hearth defence at a house (an interior area holding a
  // hearth and, by day, a watcher), while playing; length in seconds
  startHearthNight(house: AreaDef, opts: { length?: number; seed?: number; raiders?: number; cell?: number } = {}): boolean {
    const raider = this.book?.play.raider
    if (!this.playing || !raider) return false // who comes is a story's (setStory)
    // A warded hearth lets nothing through
    const warded = this.hearthWarded(house)
    this.hearth = new HearthNight(house, { seed: opts.seed ?? hash(house.id + house.version), length: opts.length, raiders: opts.raiders, cell: opts.cell ?? 2, warded, kind: raider })
    this.hearthSignals = []
    this.nightHud.show(true)
    const watcher = this.hearth.watcher?.name
    this.nightHud.say(this.words('defence')(watcher ? 'watched' : 'unwatched', { watcher: watcher ?? '', house: house.name }))
    this.updateNightHud()
    return true
  }

  // The house as the night has it: whatever came through stands in it
  private withNight(area: AreaDef): AreaDef {
    const h = this.hearth
    if (!h || area.id !== h.house) return area
    // those slain are gone; those still standing keep where they stand
    const npcs = Object.fromEntries(Object.entries(area.npcs ?? {}).filter(([id]) => !id.startsWith('raider-') || h.inside.has(id)))
    for (const f of h.inside.values()) if (!npcs[f.id]) npcs[f.id] = { id: f.id, name: this.book?.pack.creatures[f.kind]?.title ?? '', kind: f.kind, x: f.x, z: f.z, facing: Math.PI }
    return { ...area, npcs }
  }

  private updateNightHud(): void {
    const h = this.hearth
    if (!h) return
    this.nightHud.update(h.left, h.watcher ? { hp: h.watcherHp, max: WATCHER_HP } : null, h.barrel, h.inside.size, this.words('defence'))
  }

  private nightTick = 0
  private stepHearth(dt: number): void {
    const h = this.hearth!
    const present = this.area.id === h.house
    const words = this.words('defence')
    for (const e of h.step(dt, present)) {
      switch (e.kind) {
        case 'whistle': {
          this.hearthSignals.push(e.blasts)
          whistle(e.blasts)
          const meaning = words(({ 1: 'one', 2: 'two', 3: 'three' } as const)[e.blasts])
          this.nightHud.say(words('heard', { meaning, where: words(present ? 'here' : 'away') }))
          this.hud.say(meaning)
          break
        }
        case 'through':
          if (present) {
            this.area = this.withNight(this.area)
            this.syncNpcs()
            if (this.combat) this.combat.addFoe(e.foe)
            else this.startCombat()
            this.hud.say(words('through'))
          }
          break
        case 'settled':
          this.nightHud.say(words('settled'))
          this.hud.say(words('settled'))
          break
        case 'taken': {
          this.nightHud.say(words(h.watcher ? 'taken' : 'takenUnwatched', { watcher: h.watcher?.name ?? '' }))
          const night = this.nightHeld()
          if (night) this.say(night.lost)
          else this.flash(words('lost'))
          break
        }
        case 'dawn': {
          this.nightHud.say(words('dawn'))
          this.flash(words('held'))
          const night = this.nightHeld()
          if (night) this.tell(night.holds)
          break
        }
      }
    }
    this.nightTick -= dt
    if (this.nightTick <= 0) {
      this.nightTick = 0.25
      this.updateNightHud()
    }
  }

  // --- The story ---

  // Plays the story from this area, its start, resuming
  // from the place the server keeps: the steps done, and the area and point
  // the player last stood at (the host travels there through onTravel)
  playStory(place: StoryPlace | null): void {
    if (!this.book) return // there is no story to play (setStory)
    if (this.playing) this.play(false)
    this.story = { area: this.area.id, done: { ...(place?.done ?? {}) }, card: null, items: { ...(place?.items ?? {}) }, picked: { ...(place?.picked ?? {}) }, body: { ...(place?.body ?? this.rules.body) }, clock: { ...(place?.clock ?? (place && this.tale.play.rest && this.tale.rested(place.done) ? sleep(clockStart(this.rules), this.rules) : clockStart(this.rules))) }, told: place?.told ?? '' }
    this.lore = new Lore(this.tale.pack, place?.knows)
    this.loreTick = 0
    // The light and the moons follow the story's clock
    this.storyDay = isDay(this.story.clock, this.rules)
    this.setLighting(this.storyDay ? 'day' : 'night')
    this.setNight(nightOf(this.story.clock, this.rules))
    const at = place?.at ? { x: place.at[0], z: place.at[1] } : null
    this.play(true)
    this.syncNpcs(true) // the foes hide until their step
    if (at && place?.area && place.area !== this.area.id) {
      this.resumeAt = { area: place.area, at }
      this.opts.onTravel?.(place.area)
    } else if (at && this.walk?.walkable(...this.walk.cellOf(at))) {
      this.character?.group.position.set(at.x, 0, at.z)
      this.orbit.target.set(at.x, 0, at.z)
      this.saved = { ...at, t: this.loopTime }
    }
    const next = this.tale.next(this.story.done)
    const begins = this.tale.play.begins
    const opening = this.words('opening')
    this.say(!next ? opening('over') : next === begins?.step || next === begins?.until ? opening('start') : this.tale.step(next).how)
    this.people.setLore(this.lore)
    this.showStory()
    this.updateHint()
  }

  // Marks a step reached, once, with what it gives and spends, and tells the host where
  // Counts a step as done, with what it gives and spends the first time and
  // what follows it, as the server does; the caller sends it and shows it
  private mark(step: string): void {
    const st = this.story
    if (!st || !step || st.done[step]) return
    st.items = this.tale.held(step, st.items)
    st.done[step] = true
    this.follow(step)
  }

  private reach(step: string): void {
    const st = this.story
    if (!st || st.done[step]) return
    this.mark(step)
    const p = this.player()
    this.opts.onStory?.({ step, area: this.area.id, x: round1(p?.x ?? 0), z: round1(p?.z ?? 0), ...this.stateToSave() })
    if (p) this.saved = { x: p.x, z: p.z, t: this.loopTime }
    this.showStory()
    this.updateHint()
  }

  // What follows a step by itself, some seconds after it
  private follow(step: string): void {
    const then = this.tale.step(step).then
    if (!then) return
    setTimeout(() => {
      if (!this.story || this.story.done[then.step]) return
      if (then.sound === 'howl') howl()
      this.tell(then.step)
    }, (then.after ?? 0) * 1000)
  }

  // Reaches a step and says what is said once it is
  private tell(step: string, vars?: Readonly<Record<string, string | number>>): void {
    this.reach(step)
    this.say(this.said(step, vars))
  }

  private said(step: string, vars?: Readonly<Record<string, string | number>>): string {
    return fill(this.tale.step(step).says ?? '', vars)
  }

  // Shows a scene's captions one after another and then reaches its step,
  // while here() still finds the story where they are told
  private playCaptions(scene: string, here: () => AreaViewport['story'], ended?: () => void): void {
    const { lines, every, step, passes } = this.tale.captions(scene)
    lines.forEach((line, i) =>
      setTimeout(() => {
        if (here()) this.say(line)
      }, i * every * 1000),
    )
    setTimeout(() => {
      const st = here()
      ended?.()
      if (!st || st.done[step]) return
      if (passes) st.clock = after(st.clock, passes)
      this.tell(step)
    }, lines.length * every * 1000)
  }

  // Saves where the player stands every 15 s after moving 3 m, and on stopping
  private savePlace(now = false): void {
    const p = this.player()
    if (!this.story || !p) return
    const moved = Math.hypot(p.x - this.saved.x, p.z - this.saved.z)
    const b = roundBody(this.story.body)
    const sb = this.bodySaved
    const bodyMoved = !sb || sb.hum !== b.hum || Math.abs(sb.chill - b.chill) + Math.abs(sb.hunger - b.hunger) >= 5 || !!this.lore?.waiting
    if (!now && ((moved < 3 && !bodyMoved) || this.loopTime - this.saved.t < 15)) return
    if (now && moved < 0.5 && !bodyMoved) return
    this.saved = { x: p.x, z: p.z, t: this.loopTime }
    this.opts.onStory?.({ step: '', area: this.area.id, x: round1(p.x), z: round1(p.z), ...this.stateToSave() })
  }

  // --- The Hum, Chill and Hunger ---

  // The body, the clock and what was learned, sent with every save
  private stateToSave(): { body?: Body; clock?: Clock; knows?: Learned } {
    const st = this.story
    if (!st) return {}
    this.learn()
    const knows = this.lore?.toSave()
    return { ...(knows && { knows }), body: this.bodyToSave(), clock: { day: st.clock.day, hour: Math.round(st.clock.hour * 10) / 10 } }
  }

  private bodyToSave(): Body | undefined {
    if (!this.story) return undefined
    this.bodySaved = roundBody(this.story.body)
    return this.bodySaved
  }

  private humPool(): number {
    return humPool(this.night, this.rules) + this.dayEffect().hum
  }

  // The day's card (none before the first morning)
  private today(): CardDef | null {
    const st = this.story
    return st ? this.tale.dayCard(hash(st.area), st.clock.day) : null
  }

  // What the day's card and what is carried change together
  private dayEffect(): Effect {
    const s = this.storyState()
    return s ? this.tale.effects(s, this.today()) : together([])
  }

  // Each frame of play: the body changes, a breath is drawn, the HUD follows
  private stepBodyFrame(dt: number): void {
    const st = this.story
    if (!st) return
    st.body = aching(stepBody(st.body, dt, this.rules), this.dayEffect().ache) // A dream wound keeps a little Chill
    // The clock runs; dawn and dusk change the light, a new night the moons
    st.clock = stepClock(st.clock, dt, this.rules)
    const day = isDay(st.clock, this.rules)
    if (day !== this.storyDay) {
      this.setLighting(day ? 'day' : 'night')
      if (this.storyDay !== null && !this.slept) this.say(this.words('light')(day ? 'dawn' : 'dusk'))
      this.storyDay = day
      this.slept = false
    }
    if (nightOf(st.clock, this.rules) !== this.night) this.setNight(nightOf(st.clock, this.rules))
    if (this.breath.active) {
      const moving = this.going || !!this.combat || !this.nearHearth()
      if (moving) {
        this.breath.stop()
        this.say(this.words('stillness')('breaks'))
      } else if (this.breath.step(dt)) {
        st.body = breathe(st.body, this.humPool())
        if (!this.stills()) this.tell(this.tale.play.stillness!.step)
        if (st.body.hum >= this.humPool()) {
          this.breath.stop()
          this.say(this.words('stillness')('full', { hum: st.body.hum }))
        }
      }
    }
    const near = this.nearHearth()
    if (near !== this.wasNearHearth) {
      this.wasNearHearth = near
      this.updateHint()
    }
    const today = this.today()
    const card = this.tale.play.card
    const drawn = today && (!card || st.done[card.step]) ? ` · ${this.words('card')('today', { card: today.title, effect: today.effect?.line ?? '' })}` : ''
    this.bodyHud.show(this.tale.open('body', st.done) ? st.body : null, this.humPool(), this.words('body'), clockText(st.clock, this.rules, this.words('light')) + drawn)
  }

  // Whether the player has learned stillness
  private stills(): boolean {
    const step = this.tale.play.stillness?.step
    return !!step && !!this.story?.done[step]
  }

  // B by a hearth: stillness, breath by breath
  private startStillness(): void {
    const st = this.story
    if (!st || !this.tale.open('stillness', st.done)) return
    const words = this.words('stillness')
    if (this.breath.active) {
      this.breath.stop()
      return
    }
    if (this.combat) return this.flash(words('fighting'))
    if (!this.nearHearth()) return this.flash(words('far'))
    if (st.body.hum >= this.humPool()) return this.flash(words('already'))
    this.path = []
    if (!this.stills()) this.say(words('begins', { in: this.rules.hum.breathIn, out: this.rules.hum.breathOut }))
    this.breath.start(this.rules, words)
  }

  // C by a hearth: cook a hot dish from the herbal's herbs
  private openCooking(): void {
    const st = this.story
    if (!st || !this.tale.open('cook', st.done)) return
    if (this.cooking?.isConnected) {
      this.cooking.remove()
      this.cooking = null
      return
    }
    if (!this.nearHearth()) return this.flash(this.words('cooking')('far'))
    this.cooking = showCooking(
      this.container,
      st.items,
      (d) => {
        this.cooking = null
        const takes = [d.herb, ...(d.also ?? [])]
        if (takes.some((item) => (st.items[item] ?? 0) < 1)) return
        for (const item of takes) st.items[item]--
        st.body = cookWith(st.body, d, this.dayEffect())
        // Some dishes end what is held at once, as a poultice does a wound
        const ends = (d.clears ?? []).filter((item) => st.items[item])
        for (const item of ends) st.items[item] = 0
        // And some wait for the night's sleep
        if (d.dream) this.dreamt = d.dream
        const p = this.player()
        const used = (step: string, use: string) => this.opts.onStory?.({ step, area: this.area.id, x: round1(p?.x ?? 0), z: round1(p?.z ?? 0), use, ...this.stateToSave() })
        const step = this.tale.play.cook?.step ?? ''
        this.mark(step)
        this.ateHot = true
        used(step, d.herb)
        for (const item of [...ends, ...(d.also ?? [])]) used('', item)
        this.showStory()
        this.say(`${d.title}. ${d.line}${ends.length && d.cleared ? ` ${d.cleared}` : ''}`)
      },
      this.tale.dishes(this.storyState()!),
      this.words('cooking'),
    )
  }

  // A fight's cadence spends a Hum, once stillness has been learned
  private cadenceAllowed(): boolean {
    const st = this.story
    if (!st || !this.stills()) return !st // outside the story, as before
    return st.body.hum >= 1
  }

  private showStory(): void {
    this.storyPanel.show('Your story', this.story ? this.tale.progress(this.story.done) : [], !!this.story)
  }

  // A line of the story at the top of the view for a while
  private say(text: string): void {
    if (!text) return
    this.caption.textContent = text
    this.caption.style.display = 'block'
    const shown = text
    setTimeout(() => {
      if (this.caption.textContent === shown) this.caption.style.display = 'none'
    }, 9000)
  }

  // The foes of the story's first area wait unseen until their step, and
  // are gone once the fight is won
  private foesHidden(): boolean {
    const st = this.story
    const fight = st && this.tale.play.fight
    if (!fight || this.area.id !== st.area) return false
    return (!!fight.from && !st.done[fight.from]) || !!st.done[fight.step]
  }

  // The talk ended: it may reach a step
  private talkEnded(): void {
    const was = this.talkingWith
    this.talkingWith = ''
    this.updateHint()
    // Some talks end in a step
    const step = this.dialogues[was]?.reaches
    if (!this.story || !step || this.story.done[step]) return
    this.tell(step)
  }

  // The story's places in this area
  private get storyGround(): Ground {
    const w = this.known?.world
    const start = this.story!.area
    if (!w || w.area !== this.area || w.set !== this.set || w.start !== start) {
      this.known = new Ground(this.tale, { area: this.area, set: this.set, start, foes: this.tale.pack.creatures, doors: () => this.doors() }, hash(start))
    }
    return this.known!
  }

  private playState(): Play | null {
    const s = this.storyState()
    return s && { s, picked: this.story!.picked, seen: this.seen }
  }

  // In another area, everything there is come upon anew
  private forgetPlaces(): void {
    this.known = null
    this.near.clear()
    this.begun.clear()
  }

  // Files that were not there have come: what shows them asks again
  filesCame(): void {
    this.stood.refresh()
    this.syncPieces()
    this.redrawThings()
    if (this.story) this.showStory()
  }

  // What stands there is drawn again, from other files
  private redrawThings(): void {
    for (const objects of this.drawn.values()) {
      this.things.remove(...objects)
      objects.forEach(dispose)
    }
    this.drawn.clear()
  }

  // Draws what is new among the story's things and takes away what is gone
  private drawThings(things: readonly Thing[]): void {
    const reveal = things.some((t) => t.hidden) && this.dayEffect().reveal
    const now = new Map(things.map((t) => [`${t.key}${t.hidden && reveal ? '*' : ''} ${t.at.map((a) => `${a.x},${a.z}`).join()}`, t]))
    for (const [key, objects] of this.drawn) {
      if (now.has(key)) continue
      this.things.remove(...objects)
      objects.forEach(dispose)
      this.drawn.delete(key)
    }
    for (const [key, t] of now) {
      if (this.drawn.has(key)) continue
      const { parts } = this.tale.model(t.model)
      const objects = t.at.map((a): THREE.Object3D => {
        const g = buildParts(parts, t.item, this.files)
        g.position.set(a.x, 0, a.z)
        g.rotation.y = a.heading
        g.scale.z = t.length ?? 1
        return g
      })
      if (t.hidden && reveal) objects.push(...t.at.map(glowAt))
      for (const o of objects) o.position.y += this.up(o.position.x, o.position.z)
      if (objects.length) this.things.add(...objects)
      this.drawn.set(key, objects)
    }
  }

  // A reading in place of a talk: three cards, then what to tell them
  private openReading(scene: string, who: string): boolean {
    const st = this.story
    if (!st || this.reading?.el.isConnected) return true
    this.caption.style.display = 'none'
    const def = this.tale.reading(scene)
    const clear = clarity(nightOf(st.clock, this.rules), this.stills(), this.rules) >= this.rules.reading.clear
    this.reading = new ReadingScene(this.container, who, def, clear, this.words('reading'), (told, answer) => {
      this.reading = null
      this.mark(def.step)
      st.told = told
      const p = this.player()
      this.opts.onStory?.({ step: def.step, area: this.area.id, x: round1(p?.x ?? 0), z: round1(p?.z ?? 0), told, ...this.stateToSave() })
      this.showStory()
      this.updateHint()
      this.say(answer)
    })
    return true
  }

  // K: the herbal, once something is gathered; reading it after foraging is a step
  private openHerbal(): void {
    const st = this.story
    const page = st && this.tale.play.herbal
    if (!page) return
    if (this.herbal?.isConnected) {
      this.herbal.remove()
      this.herbal = null
      return
    }
    this.herbal = showHerbal(this.container, st.items, this.tale.herbal(this.storyState()!), this.words('herbal'))
    if (page.step && this.ready(page.step)) this.reach(page.step)
  }

  // Which of the story's areas this is
  private areaId(): string | undefined {
    const w = { area: this.area, set: this.set, start: this.story!.area, foes: this.tale.pack.creatures }
    return Object.values(this.tale.pack.areas).find((a) => isArea(a, w))?.id
  }

  // Going from one place on the map to another takes the time it takes
  // there; by the last area that is on it, since a room in between is not
  private journeyed(): string {
    const { story: st, lore } = this
    const to = st && lore && this.areaId()
    if (!to) return ''
    const { pack } = this.tale
    const from = lore.way.findLast((a) => Object.values(pack.maps ?? {}).some((m) => pinOf(pack, m, a)))
    const days = journey(pack, (m) => this.map.over(m), from, to, st.items)
    if (!days) return ''
    st.clock = arrived(st.clock, days)
    const words = this.words('map')
    return words('travelled', { time: timeText(days, words) })
  }

  // Learns what may be known by now, and where the player is
  private learn(): void {
    const s = this.storyState()
    if (!s || !this.lore) return
    this.loreTick = this.loopTime + 0.5
    const area = this.resumeAt ? undefined : this.areaId()
    this.lore.be(area)
    const more = this.lore.learn(s)
    this.people.refresh()
    this.map.set(this.tale.pack, this.lore, area, s.items)
    if (more) this.updateHint()
  }

  // I: people and places; an id opens it at that one, if it is known
  openPeople(id?: string): void {
    this.people.open(id)
  }

  // What the story has drawn in the area, for tests
  storyLayers(): THREE.Object3D[] {
    return [this.things]
  }

  // Each frame of the story: its clock, its places, and the player's place saved now and then
  private stepStory(): void {
    const st = this.story!
    const p = this.player()
    if (!p) return
    // the first morning, once play has reached where the player rested
    const morning = this.tale.play.card?.step
    if (morning && this.tale.rested(st.done) && this.ready(morning) && !this.resumeAt) {
      const card = drawCard(this.tale.deck, hash(st.area) + 1)
      st.card = card.id
      this.reach(morning)
      showCard(this.container, card, this.words('card'))
      this.say(this.said(morning, { card: card.title }))
    }
    this.stepPlaces(p)
    this.stepSenses(p)
    if (this.loopTime >= this.loreTick) this.learn()
    this.savePlace()
  }

  // Each frame: what is at the character's feet is said, taken, laid and done
  private stepPlaces(p: P): void {
    const g = this.storyGround
    let play = this.playState()!
    const come = new Set<string>() // the places just walked up to
    for (const place of g.places(play.s)) {
      const at = g.near(place, p, play.s)
      const entered = at && !this.near.has(place.id)
      if (entered) come.add(place.id)
      if (at) this.near.add(place.id)
      else this.near.delete(place.id)
      for (const [i, say] of (place.says ?? []).entries()) this.hear(say, `${place.id} ${i}`, entered, play.s)
      if (place.gather) {
        this.gather(place, p)
        play = this.playState()!
      }
    }
    for (const w of g.forWard(play)) {
      if (Math.hypot(p.x - w.x, p.z - w.z) > (this.tale.pack.places[w.place].reach ?? 0)) continue
      this.take(w.item, w.spot, p)
      this.say(w.says)
    }
    this.layWard(come)
    this.lookAt(p)
    this.doHere()
    const offer = this.deeds('rest').find(({ deed }) => deed.hint)?.deed.hint ?? ''
    if (offer !== this.offer) {
      this.offer = offer
      this.updateHint()
    }
    this.drawThings(g.things(this.playState()!))
  }

  private hear(say: Saying, key: string, entered: boolean, s: StoryState): void {
    const so = holds(say.when, s)
    const begins = so && !this.begun.has(key)
    if (so) this.begun.add(key)
    else this.begun.delete(key)
    if (!so || !(say.on === 'enter' ? entered : begins)) return
    const { nights } = say
    const until = (full: number) => {
      const n = full - s.night
      return nights ? fill(n === 0 ? nights.tonight : n === 1 ? nights.tomorrow : nights.later, { nights: n }) : `${n}`
    }
    this.say(fill(say.text, { lesser: until(nextLesserFull(s.night, this.rules)), greater: until(nextGreaterFull(s.night, this.rules)) }))
  }

  // Takes a thing from its spot, and tells the server
  private take(item: string, spot: string, p: P): void {
    const st = this.story!
    st.picked[spot] = true
    st.items[item] = (st.items[item] ?? 0) + 1
    this.opts.onStory?.({ step: '', area: this.area.id, x: round1(p.x), z: round1(p.z), item, spot })
  }

  // Walking up to something that grows or hangs here takes it
  private gather(place: PlaceDef, p: P): void {
    const st = this.story!
    const { gather, reach = 0 } = place
    if (!gather || !this.ready(gather.step)) return
    const spots = this.storyGround.spots(place)
    for (const h of spots) {
      if (st.picked[h.spot] || Math.hypot(p.x - h.x, p.z - h.z) > reach) continue
      this.take(h.herb.id, h.spot, p)
      this.say(fill(gather.says, { herb: h.herb.title, note: h.herb.note }))
      if (spots.every((x) => st.picked[x.spot])) this.tell(gather.step)
    }
  }

  // Walking up to where the next ward goes lays it, or says what it still wants
  private layWard(come: ReadonlySet<string>): void {
    const s = this.storyState()!
    const w = this.tale.nextWard(s)
    if (!w || !come.has(w.at)) return
    if (this.tale.ready(w.id, s)) this.tell(w.id)
    else this.say(w.lacks.find((l) => !(s.items[l.item] > 0))?.says ?? '')
  }

  // Looking at something left here; the last of a step's finds reaches it
  private lookAt(p: P): void {
    const s = this.storyState()!
    const f = this.storyGround.finds(s).find((x) => this.tale.ready(x.step, s) && Math.hypot(x.x - p.x, x.z - p.z) <= FIND_REACH)
    if (!f || this.seen.has(f.id)) return
    this.seen.add(f.id)
    if (this.tale.finds(f.step).every((x) => this.seen.has(x.id))) {
      this.reach(f.step)
      this.say(`${f.text} ${this.said(f.step)}`)
    } else if (f.last) {
      this.seen.delete(f.id)
      this.say(`${f.text} ${f.early ?? ''}`)
    } else this.say(f.text)
  }

  // What can be done where the character stands: by coming here, or by resting
  private deeds(by?: 'rest'): { deed: Deed; step: string }[] {
    const p = this.player()
    const s = this.storyState()
    if (!p || !s) return []
    return this.storyGround.places(s).flatMap((place) =>
      (place.does ?? [])
        .map((deed) => ({ deed, step: deed.step ?? this.tale.endOf(deed.scene ?? '') }))
        .filter(({ deed, step }) => deed.by === by && holds(deed.when, s) && (this.tale.ready(step, s) || (deed.again && s.done[step])) && this.storyGround.near(place, p, s)),
    )
  }

  // Does the first of them; false when there is nothing to do here
  private doHere(by?: 'rest'): boolean {
    const first = this.deeds(by)[0]
    if (!first) return false
    const { deed, step } = first
    if (deed.scene) {
      if (!this.telling && !this.combat) this.showScene(deed.scene)
      return true
    }
    if (deed.waits) this.waitForDarkMoon(step)
    else {
      const hid = this.foesHidden()
      this.reach(step)
      if (this.foesHidden() !== hid) {
        this.syncNpcs(true)
        this.startCombat()
      }
      this.say(this.said(step))
    }
    return true
  }

  // A scene's captions or pages, and then its step
  private showScene(scene: string): void {
    this.telling = true
    if (this.tale.isPages(scene)) {
      this.path = []
      const pages = this.tale.pages(scene)
      this.dream(pages, () => {
        this.telling = false
        this.tell(pages.step)
      })
      return
    }
    // the story object may be replaced by the server's while the days pass:
    // it is read afresh each time
    const area = this.area.id
    this.playCaptions(scene, () => (this.story && this.area.id === area ? this.story : null), () => (this.telling = false))
  }

  // Whether nothing can come up through a house's hearth
  private hearthWarded(house: AreaDef): boolean {
    if (!this.story) return false
    const w = { area: house, set: { interior: true }, start: this.story.area, foes: this.tale.pack.creatures }
    const { places, areas } = this.tale.pack
    return this.tale.laid(this.story.done).some(({ at }) => places[at]?.at.hearthstone && isArea(areas[places[at].area], w))
  }

  // A room is taken, and the days pass to the greater moon's dark
  private waitForDarkMoon(step: string): void {
    const st = this.story!
    st.clock = waitForNewMoon(st.clock, this.rules)
    this.fadeIn()
    if (st.done[step]) this.savePlace(true)
    else this.reach(step)
    // after the clock's own dusk caption, which the jump to evening brings
    setTimeout(() => {
      if (this.story === st) this.say(this.said(step))
    }, 1500)
  }

  // What there is to smell and hear where the player is now
  senseSources(): Source[] {
    const play = this.playState()
    return play ? this.storyGround.senses(play) : []
  }

  // The senses' cues, each at the screen's edge toward its source
  private stepSenses(p: { x: number; z: number }): void {
    if (!this.senses) this.senses = new SensesLayer(this.container)
    const cues = senseCues(p.x, p.z, this.senseSources(), this.focus, this.rules)
    const w = this.container.clientWidth
    const h = this.container.clientHeight
    const cam = this.orbit.camera
    const me = new THREE.Vector3(p.x, this.up(p.x, p.z), p.z).project(cam)
    const at = spread(
      cues.map((c) => {
        // through the eyes, what is ahead is at the top and what is behind at the bottom
        if (this.eyes.on) {
          const aside = this.eyes.aside(Math.cos(c.angle), Math.sin(c.angle))
          return edgePoint(Math.sin(aside), -Math.cos(aside), w, h)
        }
        const q = new THREE.Vector3(p.x + Math.cos(c.angle) * 10, this.up(p.x, p.z), p.z + Math.sin(c.angle) * 10).project(cam)
        return edgePoint(q.x - me.x, me.y - q.y, w, h)
      }),
      h,
    )
    this.senses.show(cues.map((c, i) => ({ ...c, at: at[i] })))
  }

  // The hearth of an interior the character stands by
  private nearHearth(): boolean {
    const p = this.player()
    if (!p || !this.set.interior) return false
    const c = this.set.cell
    return Object.values(this.area.pieces).some((pl) => pl.piece === 'hearth' && Math.hypot((pl.x + 1) * c - p.x, (pl.z + 0.5) * c - p.z) < 3.5)
  }

  // R by a hearth: what can be done here first, then a night to hold, then
  // sleep; the first rest draws the first card
  private rest(): void {
    const st = this.story
    if (!st || this.doHere('rest')) return
    const night = this.tale.nightNow(this.storyState()!, this.blessed())
    if (night) return this.waitForNight(night)
    if (this.tale.rested(st.done)) return this.sleepHere()
    const { step } = this.tale.play.rest!
    if (!this.ready(step)) return
    if (!this.nearHearth()) return this.flash(this.words('sleep')('restFar'))
    const card = drawCard(this.tale.deck, hash(st.area))
    st.card = card.id
    this.reach(step)
    showCard(this.container, card, this.words('card'))
    this.say(this.said(step))
    setTimeout(() => {
      if (this.story === st) st.clock = sleep(st.clock, this.rules)
    }, 4000)
  }

  // R by a hearth while a night can be waited for: the days pass to a night
  // with no moon, and the house is held, here or where the host opens it
  private waitForNight(n: NightDef): void {
    const st = this.story!
    if (!this.nearHearth()) return this.flash(n.far)
    if (this.hearth && !this.hearth.outcome) return this.flash(n.come)
    const night = nextNoMoon(nightOf(st.clock, this.rules) - (n.here ? 0 : 1), this.rules)
    st.clock = { day: dayOf(night, this.rules), hour: n.hour }
    this.slept = true
    this.fadeIn()
    const day = { day: st.clock.day + 1 }
    if (!n.step || st.done[n.step]) this.savePlace(true)
    else this.reach(n.step)
    if (n.here) {
      this.startHearthNight(this.area, { length: n.length, raiders: n.raiders, seed: hash(this.area.id) + night, cell: this.set.cell })
      this.nightHud.say(fill(n.begins ?? '', day))
      this.say(fill(n.says ?? '', day))
      return
    }
    if (n.step) this.say(this.said(n.step, day))
    this.opts.onStoryNight?.()
  }

  // The story's night being held, if this is one
  private nightHeld(): NightDef | null {
    const s = this.storyState()
    const n = s && this.tale.nightNow(s, true)
    return n && (!n.step || s.done[n.step]) ? n : null
  }

  // The view comes back from black after time has passed
  private fadeIn(): void {
    const fade = document.createElement('div')
    fade.style.cssText = 'position:absolute;inset:0;background:#000;opacity:1;transition:opacity 2s;z-index:3;pointer-events:none'
    this.container.appendChild(fade)
    setTimeout(() => (fade.style.opacity = '0'), 600)
    setTimeout(() => fade.remove(), 2800)
  }

  // R by a hearth once night is falling: sleep until morning
  private sleepHere(): void {
    const st = this.story!
    const words = this.words('sleep')
    if (!this.nearHearth()) return this.flash(words('far'))
    if (!canSleep(st.clock, this.rules)) return this.flash(words('early', { hour: this.rules.clock.dusk }))
    st.clock = sleep(st.clock, this.rules)
    this.slept = true
    const card = drawCard(this.tale.deck, hash(st.area) + st.clock.day)
    st.card = card.id
    const step = this.tale.play.sleep?.step
    if (step && (st.done[step] || this.ready(step))) this.reach(step)
    else this.savePlace(true)
    this.fadeIn()
    const line = card.effect?.line
    const morning = words('morning', { day: st.clock.day + 1, card: `${card.title}${line ? `: ${line}` : ''}` })
    const warm = this.ateHot
    this.ateHot = false
    const putAway = () => showCard(this.container, card, this.words('card'))
    // a dream brought on by a dish comes wherever the night is slept
    const brought = this.dreamt && this.tale.pages(this.dreamt)
    if (brought && !st.done[brought.step]) {
      this.dreamt = null
      return this.dream(brought, () => {
        this.reach(brought.step)
        putAway()
        this.say(this.said(brought.step, { morning }))
      })
    }
    const asleep = this.blessed() ? this.tale.asleep(this.storyState()!) : null
    if (asleep) {
      return this.dream(asleep, () => {
        this.reach(asleep.step)
        this.restartCombat()
        putAway()
        this.say(this.said(asleep.step, { morning }))
        this.knock()
      })
    }
    if (this.blessed()) this.knock()
    putAway()
    // a night behind a ward that heals is dreamless; a warm one mends too
    const warded = this.blessed() && this.tale.laid(st.done).some((w) => w.heals && this.storyGround.has(w.at))
    if (warded) st.body = { ...st.body, chill: 0 }
    const hurt = this.tale.mending(st.items)
    const healed = hurt.length > 0 && (warded || warm)
    if (healed) {
      const p = this.player()
      for (const item of hurt) {
        st.items[item] = 0
        this.opts.onStory?.({ step: '', area: this.area.id, x: round1(p?.x ?? 0), z: round1(p?.z ?? 0), use: item, ...this.stateToSave() })
      }
    } else if (warded) this.savePlace(true)
    this.say(words(warded ? (healed ? 'wardedHealed' : 'warded') : healed ? 'healed' : hurt.length ? 'wounded' : 'plain', { morning }))
  }

  private dream(pages: PagesDef, done: () => void): void {
    showDream(this.container, pages, this.words('dream'), done)
  }

  // Whether the area is a blessed place, where sleep brings a dream
  private blessed(): boolean {
    return !!this.story && this.storyGround.blessed
  }

  // A knock in the morning, once whoever comes to go with the player can
  private knock(): void {
    const who = this.tale.companion
    const d = who && this.dialogues[who.dialogue]
    if (!d || !this.ready(who.step)) return
    setTimeout(() => {
      if (!this.playing || !this.story || this.story.done[who.step]) return
      this.talkingWith = d.id
      this.caption.style.display = 'none'
      this.talk.start(d, who.name)
      this.updateHint()
    }, 3500)
  }

  // The companion follows a step behind, and in a fight takes the
  // foe's flank and strikes with the pike on their own time
  private stepCompanion(dt: number): void {
    const ch = this.character
    const def = this.playing && ch && this.story ? this.tale.companion : null
    if (!def || !this.story?.done[def.step]) {
      if (this.companion) this.scene.remove(this.companion.model.group)
      this.companion = null
      return
    }
    if (!this.companion) {
      const model = new CharacterModel(parseInt(def.color.slice(1), 16))
      const p = ch!.group.position
      this.companion = { model, at: { x: p.x - 1, z: p.z - 1 }, cooldown: 1 }
      this.scene.add(model.group)
    }
    const cp = this.companion
    const pos = ch!.group.position
    const c = this.combat
    const foes = c ? [...c.foes.values()].map((f) => ({ id: f.id, x: f.x, z: f.z, alive: f.alive })) : []
    const r = companionStep(def, cp, { x: pos.x, z: pos.z, facing: ch!.group.rotation.y }, foes, c?.target ?? null, dt)
    const moved = Math.hypot(r.at.x - cp.at.x, r.at.z - cp.at.z)
    cp.at = r.at
    cp.cooldown = r.cooldown
    cp.model.group.position.set(r.at.x, 0, r.at.z)
    cp.model.group.rotation.y = r.facing
    cp.model.walk(this.loopTime * 12, moved > 0.002 ? 1 : 0)
    if (r.strike && c && c.over !== 'fallen') {
      const e = c.allyStrike(r.strike, def.polearm, def.aim)
      if (!e) return
      const foe = this.area.npcs?.[r.strike]?.name ?? this.words('fight')('it')
      if (e.kind === 'kill') {
        this.showEvent(e)
        this.hud.say(fill(def.kill, { foe, vital: e.vital ?? 'heart' }))
      } else if (e.kind === 'futile') {
        this.floatText(r.strike, this.words('fight')('ally'), '#b9ad94')
        this.hud.say(fill(def.futile, { foe }))
      } else if (e.kind === 'miss') this.floatText(r.strike, this.words('fight')('parried'), '#8a8a8a')
    }
  }

  // The fight again with the character's skills as they are now
  private restartCombat(): void {
    if (this.combat) this.startCombat()
  }

  // N, the notes: link two that belong together
  openJournal(): void {
    const st = this.story
    if (!st) return
    if (this.journal?.el.isConnected) {
      this.journal.el.remove()
      this.journal = null
      return
    }
    if (!this.tale.open('notes', st.done)) {
      this.say(this.words('notes')('empty'))
      return
    }
    // the day the next night with no moon falls on, for what the notes tell of it
    const day = dayOf(nextNoMoon(nightOf(st.clock, this.rules), this.rules), this.rules) + 1
    const link = (a: string, b: string) => this.tale.link(a, b, { day })
    const concluded = Object.values(this.tale.pack.links).filter((l) => l.step && st.done[l.step]).map((l) => link(l.of[0], l.of[1])!)
    this.journal = new JournalScene(this.container, this.tale.notes(st.done), concluded, link, this.words('notes'), (c) => {
      this.say(c.text)
      if (c.step) this.reach(c.step)
    }, (t) => this.people.named(t))
  }

  // M, the moon almanac
  private openAlmanac(): void {
    const st = this.story
    const page = st && this.tale.play.almanac
    if (!page || !this.tale.open('almanac', st.done)) return
    if (this.almanacEl?.isConnected) {
      this.almanacEl.remove()
      this.almanacEl = null
      return
    }
    this.almanacEl = showAlmanac(this.container, st.clock, this.rules, this.words('almanac'), this.words('light'))
    if (page.step && this.ready(page.step)) this.reach(page.step)
  }

  private flash(text: string): void {
    this.hint.textContent = text
    setTimeout(() => this.updateHint(), 1500)
  }

  private step(dt: number): void {
    const busy = this.stepBusy()
    if (this.playing) this.stepCharacter(dt)
    this.loopTime += dt
    if (this.playing && this.combat) this.stepCombat(Math.min(dt, 0.1))
    if (this.playing && this.hearth) this.stepHearth(dt)
    if (this.playing && this.story) this.stepStory()
    if (this.playing && this.story) this.stepBodyFrame(dt)
    this.stepCompanion(dt)
    this.stand(dt)
    if (this.eyes.on) this.stepEyes(dt, busy)
    else this.orbit.step(dt, this.input)
    this.stepAir(dt)
    this.stepBrush()
    this.stepThing()
    if (this.eyes.on) this.renderer.canvas.style.cursor = 'grab'
    else if (this.playing && this.walk) {
      // The context cursor: a hand where the ground may be walked to
      const g = this.groundAt(this.input.pointerX, this.input.pointerY)
      const ok = g && this.walk.walkable(...this.walk.cellOf({ x: g.x, z: g.z }))
      this.renderer.canvas.style.cursor = ok ? 'pointer' : 'not-allowed'
    }
    this.hover = this.cellAt(this.input.pointerX, this.input.pointerY)
    this.updatePreview()
    this.reportCursor()
    this.input.endStep()
  }

  // Everybody who moves stands on the ground, and the camera looks at it
  private stand(dt: number): void {
    const { target } = this.orbit
    const on = (o: THREE.Object3D | undefined, over = 0) => o && (o.position.y = this.stood.floor(o.position.x, o.position.z) + over)
    on(this.character?.group)
    on(this.companion?.model.group)
    on(this.marker, this.land ? 0.3 : 0.08)
    for (const n of this.npcs.values()) on(n.model.group)
    for (const pile of this.ash.children) on(pile)
    if (this.land) target.y += (this.up(target.x, target.z) - target.y) * Math.min(1, dt * 4)
    else target.y = 0
  }

  // The piece in hand at the hovered cell: its model in a tint, its
  // footprint green or red, and its edges marked by type
  private updatePreview(): void {
    const key = this.tool && this.hover ? `${this.tool}:${this.rot}:${this.hover.x}:${this.hover.z}` : ''
    if (key === this.previewKey) return
    this.previewKey = key
    this.preview.clear()
    if (!this.tool || !this.hover) return
    const p = pieceOf(this.set, this.tool)
    if (!p) return
    const c = this.set.cell
    const pl: Placement = { id: '', piece: this.tool, x: this.hover.x, z: this.hover.z, rot: this.rot }
    const ok = fit(this.set, this.area.width, this.area.depth, this.area.pieces, pl) === ''
    const t = turned(p, pl.rot)
    const model = this.placedModel(pl, c, 7)
    if (model) {
      if (this.land) putOnLand(model, this.land)
      const ghost = new THREE.MeshStandardNodeMaterial({ color: ok ? GOOD : BAD, transparent: true, opacity: 0.45, depthWrite: false, flatShading: true })
      model.traverse((o) => {
        if (o instanceof THREE.Mesh) {
          o.material = ghost
          o.castShadow = false
        }
      })
      model.position.y += 0.1
      this.preview.add(model)
    }
    const outline = new THREE.LineSegments(this.outline(pl.x * c, pl.z * c, t.w * c, t.d * c, 0.5), new THREE.LineBasicNodeMaterial({ color: ok ? GOOD : BAD }))
    this.preview.add(outline)
    // Edge marks: a short bar at each segment's middle, coloured by type
    const marks = (side: 'n' | 'e' | 's' | 'w', list: string[]) => {
      list.forEach((type, i) => {
        const color = EDGE_COLORS[type] ?? 0xffffff
        const len = c * 0.5
        const geo = side === 'n' || side === 's' ? new THREE.BoxGeometry(len, 0.3, 0.6) : new THREE.BoxGeometry(0.6, 0.3, len)
        const m = new THREE.Mesh(geo, new THREE.MeshBasicNodeMaterial({ color }))
        const x0 = pl.x * c
        const z0 = pl.z * c
        if (side === 'n') m.position.set(x0 + (i + 0.5) * c, 0.6, z0 + 0.5)
        if (side === 's') m.position.set(x0 + (i + 0.5) * c, 0.6, z0 + t.d * c - 0.5)
        if (side === 'w') m.position.set(x0 + 0.5, 0.6, z0 + (i + 0.5) * c)
        if (side === 'e') m.position.set(x0 + t.w * c - 0.5, 0.6, z0 + (i + 0.5) * c)
        m.position.y += this.up(m.position.x, m.position.z)
        this.preview.add(m)
      })
    }
    marks('n', t.edges.n)
    marks('e', t.edges.e)
    marks('s', t.edges.s)
    marks('w', t.edges.w)
  }

  private reportCursor(): void {
    const now = performance.now()
    if (!this.opts.onCursor || now - this.cursorTick < 100) return
    const c = this.cursor()
    const r = (v: number) => Math.round(v * 10) / 10
    const key = JSON.stringify([c.x, c.z, c.piece, c.rot, c.selected, r(c.camera.x), r(c.camera.z), r(c.camera.yaw), r(c.camera.distance)])
    if (key === this.lastCursor) return
    this.lastCursor = key
    this.cursorTick = now
    this.opts.onCursor(c)
  }

  private toolChanged(): void {
    this.opts.onToolChange?.({ piece: this.tool, rot: this.rot, selected: this.selected, brush: this.brush })
  }

  // Another person's cursor: their hovered footprint (with the piece in
  // hand, if any) and their selection, in their colour
  private remoteGroup(c: RemoteCursor): THREE.Group {
    const g = new THREE.Group()
    const color = new THREE.Color(c.color)
    const cell = this.set.cell
    const lineMat = new THREE.LineBasicNodeMaterial({ color })
    if (c.x !== null && c.z !== null) {
      let w = 1
      let d = 1
      const p = c.piece ? pieceOf(this.set, c.piece) : undefined
      if (p) {
        const t = turned(p, c.rot ?? 0)
        w = t.w
        d = t.d
      }
      g.add(new THREE.LineSegments(this.outline(c.x * cell, c.z * cell, w * cell, d * cell, 0.7), lineMat))
      g.userData.anchor = new THREE.Vector3((c.x + w / 2) * cell, 2 + this.up((c.x + w / 2) * cell, (c.z + d / 2) * cell), (c.z + d / 2) * cell)
    }
    const sel = c.selected ? this.area.pieces[c.selected] : undefined
    const sp = sel && pieceOf(this.set, sel.piece)
    if (sel && sp) {
      const t = turned(sp, sel.rot)
      g.add(new THREE.LineSegments(this.outline(sel.x * cell, sel.z * cell, t.w * cell, t.d * cell, 0.3), lineMat))
      g.userData.anchor ??= new THREE.Vector3((sel.x + t.w / 2) * cell, 2 + this.up((sel.x + t.w / 2) * cell, (sel.z + t.d / 2) * cell), (sel.z + t.d / 2) * cell)
    }
    const round = c.thing ? this.stood.corners(c.thing) : null
    if (round) {
      g.add(new THREE.LineSegments(this.around(round, 0.3), lineMat))
      const [x, z] = [(round[0].x + round[2].x) / 2, (round[0].z + round[2].z) / 2]
      g.userData.anchor = new THREE.Vector3(x, 2 + this.up(x, z), z)
    }
    return g
  }

  private placeLabels(): void {
    const w = this.renderer.canvas.clientWidth
    const h = this.renderer.canvas.clientHeight
    const v = new THREE.Vector3()
    for (const n of this.npcs.values()) {
      v.copy(n.model.group.position)
      v.y += 2.4
      v.project(this.orbit.camera)
      const visible = v.z < 1 && Math.abs(v.x) < 1.1 && Math.abs(v.y) < 1.1
      // through the eyes, only who is looked at has their name over them
      n.label.style.display = visible && (!this.eyes.on || this.looked?.id === n.label.dataset.npc) ? 'block' : 'none'
      n.label.style.left = `${((v.x + 1) / 2) * w}px`
      n.label.style.top = `${((1 - v.y) / 2) * h}px`
    }
    for (const r of this.remotes.values()) {
      const a = r.group.userData.anchor as THREE.Vector3 | undefined
      if (!a) {
        r.label.style.display = 'none'
        continue
      }
      v.copy(a).project(this.orbit.camera)
      const visible = v.z < 1 && Math.abs(v.x) < 1.1 && Math.abs(v.y) < 1.1
      r.label.style.display = visible ? 'block' : 'none'
      r.label.style.left = `${((v.x + 1) / 2) * w}px`
      r.label.style.top = `${((1 - v.y) / 2) * h}px`
    }
  }

  private updateHint(): void {
    this.hint.textContent = this.talk.open
      ? this.words('hints')('talking')
      : this.playing && this.story && !this.combat
      ? this.storyHints()
      : this.playing && this.combat
      ? this.words('hints')('fighting')
      : this.playing && this.eyes.on
      ? this.words('hints')('eyes')
      : this.playing
      ? this.keys.say('Playing · click the ground or use the keys to walk · click a person to talk · click a door to go through · {key.view} for first person · {key.keys}: keys')
      : this.brush
      ? 'Drag over the land to shape it · right-drag to turn the view · Esc to stop'
      : this.thingTool
      ? 'Click to stand it there · R to turn · Esc to stop'
      : this.selectedThing
      ? 'Drag to move · R to turn · Alt+arrows to nudge · Delete to remove · Esc to deselect'
      : this.npcTool
      ? 'Click to stand a person there · Esc to stop'
      : this.selectedNpc
      ? 'Alt+arrows to move · Delete to remove · Esc to deselect'
      : this.tool
      ? `Placing ${pieceOf(this.set, this.tool)?.title ?? this.tool} · click to place · R to turn · Esc to stop`
      : this.selected
        ? 'R to turn · Alt+arrows to move · Delete to remove · Esc to deselect'
        : 'Pick a piece to place · click a piece to select · right-drag to turn the view · WASD to pan · wheel to zoom'
  }

  // What the story lets the player do now
  private storyHints(): string {
    const { done, clock } = this.story!
    const words = this.words('hints')
    const near = this.nearHearth()
    const { rest } = this.tale.play
    const all = [
      words(this.eyes.on ? 'eyes' : 'story'),
      near && rest && this.ready(rest.step) && words('rest'),
      this.tale.open('herbal', done) && words('herbal'),
      near && this.tale.open('stillness', done) && words('stillness'),
      near && this.tale.open('cook', done) && words('cook'),
      this.tale.open('almanac', done) && words('almanac'),
      near && this.tale.rested(done) && canSleep(clock, this.rules) && words('sleep'),
      this.tale.open('notes', done) && words('notes'),
      !!this.lore?.known.length && words('people'),
      this.map.any && words('map'),
      this.offer,
      this.focus ? words('focusing') : this.tale.open('focus', done) && words('focus'),
    ]
    return all.filter(Boolean).join(' · ')
  }

  // A frame of the loop: a slow machine is given fewer pixels
  private frame(dt: number): void {
    if (this.pace.frame(dt * 1000)) this.renderer.setShare(this.pace.share)
    this.render()
  }

  private render(): void {
    this.fitShadow()
    const night = this.lighting === 'night'
    this.scenery.step(performance.now() / 1000, night || !!this.set.interior, (night ? 0.16 : 1) * this.lit.bright) // a room's hearth burns by day too
    // what would hide the player is seen through
    const me = this.playing && !this.eyes.on && !this.set.interior ? this.character?.group.position : undefined
    weather.seen.value.set(me?.x ?? 0, (me?.y ?? 0) + 1, me?.z ?? 0, me ? 4.5 : 0)
    const inside = !!this.set.interior
    this.ceiling.visible = this.eyes.on && inside
    if (this.sky) {
      this.sky.group.visible = this.eyes.on && !inside
      this.sky.follow(this.orbit.camera)
    }
    this.renderer.render(this.scene, this.orbit.camera)
    this.lastInfo = this.renderer.info()
    this.placeLabels()
    if (this.overlay) {
      const s = this.stats()
      this.overlay.set('backend', s.backend)
      this.overlay.set('frame', `${s.frameMs.toFixed(1)} ms (${s.fps.toFixed(0)} fps)${s.share < 1 ? ` · ${Math.round(s.share * 100)}% of the pixels each way` : ''}`)
      this.overlay.set('draws', `${s.drawCalls} · ${s.triangles.toLocaleString()} tris`)
      this.overlay.set('pieces', `${s.pieces}${this.lighting === 'night' ? ` · ${s.lights} lights` : ''}`)
    }
  }
}

// A rectangle's outline on the ground, lifted by y
function rectLines(x: number, z: number, w: number, d: number, y: number): THREE.BufferGeometry {
  const g = new THREE.BufferGeometry()
  // prettier-ignore
  g.setAttribute('position', new THREE.Float32BufferAttribute([
    x, y, z, x + w, y, z,  x + w, y, z, x + w, y, z + d,
    x + w, y, z + d, x, y, z + d,  x, y, z + d, x, y, z,
  ], 3))
  return g
}

const round2 = (v: number) => Math.round(v * 100) / 100
const turnOf = (v: number) => ((v % (2 * Math.PI)) + 2 * Math.PI) % (2 * Math.PI)

const size = ({ w, d }: { w: number; d: number }) => ({ w, d })

function round1(v: number): number {
  return Math.round(v * 10) / 10
}

// A person's cloak, by their look
function npcColor(n: Npc): number {
  return { farmer: 0x7a6a3a, wife: 0x6b3b4a, child: 0x4a6b5a }[n.kind ?? ''] ?? 0x8a5a3a
}

function hash(s: string): number {
  let h = 2166136261
  for (let i = 0; i < s.length; i++) h = Math.imul(h ^ s.charCodeAt(i), 16777619)
  return h >>> 0
}

function phaseName(m: MoonPhase): string {
  if (m.lit < 0.04) return 'new'
  if (m.lit > 0.96) return 'full'
  const way = m.waxing ? 'waxing' : 'waning'
  if (Math.abs(m.lit - 0.5) < 0.08) return m.waxing ? 'first quarter' : 'last quarter'
  return `${way} ${m.lit > 0.5 ? 'gibbous' : 'crescent'}`
}
