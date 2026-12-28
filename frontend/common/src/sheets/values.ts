// What a cell may hold, and how one kind is read as another, as people know
// it from other spreadsheets. A date is a number: the days since the end of
// 1899, its time the part after the point, so it counts and sorts as one.

export type ErrorCode = '#REF!' | '#NAME?' | '#VALUE!' | '#DIV/0!' | '#N/A' | '#NUM!' | '#CIRC!' | '#ERROR!'

export class CellError {
  readonly code: ErrorCode
  readonly why: string
  constructor(code: ErrorCode, why = '') {
    this.code = code
    this.why = why
  }
}

export type Value = number | string | boolean | null | CellError

export const isError = (v: unknown): v is CellError => v instanceof CellError

const day = 86_400_000
const epoch = Date.UTC(1899, 11, 30)

// The serial number of a day; month from 1, and past 12 it carries on
export function dateSerial(year: number, month: number, date: number): number {
  const d = new Date(0)
  d.setUTCFullYear(year, month - 1, date)
  return Math.round((d.getTime() - epoch) / day)
}

export function dateOf(serial: number): Date {
  // to the nearest thousandth of a second, so 0.1 of a day is no 59.9999
  return new Date(epoch + Math.round(serial * day))
}

export const lastDate = 2_958_466 // the end of 9999

// Now where the person is, as a serial number
export function nowSerial(now = new Date()): number {
  return dateSerial(now.getFullYear(), now.getMonth() + 1, now.getDate()) + (now.getHours() * 3600 + now.getMinutes() * 60 + now.getSeconds()) / 86_400
}

const months = ['jan', 'feb', 'mar', 'apr', 'may', 'jun', 'jul', 'aug', 'sep', 'oct', 'nov', 'dec']

function realDate(y: number, m: number, d: number): number | undefined {
  if (y < 1900 || y > 9999 || m < 1 || m > 12 || d < 1) return undefined
  if (d > new Date(Date.UTC(y, m, 0)).getUTCDate()) return undefined
  return dateSerial(y, m, d)
}

const fullYear = (y: string) => (y.length <= 2 ? Number(y) + (Number(y) < 50 ? 2000 : 1900) : Number(y))

export interface Typed {
  value: number
  format?: string // how it was typed, for a cell that has no format yet
}

function readTime(text: string): Typed | undefined {
  const m = /^(\d{1,2}):(\d{2})(?::(\d{2}))?\s*([ap]m?)?$/i.exec(text)
  if (!m) return undefined
  let h = Number(m[1])
  if (Number(m[2]) > 59 || Number(m[3] ?? 0) > 59) return undefined
  if (m[4]) {
    if (h < 1 || h > 12) return undefined
    h = (h % 12) + (/^p/i.test(m[4]) ? 12 : 0)
  } else if (h > 23) return undefined
  return { value: (h * 3600 + Number(m[2]) * 60 + Number(m[3] ?? 0)) / 86_400, format: `${m[4] ? 'h' : 'hh'}:mm${m[3] ? ':ss' : ''}${m[4] ? ' AM/PM' : ''}` }
}

function readDay(text: string, monthFirst: boolean, year: number): Typed | undefined {
  let m = /^(\d{4})-(\d{1,2})-(\d{1,2})$/.exec(text)
  let v: number | undefined
  if (m) {
    v = realDate(Number(m[1]), Number(m[2]), Number(m[3]))
    return v === undefined ? undefined : { value: v, format: 'yyyy-mm-dd' }
  }
  m = /^(\d{1,2})\/(\d{1,2})(?:\/(\d{4}|\d{2}))?$/.exec(text)
  if (m) {
    const [mo, d] = monthFirst ? [Number(m[1]), Number(m[2])] : [Number(m[2]), Number(m[1])]
    v = realDate(m[3] ? fullYear(m[3]) : year, mo, d)
    return v === undefined ? undefined : { value: v, format: monthFirst ? 'm/d/yyyy' : 'd/m/yyyy' }
  }
  m = /^(\d{1,2})[ -]([a-z]{3,9})\.?(?:[ ,-]+(\d{4}|\d{2}))?$/i.exec(text)
  const n = m ? undefined : /^([a-z]{3,9})\.? (\d{1,2})(?:,? (\d{4}))?$/i.exec(text)
  const [name, d, y] = m ? [m[2], m[1], m[3]] : n ? [n[1], n[2], n[3]] : []
  // Jan 2027 is its first day, shown as the month it was typed as
  const month = name ? null : /^([a-z]{3,9})\.? (\d{4})$/i.exec(text)
  if (month) {
    const first = readDay(`1 ${month[1]} ${month[2]}`, monthFirst, year)
    return first && { value: first.value, format: month[1].length > 3 && month[1].toLowerCase() !== 'sept' ? 'mmmm yyyy' : 'mmm yyyy' }
  }
  if (!name) return undefined
  const mo = months.indexOf(name.slice(0, 3).toLowerCase())
  const full = ['january', 'february', 'march', 'april', 'may', 'june', 'july', 'august', 'september', 'october', 'november', 'december'][mo]
  if (!full || !full.startsWith(name.toLowerCase())) return undefined
  v = realDate(y ? fullYear(y) : year, mo + 1, Number(d))
  return v === undefined ? undefined : { value: v, format: 'd mmm yyyy' }
}

// The number a text says: 1,200.50, $5, (5), 12%, a date or a time
export function readNumber(raw: string, monthFirst = true, year = new Date().getFullYear()): Typed | undefined {
  const text = raw.trim()
  if (text === '' || text.length > 60) return undefined
  const m = /^(\()?([+-])?\s*([$€£¥])?\s*([+-])?((?:\d{1,3}(?:,\d{3})+|\d+)?(?:\.\d*)?)(e[+-]?\d{1,3})?\s*(%|€)?(\))?$/i.exec(text)
  if (m && /\d/.test(m[5]) && !!m[1] === !!m[8] && !(m[2] && m[4])) {
    let value = Number(m[5].replaceAll(',', '') + (m[6] ?? ''))
    if (!Number.isFinite(value)) return undefined
    if (m[1] || m[2] === '-' || m[4] === '-') value = -value
    const places = (m[5].split('.')[1] ?? '').length
    const point = places ? '.' + '0'.repeat(places) : ''
    if (m[7] === '%') return { value: value / 100, format: `0${point}%` }
    const money = m[3] ?? (m[7] === '€' ? '€' : undefined)
    if (money) return { value, format: money === '€' && m[7] ? `#,##0${point}"€"` : `"${money}"#,##0${point}` }
    if (m[6]) return { value, format: '0.00E+00' }
    return m[5].includes(',') ? { value, format: `#,##0${point}` } : { value }
  }
  const time = readTime(text)
  if (time) return time
  const whole = readDay(text, monthFirst, year)
  if (whole) return whole
  const both = /^(.+?)[ T](\d{1,2}:\d{2}(?::\d{2})?\s*(?:[ap]m?)?)$/i.exec(text)
  const [d, t] = both ? [readDay(both[1], monthFirst, year), readTime(both[2])] : []
  return d && t ? { value: d.value + t.value, format: `${d.format} ${t.format}` } : undefined
}

export function toNumber(v: Value): number | CellError {
  if (typeof v === 'number') return v
  if (v === null) return 0
  if (typeof v === 'boolean') return v ? 1 : 0
  if (isError(v)) return v
  return readNumber(v)?.value ?? new CellError('#VALUE!', `“${v.slice(0, 30)}” is not a number`)
}

// A number as text, to the 15 digits a spreadsheet keeps
export function numberText(n: number): string {
  if (n === 0) return '0'
  const s = String(Number(n.toPrecision(15)))
  return s.replace('e+', 'E+').replace('e-', 'E-')
}

export function toText(v: Value): string | CellError {
  if (typeof v === 'string') return v
  if (v === null) return ''
  if (typeof v === 'number') return numberText(v)
  if (typeof v === 'boolean') return v ? 'TRUE' : 'FALSE'
  return v
}

export function toBoolean(v: Value): boolean | CellError {
  if (typeof v === 'boolean' || isError(v)) return v
  if (typeof v === 'number') return v !== 0
  if (v === null) return false
  const t = v.toUpperCase()
  return t === 'TRUE' ? true : t === 'FALSE' ? false : new CellError('#VALUE!', 'this is neither true nor false')
}

const order = (v: Value) => (typeof v === 'number' ? 0 : typeof v === 'string' ? 1 : 2)

// How two values sort: numbers, then text whatever its case, then true and
// false. An empty cell counts as the other's nothing.
export function compare(a: Value, b: Value): number {
  if (a === null) a = typeof b === 'string' ? '' : typeof b === 'boolean' ? false : 0
  if (b === null) b = typeof a === 'string' ? '' : typeof a === 'boolean' ? false : 0
  if (order(a) !== order(b)) return order(a) - order(b)
  if (typeof a === 'number') {
    const n = b as number
    // equal to 15 digits is equal, so 0.1+0.2 is 0.3
    return a === n || Number(a.toPrecision(15)) === Number(n.toPrecision(15)) ? 0 : a - n
  }
  if (typeof a === 'string') {
    const [x, y] = [a.toLowerCase(), (b as string).toLowerCase()]
    return x < y ? -1 : x > y ? 1 : 0
  }
  return Number(a) - Number(b)
}
