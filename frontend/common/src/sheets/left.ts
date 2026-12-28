// What an Excel file held that did not come through (80a-4), as it is said
// to whoever brought it in

import type { Left } from './book.ts'

const places = (l: Left): string => {
  const [some, count] = [l.cells ?? [], l.count ?? l.cells?.length ?? 0]
  const shown = some.slice(0, 5)
  const more = count - shown.length
  const at = shown.join(', ') + (more > 0 ? ` and ${more.toLocaleString('en-US')} more` : '')
  return l.sheet && at ? `${l.sheet}: ${at}` : (l.sheet ?? at)
}

const words: Record<Left['what'], string> = {
  formula: 'Formulas that cannot be worked out here. Each cell has the value Excel last had',
  macros: 'Macros',
  chart: 'Charts',
  picture: 'Pictures and shapes',
  pivot: 'Pivot tables. Their figures are here, and no longer change by themselves',
  merged: 'Merged cells. What they held is in the first cell of each',
  note: 'Notes and comments on cells',
  rule: 'Colours given by a rule. The cells have their usual look',
  choice: 'Rules for what may be typed in a cell',
  chartSheet: 'Sheets that are only a chart',
  locked: 'Protection. Everybody who may edit this spreadsheet may change these',
  hiddenSheet: 'Sheets that were hidden, and are shown here',
}
const order = Object.keys(words) as Left['what'][]

export interface Said {
  what: string
  where: string[]
}

export function said(left: readonly Left[]): Said[] {
  return order.flatMap((what) => {
    const all = left.filter((l) => l.what === what)
    return all.length ? [{ what: words[what], where: all.map(places).filter(Boolean) }] : []
  })
}
