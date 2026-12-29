// The engine's area demo: the sample story's mill laid out
// from the farmland set, edited with the server's fit rules run locally.
// `yarn dev` in frontend/engine serves it at /area.html. ?webgl=1, ?night=1,
// ?play=1 plays the sample story from its start, ?land=1 puts hills and
// water under it, ?big=1 lays out the largest area there may be
import farmland from '../../../backend/features/game/piecesets/farmland.json'
import kitchen from '../../../backend/features/game/piecesets/kitchen.json'
import { AreaViewport } from '../src/area/AreaViewport.ts'
import { fitted, shape, type LandTool } from '../src/area/Land.ts'
import type { StoryPackage } from '../src/story/Package.ts'
import type { AreaDef, PieceSet } from '../src/area/PieceSet.ts'

// The sample story, put together from its files as the server does it
const files = import.meta.glob('../../../backend/features/game/packages/sample/**/*.json', { eager: true, import: 'default' })
const file = (path: string) => files[`../../../backend/features/game/packages/sample/${path}.json`] as object
const folder = (path: string) =>
  Object.fromEntries(
    Object.entries(files)
      .filter(([f]) => f.includes(`/packages/sample/${path}/`))
      .map(([, d]) => [(d as { id: string }).id, d]),
  )
const pack = {
  ...file('game'),
  rules: file('rules'),
  play: file('play'),
  lines: folder('story/lines'),
  steps: folder('story/steps'),
  scenes: folder('story/scenes'),
  notes: folder('journal/notes'),
  links: folder('journal/links'),
  ...Object.fromEntries(['items', 'dialogues', 'creatures', 'cards', 'dishes', 'wards', 'senses', 'finds', 'companions', 'nights', 'areas', 'places', 'props', 'models'].map((f) => [f, folder(f)])),
} as unknown as StoryPackage

const q = new URLSearchParams(location.search)
const sets = { farmland, kitchen } as unknown as Record<string, PieceSet>
const set = sets.farmland
// One of the story's areas as its layout has it, a door's link the area it leads to
const areaOf = (id: string): AreaDef => {
  const { title, layout } = pack.areas[id]
  const { pieceSet, width, depth, pieces, people = [] } = layout!
  return {
    id,
    name: title,
    pieceSet,
    width,
    depth,
    version: 1,
    pieces: Object.fromEntries(pieces.map(({ leads, ...p }, i) => [p.id ?? `p${i}`, { ...p, rot: p.rot ?? 0, id: p.id ?? `p${i}`, link: leads }])),
    npcs: Object.fromEntries(people.map((n, i) => [`n${i}`, { ...n, id: `n${i}` }])),
  }
}
let area = areaOf('mill')
if (q.get('big') === '1') {
  const pieces: AreaDef['pieces'] = {}
  for (let z = 0; z < 64; z++) {
    for (let x = 0; x < 64; x++) {
      const kind = ['grass', 'tree', 'fence', 'grass'][(x * 7 + z * 3) % 4]
      const id = `b${z * 64 + x}`
      if ((x * 5 + z * 11) % 3 === 0) pieces[id] = { id, piece: kind, x, z, rot: 0 }
    }
  }
  area = { ...area, width: 64, depth: 64, pieces, npcs: {} }
}
if (q.get('land') === '1') {
  const { width, depth } = area
  const land = { ...fitted(undefined, width, depth), water: -8 }
  // Hills in the north, a pond in the south west
  for (let x = 0; x <= width; x += 4) shape(land, { tool: 'raise', at: [[x, 0]], reach: 5, by: 6 + (x % 3) * 4 })
  shape(land, { tool: 'raise', at: [[width * 0.8, depth * 0.6]], reach: 6, by: 9 })
  shape(land, { tool: 'lower', at: [[0, depth]], reach: 5, by: 5 })
  area = { ...area, land }
}
let n = 1000
const viewport = await AreaViewport.create(document.getElementById('view') as HTMLElement, {
  set,
  area,
  forceWebGL: q.get('webgl') === '1',
  lighting: q.get('night') === '1' ? 'night' : 'day',
  onRefused: (m) => console.warn(m),
  onTravel: (id) => {
    const to = id === area.id ? area : areaOf(id)
    viewport.travel(to, sets[to.pieceSet])
  },
  onIntent: (i) => {
    const next = { ...area.pieces }
    if (i.kind === 'place') next[`p${n++}`] = { id: `p${n - 1}`, piece: i.piece, x: i.x, z: i.z, rot: i.rot }
    if (i.kind === 'move') next[i.id] = { ...next[i.id], ...Object.fromEntries(Object.entries(i).filter(([k, v]) => k !== 'kind' && v !== undefined)) }
    if (i.kind === 'remove') delete next[i.id]
    area = { ...area, pieces: next, version: area.version + 1 }
    if (i.kind === 'shape') {
      const land = fitted(area.land, area.width, area.depth)
      shape(land, i)
      area = { ...area, land }
    }
    viewport.setArea(area)
  },
})
const palette = document.getElementById('palette') as HTMLElement
for (const p of [{ id: '', title: 'Select' }, ...set.pieces]) {
  const b = document.createElement('button')
  b.textContent = p.title
  b.onclick = () => viewport.setTool(p.id || null)
  palette.appendChild(b)
}
for (const tool of ['raise', 'lower', 'smooth', 'level'] as LandTool[]) {
  const b = document.createElement('button')
  b.textContent = tool
  b.onclick = () => viewport.setBrush({ tool, reach: 3, by: 1 })
  palette.appendChild(b)
}
;(window as unknown as { viewport: AreaViewport }).viewport = viewport
if (q.get('play') === '1') {
  viewport.setDialogues(pack.dialogues as Parameters<typeof viewport.setDialogues>[0])
  viewport.setStory(pack)
  viewport.play(true)
  viewport.playStory(null)
}
