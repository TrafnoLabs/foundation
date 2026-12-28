// Where the pages of a file lie, one under another, so that only those near
// what is seen are drawn. Free of React for its tests.

export const GAP = 12 // between two pages, and above the first

export interface PagePlace {
  top: number
  width: number
  height: number
}

export interface Layout {
  pages: PagePlace[]
  width: number // the widest page's
  height: number
}

// The pages at zoom, where 1 fits a usual page to width: the middle one of
// their widths is what fits, so that a single wide table does not make every
// other page small. No page is wider than width at that zoom.
export function layoutOf(sizes: readonly (readonly [number, number])[], width: number, zoom: number): Layout {
  const usual = sizes.map((s) => s[0]).sort((a, b) => a - b)[Math.floor(sizes.length / 2)] || 1
  const fits = width * zoom
  let top = GAP
  let widest = 0
  const pages = sizes.map(([w, h]) => {
    const shown = Math.min(fits, (w / usual) * fits)
    const place = { top, width: shown, height: (shown * h) / w }
    top += place.height + GAP
    widest = Math.max(widest, shown)
    return place
  })
  return { pages, width: widest, height: top }
}

// The first page whose end is past y, from 0
function pageFrom(pages: readonly PagePlace[], y: number): number {
  let low = 0
  let high = pages.length - 1
  while (low < high) {
    const mid = (low + high) >> 1
    if (pages[mid].top + pages[mid].height > y) high = mid
    else low = mid + 1
  }
  return Math.max(low, 0)
}

// The pages to draw, from and to counted from 0: those seen and those a
// screen before and after them
export function pagesNear(layout: Layout, top: number, height: number): [number, number] {
  return [pageFrom(layout.pages, top - height), pageFrom(layout.pages, top + 2 * height)]
}

// The page being read, from 1: the one a third of the way down the screen
export function pageRead(layout: Layout, top: number, height: number): number {
  return pageFrom(layout.pages, top + height / 3) + 1
}

// Where the screen is, as a page and how far down it, to come back to it
// when the pages change size
export interface Anchor {
  page: number // from 0
  at: number // 0 to 1 of its height
}

export function anchorOf(layout: Layout, top: number): Anchor {
  const page = pageFrom(layout.pages, top)
  const p = layout.pages[page]
  return { page, at: p ? (top - p.top) / p.height : 0 }
}

export function topOf(layout: Layout, anchor: Anchor): number {
  const p = layout.pages[Math.min(anchor.page, layout.pages.length - 1)]
  return p ? Math.max(0, p.top + anchor.at * p.height) : 0
}

// The zooms there are. The next one up or down from a zoom:
export const ZOOMS = [0.5, 0.75, 1, 1.25, 1.5, 2, 3, 4]

export function nextZoom(zoom: number, up: boolean): number {
  return (up ? ZOOMS.find((z) => z > zoom + 0.01) : ZOOMS.findLast((z) => z < zoom - 0.01)) ?? zoom
}

// The words of a line, each with where it is on the page
export interface PlacedWord {
  text: string
  box: [number, number, number, number]
}

export function wordsOf(line: { text: string; words: readonly (readonly number[])[] }): PlacedWord[] {
  const characters = Array.from(line.text) // a word's place counts characters, not UTF-16 units
  return line.words.flatMap(([from, left, top, right, bottom]) => {
    let to = from
    while (to < characters.length && !/\s/.test(characters[to])) to++
    return to > from && from >= 0 ? [{ text: characters.slice(from, to).join(''), box: [left, top, right, bottom] as PlacedWord['box'] }] : []
  })
}
