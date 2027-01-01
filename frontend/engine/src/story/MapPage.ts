import type { Lore, Loreful } from './Lore.ts'
import type { MapDef } from './Package.ts'
import type { Say } from './Words.ts'
import { drawMap, mapsKnown, Ways, wayOn, type By, type MapPin } from './WorldMap.ts'

// The map a player unfolds (forge 394g-1): the places they know of, where
// they are, the way behind them and how far the rest is. A place pressed is
// read of in People and places.

export interface MapPageOptions {
  words: Say<'map'>
  open: (lore: string) => void // reads of a place
  closes?: (e: KeyboardEvent) => boolean // the key that opened it closes it too
  picture: (asset: string) => Promise<string> // the address of a map's own picture, let go once it is not shown
}

const NARROW = 620 // px of the view, below which the page is all of it

export class MapPage {
  private readonly container: HTMLElement
  private readonly opts: MapPageOptions
  private readonly button = document.createElement('button')
  private readonly ways = new Map<MapDef, Ways>()
  private readonly observer: ResizeObserver
  private pack: Loreful = {}
  private lore: Lore | null = null
  private area: string | undefined
  private items: Readonly<Record<string, number>> = {}
  private el: HTMLDivElement | null = null
  private map = '' // the one shown, once another was chosen
  private before: Element | null = null
  private url = ''

  constructor(container: HTMLElement, opts: MapPageOptions) {
    this.container = container
    this.opts = opts
    this.button.type = 'button'
    this.button.dataset.mapOpen = ''
    this.button.textContent = opts.words('open')
    this.button.style.cssText =
      'position:absolute;right:10px;bottom:152px;white-space:nowrap;z-index:2;display:none;min-height:44px;padding:6px 12px;border:1px solid #6b5a43;border-radius:6px;background:rgba(16,14,12,0.85);color:#eadfc8;font:13px Georgia,serif;cursor:pointer'
    this.button.addEventListener('click', () => this.toggle())
    container.append(this.button)
    this.observer = new ResizeObserver(() => this.el && this.fit())
    this.observer.observe(container)
  }

  // What the player knows, where they are and what they hold; no lore while
  // nothing is played
  set(pack: Loreful, lore: Lore | null, area?: string, items: Readonly<Record<string, number>> = {}): void {
    if (pack.maps !== this.pack.maps) this.ways.clear()
    this.pack = pack
    this.lore = lore
    this.area = area
    this.items = items
    if (!lore) this.close()
    this.button.style.display = this.any ? 'block' : 'none'
  }

  // Whether there is a map to unfold
  get any(): boolean {
    return !!this.lore && mapsKnown(this.pack, this.lore, this.area).length > 0
  }

  get shown(): boolean {
    return !!this.el
  }

  // The ways over a map, found once
  over(m: MapDef): Ways {
    let w = this.ways.get(m)
    if (!w) this.ways.set(m, (w = new Ways(m)))
    return w
  }

  toggle(): void {
    if (this.el) return this.close()
    if (!this.any) return
    this.before = document.activeElement
    this.map = ''
    this.el = document.createElement('div')
    this.el.dataset.map = ''
    this.el.setAttribute('role', 'dialog')
    this.el.setAttribute('aria-label', this.opts.words('title'))
    window.addEventListener('keydown', this.onKey, true)
    this.container.append(this.el)
    this.draw()
    this.el.querySelector<HTMLElement>('[data-map-close]')?.focus({ preventScroll: true })
  }

  close(): void {
    if (!this.el) return
    window.removeEventListener('keydown', this.onKey, true)
    this.el.remove()
    this.el = null
    this.letGo()
    if (this.before instanceof HTMLElement) this.before.focus({ preventScroll: true })
  }

  dispose(): void {
    this.close()
    this.observer.disconnect()
    this.button.remove()
  }

  private letGo(): void {
    if (this.url) URL.revokeObjectURL(this.url)
    this.url = ''
  }

  private draw(): void {
    const { el, lore } = this
    if (!el || !lore) return
    const { words } = this.opts
    const all = mapsKnown(this.pack, lore, this.area)
    const now = all.find((m) => m.map.id === this.map) ?? all[0]
    if (!now) return this.close()
    this.map = now.map.id
    this.letGo()

    const head = document.createElement('div')
    head.style.cssText = 'display:flex;align-items:center;gap:6px;flex:none;margin-bottom:8px;flex-wrap:wrap'
    const title = document.createElement('div')
    title.style.cssText = 'font:600 17px Georgia,serif;flex:1;min-width:0;overflow-wrap:anywhere'
    title.textContent = now.map.title
    head.append(title)
    if (all.length > 1) {
      for (const m of all) {
        const b = pressed(m.map.title, () => {
          this.map = m.map.id
          this.draw()
        })
        b.dataset.mapPick = m.map.id
        b.setAttribute('aria-pressed', String(m === now))
        if (m === now) b.style.background = 'rgba(176,138,74,0.35)'
        head.append(b)
      }
    }
    const close = pressed('✕', () => this.close())
    close.dataset.mapClose = ''
    close.title = words('close')
    close.setAttribute('aria-label', words('close'))
    head.append(close)

    const sheet = document.createElement('div')
    sheet.dataset.mapSheet = ''
    const way = wayOn(this.pack, now.map, lore.way)
    const known = new Map(now.pins.map((p) => [p.id, p]))
    const legs = way.slice(1).flatMap((id, i) => {
      const [a, b] = [known.get(way[i]), known.get(id)]
      return a && b ? [this.over(now.map).trip(a.at, b.at, 'foot')?.path ?? [a.at, b.at]] : []
    })
    const paint = (picture?: string) => {
      sheet.innerHTML = drawMap(now.map, { pins: now.pins, here: now.here?.id, way: legs, picture, words: { here: words('here'), north: words('north') } })
      sheet.firstElementChild?.setAttribute('style', 'display:block;width:100%;height:auto;border-radius:3px')
      for (const g of sheet.querySelectorAll<SVGGElement>('[data-pin]')) {
        g.style.cursor = 'pointer'
        g.addEventListener('click', () => this.read(g.dataset.pin!))
      }
    }
    paint()
    const { picture } = now.map
    if (picture) {
      this.opts.picture(picture).then(
        (url) => {
          if (this.el !== el || !sheet.isConnected) return URL.revokeObjectURL(url)
          this.url = url
          paint(url)
        },
        () => {}, // without it there is the land, or only the places
      )
    }

    const away = document.createElement('div')
    away.dataset.mapAway = ''
    away.style.cssText = 'display:flex;flex-wrap:wrap;gap:6px;margin-top:10px'
    if (now.here) {
      const h = document.createElement('div')
      h.style.cssText = 'width:100%;font:11px system-ui,sans-serif;letter-spacing:0.08em;text-transform:uppercase;opacity:0.7'
      h.textContent = `${words('here')}: ${now.here.title}. ${words('away')}`
      away.append(h, ...this.far(now.map, now.here, now.pins))
    }
    el.replaceChildren(head, sheet, away)
    this.fit()
  }

  // Every other place with how long it takes there, the nearest first
  private far(m: MapDef, here: MapPin, pins: readonly MapPin[]): HTMLElement[] {
    const { words } = this.opts
    const by: By = m.horse && this.items[m.horse] ? 'horse' : 'foot'
    return pins
      .filter((p) => p.id !== here.id)
      .map((p) => ({ p, days: this.over(m).trip(here.at, p.at, by)?.days ?? Infinity }))
      .sort((a, b) => a.days - b.days)
      .map(({ p, days }) => {
        const b = pressed(isFinite(days) ? words(by, { place: p.title, time: timeText(days, words) }) : words('noWay', { place: p.title }), () => this.read(p.id))
        b.dataset.mapPlace = p.id
        return b
      })
  }

  private read(lore: string): void {
    this.close()
    this.opts.open(lore)
  }

  private fit(): void {
    const { el } = this
    if (!el) return
    const { clientWidth: w, clientHeight: h } = this.container
    const narrow = w < NARROW
    // wide enough to be read, and no taller than the view
    const wide = narrow ? 0 : Math.min(860, w - 32, ((h - 190) * 4) / 3 + 36)
    el.style.cssText =
      'position:absolute;z-index:6;overflow-y:auto;box-sizing:border-box;background:#efe3c8;color:#3a2a18;font:14px/1.5 Georgia,serif;' +
      (narrow ? 'inset:0;padding:12px 14px' : `left:50%;top:50%;transform:translate(-50%,-50%);width:${Math.max(420, wide)}px;max-height:calc(100% - 24px);padding:14px 18px;border-radius:6px;box-shadow:0 8px 30px rgba(0,0,0,.6)`)
    const sheet = el.querySelector<HTMLElement>('[data-map-sheet]')
    const svg = sheet?.firstElementChild
    if (!sheet || !(svg instanceof SVGElement)) return
    // on a phone it is drawn large, and moved about under the finger
    sheet.style.cssText = narrow ? 'overflow:auto;max-height:62vh' : ''
    svg.style.width = narrow ? '680px' : '100%'
    const here = narrow && sheet.querySelector<SVGGElement>('path[fill="#b3321e"]')
    if (here && !sheet.scrollLeft) {
      const [a, b] = [here.getBoundingClientRect(), sheet.getBoundingClientRect()]
      sheet.scrollLeft = a.left - b.left - b.width / 2
      sheet.scrollTop = a.top - b.top - b.height / 2
    }
  }

  private readonly onKey = (e: KeyboardEvent) => {
    if (e.ctrlKey || e.metaKey || e.altKey) return
    e.stopImmediatePropagation()
    if (e.key === 'Escape' || (this.opts.closes ? this.opts.closes(e) : e.key.toLowerCase() === 'l')) {
      this.close()
      e.preventDefault()
    }
  }
}

// How long something takes, as people say it
export function timeText(days: number, words: Say<'map'>): string {
  if (days < 0.95) {
    const hours = Math.round(days * 10) // of a day's walk
    return hours > 1 ? words('hours', { hours }) : words('hour')
  }
  const whole = Math.round(days)
  return whole > 1 ? words('days', { days: whole }) : words('day')
}

function pressed(text: string, press: () => void): HTMLButtonElement {
  const b = document.createElement('button')
  b.type = 'button'
  b.textContent = text
  b.style.cssText = 'min-height:44px;padding:6px 12px;border:1px solid rgba(58,42,24,0.3);border-radius:4px;background:none;color:inherit;font:inherit;text-align:left;cursor:pointer'
  b.addEventListener('click', press)
  return b
}
