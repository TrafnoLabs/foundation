import type { Lore, Piece } from './Lore.ts'
import type { LoreDef } from './Package.ts'
import type { Say } from './Words.ts'

// People and places: a page of the journal with what the player has learned
// of the game's world, by kind, searched, each with its picture where it has
// one. A name of something known, on the page or in a talk or a note, is
// pressed to read of it; a name of anything else is only its words. Pure DOM.

// The text with the names in it to press
export function withNames(pieces: readonly Piece[], open: (id: string) => void): DocumentFragment {
  const out = document.createDocumentFragment()
  for (const p of pieces) {
    if (!p.lore) {
      out.append(p.text)
      continue
    }
    const id = p.lore
    const b = document.createElement('button')
    b.type = 'button'
    b.dataset.loreName = id
    b.textContent = p.text
    b.style.cssText = 'display:inline;padding:0;border:0;background:none;color:inherit;font:inherit;text-align:inherit;cursor:pointer;text-decoration:underline dotted;text-underline-offset:3px'
    b.addEventListener('click', (e) => {
      e.stopPropagation()
      open(id)
    })
    out.append(b)
  }
  return out
}

const NARROW = 620 // px of the view, below which the page is all of it

export interface PeopleOptions {
  words: Say<'people'>
  // Draws what something looks like into a box and gives how to end it;
  // nothing when it has no picture
  picture?: (l: LoreDef, into: HTMLElement) => (() => void) | null
  onClose?: () => void
  closes?: (e: KeyboardEvent) => boolean // the key that opened it closes it too
}

export class PeopleAndPlaces {
  readonly el: HTMLDivElement
  private readonly lore: Lore
  private readonly opts: PeopleOptions
  private readonly fresh: ReadonlySet<string> // new when the page was opened
  private readonly list = document.createElement('div')
  private readonly page = document.createElement('div')
  private readonly back: HTMLButtonElement
  private readonly search = document.createElement('input')
  private readonly observer: ResizeObserver
  private readonly before: Element | null
  private reading: string | null = null
  private endPicture: (() => void) | null = null
  private narrow = false

  constructor(container: HTMLElement, lore: Lore, opts: PeopleOptions, id?: string) {
    this.lore = lore
    this.opts = opts
    this.fresh = new Set(lore.fresh)
    this.before = document.activeElement
    lore.look()
    const { words } = opts
    this.el = document.createElement('div')
    this.el.dataset.people = ''
    this.el.setAttribute('role', 'dialog')
    this.el.setAttribute('aria-label', words('title'))
    const head = document.createElement('div')
    head.style.cssText = 'display:flex;align-items:center;gap:8px;flex:none;margin-bottom:8px'
    const title = document.createElement('div')
    title.style.cssText = 'font:600 17px Georgia,serif;flex:1;min-width:0'
    title.textContent = words('title')
    this.back = this.button('‹', words('back'), () => this.read(null))
    this.back.dataset.peopleBack = ''
    const close = this.button('✕', words('close'), () => this.close())
    close.dataset.peopleClose = ''
    head.append(this.back, title, close)
    this.search.type = 'search'
    this.search.placeholder = words('search')
    this.search.setAttribute('aria-label', words('search'))
    this.search.style.cssText =
      'flex:none;width:100%;box-sizing:border-box;margin-bottom:8px;padding:8px 10px;border:1px solid rgba(58,42,24,0.35);border-radius:4px;background:rgba(255,255,255,0.45);color:inherit;font:16px Georgia,serif'
    this.search.addEventListener('input', () => {
      if (this.narrow) this.reading = null
      this.draw()
    })
    const body = document.createElement('div')
    body.style.cssText = 'display:flex;gap:16px;flex:1;min-height:0'
    this.page.dataset.lorePage = ''
    body.append(this.list, this.page)
    this.el.append(head, this.search, body)
    // what is typed here is not play
    window.addEventListener('keydown', this.onKey, true)
    container.append(this.el)
    this.observer = new ResizeObserver(() => this.fit(container))
    this.observer.observe(container)
    this.fit(container)
    this.read(id ?? null)
    if (!this.narrow) this.search.focus({ preventScroll: true })
    else close.focus({ preventScroll: true })
  }

  // Opens one that is known; null, the list
  read(id: string | null): void {
    this.reading = id && this.lore.get(id) ? id : null
    this.draw()
    if (this.reading) this.page.scrollTop = 0
  }

  close(): void {
    if (!this.el.isConnected) return
    this.observer.disconnect()
    this.endPicture?.()
    window.removeEventListener('keydown', this.onKey, true)
    this.el.remove()
    if (this.before instanceof HTMLElement) this.before.focus({ preventScroll: true })
    this.opts.onClose?.()
  }

  private fit(container: HTMLElement): void {
    this.narrow = container.clientWidth < NARROW
    this.el.dataset.full = String(this.narrow)
    this.el.style.cssText =
      'position:absolute;z-index:6;display:flex;flex-direction:column;box-sizing:border-box;background:#efe3c8;color:#3a2a18;font:14px/1.5 Georgia,serif;' +
      (this.narrow
        ? 'inset:0;padding:12px 14px'
        : 'left:50%;top:50%;transform:translate(-50%,-50%);width:min(720px,calc(100% - 32px));height:min(520px,calc(100% - 40px));padding:16px 18px;border-radius:6px;box-shadow:0 8px 30px rgba(0,0,0,.6)')
    this.arrange()
  }

  // Side by side, or on a narrow view one after the other
  private arrange(): void {
    const alone = this.narrow && !!this.reading
    this.back.style.display = alone ? '' : 'none'
    this.list.style.cssText = `overflow-y:auto;${this.narrow ? 'flex:1' : 'flex:0 0 230px'};display:${alone ? 'none' : 'block'}`
    this.page.style.cssText = `overflow-y:auto;flex:1;min-width:0;display:${this.narrow && !alone ? 'none' : 'block'}`
  }

  private draw(): void {
    this.arrange()
    const { words } = this.opts
    const kinds = this.lore.search(this.search.value)
    this.list.replaceChildren()
    for (const { kind, lore } of kinds) {
      const k = document.createElement('div')
      k.style.cssText = 'font:11px system-ui,sans-serif;letter-spacing:0.08em;text-transform:uppercase;opacity:0.7;margin:10px 0 4px'
      k.textContent = words(kind)
      this.list.append(k, ...lore.map((l) => this.row(l)))
    }
    if (!kinds.length) this.list.append(words(this.lore.known.length ? 'none' : 'empty'))
    this.endPicture?.()
    this.endPicture = null
    this.page.replaceChildren()
    const l = this.reading && this.lore.get(this.reading)
    if (l) this.write(l)
  }

  private row(l: LoreDef): HTMLButtonElement {
    const b = document.createElement('button')
    b.type = 'button'
    b.dataset.lore = l.id
    const now = l.id === this.reading
    b.setAttribute('aria-current', String(now))
    b.style.cssText = `display:flex;align-items:center;gap:8px;width:100%;min-height:${this.narrow ? 44 : 32}px;margin:3px 0;padding:4px 10px;border:1px solid rgba(58,42,24,0.25);border-radius:4px;background:${now ? 'rgba(176,138,74,0.35)' : 'none'};color:inherit;font:inherit;text-align:left;cursor:pointer`
    const t = document.createElement('span')
    t.style.cssText = 'flex:1;min-width:0;overflow-wrap:anywhere'
    t.textContent = l.title
    b.append(t)
    if (this.fresh.has(l.id)) {
      const mark = document.createElement('span')
      mark.dataset.new = ''
      mark.style.cssText = 'flex:none;padding:0 6px;border-radius:8px;background:#8a3a1e;color:#fff;font:11px/16px system-ui,sans-serif'
      mark.textContent = this.opts.words('new')
      b.append(mark)
    }
    b.addEventListener('click', () => this.read(l.id))
    return b
  }

  private write(l: LoreDef): void {
    const { words, picture } = this.opts
    const title = document.createElement('div')
    title.style.cssText = 'font:600 19px Georgia,serif;margin-bottom:6px;overflow-wrap:anywhere'
    title.textContent = l.title
    this.page.append(title)
    const box = document.createElement('div')
    box.dataset.lorePicture = ''
    box.style.cssText = 'height:200px;margin-bottom:10px;border-radius:4px;overflow:hidden;background:#d9c9a5'
    this.endPicture = picture?.(l, box) ?? null
    if (this.endPicture) this.page.append(box)
    for (const part of l.text.split(/\n{2,}/)) {
      const p = document.createElement('p')
      p.dataset.loreText = ''
      p.style.cssText = 'margin:0 0 10px;white-space:pre-line;overflow-wrap:anywhere'
      p.append(withNames(this.lore.pieces(part, l.id), (id) => this.read(id)))
      this.page.append(p)
    }
    const areas = this.lore.where(l)
    if (areas.length) {
      const w = document.createElement('div')
      w.dataset.loreWhere = ''
      w.style.cssText = 'font-style:italic;opacity:0.8'
      w.append(withNames(this.lore.pieces(words('where', { areas: areas.join(', ') }), l.id), (id) => this.read(id)))
      this.page.append(w)
    }
  }

  private button(text: string, label: string, press: () => void): HTMLButtonElement {
    const b = document.createElement('button')
    b.type = 'button'
    b.textContent = text
    b.setAttribute('aria-label', label)
    b.title = label
    b.style.cssText = 'flex:none;width:44px;height:44px;margin:-8px;border:0;background:none;color:inherit;font:20px system-ui,sans-serif;cursor:pointer'
    b.addEventListener('click', press)
    return b
  }

  private readonly onKey = (e: KeyboardEvent) => {
    e.stopImmediatePropagation()
    const typing = document.activeElement === this.search
    if (e.key === 'Escape' || (!typing && !e.ctrlKey && !e.metaKey && !e.altKey && (this.opts.closes ? this.opts.closes(e) : e.key.toLowerCase() === 'i'))) {
      this.close()
      e.preventDefault()
    }
  }
}

// What opens the page: shown while something is known, with how much of it is new
export class PeopleButton {
  private readonly el = document.createElement('button')
  private readonly words: Say<'people'>
  private drawn = ''

  constructor(container: HTMLElement, words: Say<'people'>, press: () => void) {
    this.words = words
    this.el.type = 'button'
    this.el.dataset.peopleOpen = ''
    this.el.style.cssText =
      'position:absolute;right:10px;bottom:100px;white-space:nowrap;z-index:2;display:none;min-height:44px;padding:6px 12px;border:1px solid #6b5a43;border-radius:6px;background:rgba(16,14,12,0.85);color:#eadfc8;font:13px Georgia,serif;cursor:pointer'
    this.el.addEventListener('click', press)
    container.append(this.el)
  }

  show(lore: Lore | null): void {
    const known = lore?.known.length ?? 0
    const n = lore?.fresh.length ?? 0
    const text = !known ? '' : n ? this.words('openNew', { count: n }) : this.words('open')
    if (text === this.drawn) return
    this.drawn = text
    this.el.style.display = text ? 'block' : 'none'
    this.el.textContent = text
  }

  dispose(): void {
    this.el.remove()
  }
}
