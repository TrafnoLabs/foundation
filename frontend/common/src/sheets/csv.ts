// A .csv file as a sheet, and a sheet as one (80a-4). A .csv says neither
// what its letters are written in, nor what stands between its cells, nor
// which half of 3/4/2026 is the month, so each is found from the file.

import { display, filled, quoted, readText } from './clip.ts'
import { isDatePattern } from './format.ts'
import { readNumber, type Typed } from './values.ts'
import { limits, newId, type FileCell, type FileSheet, type Look, type SheetFile, type Workbook } from './workbook.ts'

const betweens = [',', ';', '\t', '|']

// The file's letters: UTF-8 or 16 as it says, else what Windows wrote before
function textOf(bytes: Uint8Array): string {
  if (bytes[0] === 0xff && bytes[1] === 0xfe) return new TextDecoder('utf-16le').decode(bytes)
  if (bytes[0] === 0xfe && bytes[1] === 0xff) return new TextDecoder('utf-16be').decode(bytes)
  try {
    return new TextDecoder('utf-8', { fatal: true }).decode(bytes)
  } catch {
    return new TextDecoder('windows-1252').decode(bytes)
  }
}

// What stands between the cells: what cuts the most of the first rows into
// the same number of cells, more than one
function betweenOf(text: string): string {
  let best = ','
  let most = 0
  for (const b of betweens) {
    const rows = readText(text.slice(0, 65_536), b).slice(0, 50).filter((r) => r.length > 1 || r[0].trim() !== '')
    const widths = new Map<number, number>()
    for (const r of rows) widths.set(r.length, (widths.get(r.length) ?? 0) + 1)
    for (const [width, times] of widths) {
      const score = width > 1 ? times * 1000 + Math.min(width, 100) : 0
      if (score > most) [best, most] = [b, score]
    }
  }
  return best
}

// 007, a card's sixteen digits and 1E5 (a part's name) are no numbers to add up
const asNumber = (text: string) => !/^[+-]?0\d/.test(text.trim()) && !/^\d+e\d+$/i.test(text.trim()) && text.replace(/\D/g, '').length <= 15
const slashed = /^\s*(\d{1,2})\/(\d{1,2})\/\d{2,4}\b/
const comma = /^[+-]?(\d{1,3}(\.\d{3})+|\d+),\d+$/

// A sheet of a .csv file's bytes; why not, when it is none
export function fromCsv(bytes: Uint8Array, name: string, between?: string): SheetFile | string {
  const text = textOf(bytes)
  if (text.includes('\0')) return 'This is not a text file'
  between ??= betweenOf(text)
  const rows = readText(text, between)
  let width = 1
  for (const r of rows) width = Math.max(width, r.length)
  if (rows.length > limits.rows || width > limits.cols) return `This file has ${rows.length.toLocaleString('en-US')} rows and ${width.toLocaleString('en-US')} columns; a sheet takes ${limits.rows.toLocaleString('en-US')} and ${limits.cols.toLocaleString('en-US')}`

  const cells: FileSheet['cells'] = {}
  const cellLooks: Record<string, Record<string, number>> = {}
  const looks: Look[] = []
  const lookAt = new Map<string, number>()
  let count = 0
  for (let c = 0; c < width; c++) {
    // a column's dates are all written one way: day first where one says so
    let [dayFirst, monthFirst] = [false, false]
    for (const r of rows) {
      const m = slashed.exec(r[c] ?? '')
      if (m && Number(m[1]) > 12) dayFirst = true
      if (m && Number(m[2]) > 12) monthFirst = true
    }
    for (let i = 0; i < rows.length; i++) {
      const [content, format] = read(rows[i][c] ?? '', between === ';', !dayFirst || monthFirst)
      if (content === '') continue
      if (++count > limits.cells) return `This file has more than the ${limits.cells.toLocaleString('en-US')} cells a workbook takes`
      const [row, col] = [String(i + 1), String(c + 1)]
      ;(cells[row] ??= {})[col] = content
      if (!format) continue
      let n = lookAt.get(format)
      if (n === undefined) {
        lookAt.set(format, (n = looks.length))
        looks.push({ n: format })
      }
      ;(cellLooks[row] ??= {})[col] = n
    }
  }
  const ids = (n: number) => Array.from({ length: n }, (_, i) => String(i + 1))
  const sheet: FileSheet = {
    id: newId(), name, cols: ids(Math.min(limits.cols, Math.max(26, width + 2))), rows: ids(Math.min(limits.rows, Math.max(200, rows.length + 20))), cells,
    ...(looks.length ? { cellLooks } : {}),
  }
  return { format: 1, sheets: [sheet], ...(looks.length ? { looks } : {}) }
}

function read(raw: string, commas: boolean, monthFirst: boolean): [FileCell, string?] {
  const text = raw.slice(0, limits.text)
  if (text.trim() === '') return ['']
  // what a program puts before a text that would be taken for a formula
  if (/^'[=+\-@\t\r]/.test(text)) return [text.slice(1)]
  if (/^(true|false)$/i.test(text.trim())) return [/^t/i.test(text.trim())]
  if (text.trimStart().startsWith('=') || !asNumber(text)) return [text]
  const n: Typed | undefined = commas && comma.test(text.trim()) ? readNumber(text.replaceAll('.', '').replace(',', '.')) : readNumber(text, monthFirst)
  // 5 Jan and 3/4 say no year, and may be no days at all
  if (!n || (isDatePattern(n.format) && !/\d{4}|\/\d{2}\b|:/.test(text))) return [text]
  return [n.value, n.format]
}

// A sheet as a .csv file's text: every cell as it is shown. A text that
// another program would run as a formula has an ' before it.
export function toCsv(w: Workbook, sheet: string): string {
  const l = w.layout(sheet)!
  let [last, end] = [-1, 0]
  for (const at of filled(w, { sheet, col0: 0, row0: 0, col1: l.cols.length - 1, row1: l.rows.length - 1 })) {
    last = Math.max(last, l.rowAt.get(at.row)!)
    end = Math.max(end, l.colAt.get(at.col)!)
  }
  const lines = l.rows.slice(0, last + 1).map((row) => l.cols.slice(0, end + 1).map((col) => {
    const at = { sheet, col, row }
    const text = display(w, at)
    return quoted(typeof w.value(at) === 'string' && /^[=+\-@\t\r]./s.test(text) && !readNumber(text) ? `'${text}` : text, ',')
  }).join(','))
  return `\ufeff${lines.join('\r\n')}\r\n`
}
