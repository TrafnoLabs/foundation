import type { GameFiles } from '../story/Files.ts'
import type { StoryPackage } from '../story/Package.ts'
import type { Layout } from '../story/Places.ts'
import { AreaViewport, type Sight } from './AreaViewport.ts'
import type { AreaDef, PieceSet } from './PieceSet.ts'

// One picture of an area as it was laid out (forge 394g-3): from above with
// north up, and from where a player comes in. It is what a place is held
// against its words by, and what people see before they take it.

const cell = 768
const sights: readonly [Sight, string][] = [
  ['above', 'From above, north up'],
  ['entered', 'From where a player comes in'],
]

// A layout as an area of its own, which nothing else knows
export function areaOf(l: Layout, name = ''): AreaDef {
  const known = <T extends object>(all: readonly T[] = []) =>
    Object.fromEntries(
      all.map((t, i) => {
        const id = ('id' in t && typeof t.id === 'string' && t.id) || `n${i}`
        return [id, { ...t, id }]
      }),
    )
  const led = <T extends { leads?: string }>({ leads, ...t }: T) => ({ ...t, ...(leads && { link: leads }) })
  return {
    id: 'sheet',
    name,
    pieceSet: l.pieceSet,
    width: l.width,
    depth: l.depth,
    pieces: known(l.pieces.map((p) => ({ ...led(p), rot: p.rot ?? 0 }))),
    npcs: known(l.people),
    things: known((l.things ?? []).map(led)),
    ...(l.land && { land: l.land }),
    ...(l.air && { air: l.air }),
    version: 0,
  }
}

export async function areaSheet(layout: Layout, set: PieceSet, game: Pick<StoryPackage, 'models' | 'assets'>, openFile?: ConstructorParameters<typeof GameFiles>[0], forceWebGL = false): Promise<Blob> {
  const host = document.createElement('div')
  host.style.cssText = `position:fixed;left:-${cell * 4}px;top:0;width:${cell}px;height:${cell}px;overflow:hidden;pointer-events:none`
  document.body.append(host)
  let view: AreaViewport | undefined
  try {
    view = await AreaViewport.create(host, { set, area: areaOf(layout), stats: false, openFile, forceWebGL })
    view.setModels(game.models, game.assets)
    await view.whole()
    const sheet = document.createElement('canvas')
    sheet.width = cell * 2
    sheet.height = cell
    const g = sheet.getContext('2d')!
    g.font = '600 24px sans-serif'
    g.textBaseline = 'middle'
    for (const [i, [sight, words]] of sights.entries()) {
      g.drawImage(view.see(sight), i * cell, 0, cell, cell)
      g.fillStyle = 'rgba(20,22,26,0.7)'
      g.fillRect(i * cell, 0, g.measureText(words).width + 28, 40)
      g.fillStyle = '#ffffff'
      g.fillText(words, i * cell + 14, 21)
    }
    return await new Promise<Blob>((ok, no) => sheet.toBlob((b) => (b ? ok(b) : no(new Error('the picture of it could not be made'))), 'image/jpeg', 0.88))
  } finally {
    view?.dispose()
    host.remove()
  }
}
