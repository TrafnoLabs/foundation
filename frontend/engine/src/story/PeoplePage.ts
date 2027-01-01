import { Lore } from './Lore.ts'
import type { ItemDef, LoreDef } from './Package.ts'
import { PeopleAndPlaces, PeopleButton, withNames } from './PeopleAndPlaces.ts'
import { ModelView } from './ModelView.ts'
import { buildParts, dispose, type ModelDef, type PartFiles } from './Props.ts'
import type { Say } from './Words.ts'

// People and places as a view has it, an area's or a world's: the button,
// the page, the names to press, and the models that turn on it.

export interface Looks {
  model: (id: string) => ModelDef | undefined
  item?: (id: string) => ItemDef | undefined
  files?: PartFiles
  forceWebGL?: boolean
  closed?: () => void // what was looked at is then saved
  closes?: (e: KeyboardEvent) => boolean
}

export class PeoplePage {
  private readonly container: HTMLElement
  private readonly words: Say<'people'>
  private readonly looks: Looks
  private readonly button: PeopleButton
  private lore: Lore | null = null
  private page: PeopleAndPlaces | null = null

  constructor(container: HTMLElement, words: Say<'people'>, looks: Looks) {
    this.container = container
    this.words = words
    this.looks = looks
    this.button = new PeopleButton(container, words, () => this.open())
  }

  // What the player knows; null while nothing is played
  setLore(lore: Lore | null): void {
    if (this.lore !== lore) this.page?.close()
    this.lore = lore
    this.refresh()
  }

  refresh(): void {
    this.button.show(this.lore)
  }

  get shown(): boolean {
    return !!this.page
  }

  // Opens it, at one entry when an id is given; again without one closes it
  open(id?: string): void {
    if (this.page) {
      if (id) this.page.read(id)
      else this.page.close()
      return
    }
    if (!this.lore?.known.length) return
    this.page = new PeopleAndPlaces(this.container, this.lore, { words: this.words, picture: (l, into) => this.picture(l, into), onClose: () => this.closed(), closes: this.looks.closes }, id)
    this.refresh()
  }

  private closed(): void {
    this.page = null
    this.looks.closed?.()
  }

  // A text with what is known in it to press
  named(text: string): Node | string {
    return this.lore ? withNames(this.lore.pieces(text), (id) => this.open(id)) : text
  }

  dispose(): void {
    this.page?.close()
    this.button.dispose()
  }

  private picture(l: LoreDef, into: HTMLElement): (() => void) | null {
    const def = (l.models ?? []).map((id) => this.looks.model(id)).find((m) => m)
    if (!def) return null
    const color = (l.items ?? []).map((id) => this.looks.item?.(id)?.color).find((c) => c)
    const model = buildParts(def.parts, color ? parseInt(color.slice(1), 16) : undefined, this.looks.files)
    let gone = false
    let view: ModelView | undefined
    ModelView.of(into, model, '#d9c9a5', true, this.looks.forceWebGL).then(
      (v) => {
        if (gone) v.dispose()
        else view = v
      },
      () => into.remove(), // without a renderer there are still the words
    )
    return () => {
      gone = true
      view?.dispose()
      dispose(model)
    }
  }
}
