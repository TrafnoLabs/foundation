// How a number is shown: Excel's own patterns ("$"#,##0.00, 0.0%, d mmm
// yyyy), so a format goes into an Excel file and comes out of one as it is.
// Without a pattern a number is shown to as many digits as say it.

import { CellError, dateOf, isError, lastDate, numberText, toText, type Value } from './values.ts'

const monthNames = ['January', 'February', 'March', 'April', 'May', 'June', 'July', 'August', 'September', 'October', 'November', 'December']
const dayNames = ['Sunday', 'Monday', 'Tuesday', 'Wednesday', 'Thursday', 'Friday', 'Saturday']

type Part =
  | { kind: 'text'; text: string }
  | { kind: 'digits'; text: string } // 0 # ? , .
  | { kind: 'date'; text: string } // y m d h s and AM/PM
  | { kind: 'at' }
  | { kind: 'percent' }
  | { kind: 'power'; plus: boolean }

interface Section {
  parts: Part[]
  colour?: string
  date: boolean
}

export interface Shown {
  text: string
  colour?: string // the pattern's own, such as [Red]
}

const cache = new Map<string, Section[]>()

function sections(pattern: string): Section[] {
  const known = cache.get(pattern)
  if (known) return known
  const out: Section[] = []
  let parts: Part[] = []
  let colour: string | undefined
  const text = (t: string) => {
    const last = parts.at(-1)
    if (last?.kind === 'text') last.text += t
    else parts.push({ kind: 'text', text: t })
  }
  const end = () => {
    out.push({ parts, colour, date: parts.some((p) => p.kind === 'date') })
    parts = []
    colour = undefined
  }
  for (let i = 0; i < pattern.length; ) {
    const c = pattern[i]
    const rest = pattern.slice(i)
    let m: RegExpExecArray | null
    if (c === ';') {
      end()
      i++
    } else if (c === '"') {
      const close = pattern.indexOf('"', i + 1)
      text(pattern.slice(i + 1, close < 0 ? undefined : close))
      i = close < 0 ? pattern.length : close + 1
    } else if (c === '\\') {
      text(pattern[i + 1] ?? '')
      i += 2
    } else if (c === '_') {
      text(' ')
      i += 2
    } else if (c === '*') {
      i += 2
    } else if (c === '[') {
      const close = pattern.indexOf(']', i)
      const inside = pattern.slice(i + 1, close < 0 ? undefined : close)
      if (/^(red|blue|green|black|white|yellow|cyan|magenta)$/i.test(inside)) colour = inside.toLowerCase()
      else if (/^(h+|m+|s+)$/i.test(inside)) parts.push({ kind: 'date', text: `[${inside.toLowerCase()}]` })
      else if (inside.startsWith('$')) text(inside.slice(1).split('-')[0])
      i = close < 0 ? pattern.length : close + 1
    } else if ((m = /^(AM\/PM|A\/P)/i.exec(rest))) {
      parts.push({ kind: 'date', text: m[1].toUpperCase() })
      i += m[1].length
    } else if ((m = /^E([+-])0+/i.exec(rest))) {
      parts.push({ kind: 'power', plus: m[1] === '+' })
      i += m[0].length
    } else if ((m = /^(y+|m+|d+|h+|s+(\.0+)?)/i.exec(rest))) {
      parts.push({ kind: 'date', text: m[0].toLowerCase() })
      i += m[0].length
    } else if ((m = /^[0#?][0#?,]*(\.[0#?]*)?|^\.[0#?]+/.exec(rest))) {
      parts.push({ kind: 'digits', text: m[0] })
      i += m[0].length
    } else if ((m = /^general/i.exec(rest))) {
      parts.push({ kind: 'digits', text: 'General' })
      i += m[0].length
    } else {
      if (c === '%') parts.push({ kind: 'percent' })
      else if (c === '@') parts.push({ kind: 'at' })
      else text(c)
      i++
    }
  }
  end()
  // m beside hours or seconds is minutes
  for (const s of out) {
    const dates = s.parts.filter((p): p is Extract<Part, { kind: 'date' }> => p.kind === 'date' && !p.text.includes('/'))
    dates.forEach((p, i) => {
      if (/^m{1,2}$/.test(p.text) && (/^\[?h/.test(dates[i - 1]?.text ?? '') || /^s/.test(dates[i + 1]?.text ?? ''))) p.text = p.text.replaceAll('m', 'n')
    })
  }
  if (cache.size > 500) cache.clear()
  cache.set(pattern, out)
  return out
}

// Whether a pattern shows a month and no day, so that one goes on to the next
export function isMonthPattern(pattern?: string): boolean {
  return isDatePattern(pattern) && !sections(pattern!)[0].parts.some((p) => p.kind === 'date' && !/^[ym]/.test(p.text))
}

export function isDatePattern(pattern?: string): boolean {
  return !!pattern && sections(pattern)[0].date
}

const group = (whole: string) => whole.replace(/\B(?=(\d{3})+(?!\d))/g, ',')

// Rounded half away from zero, as people round, not as the binary number falls
export function roundTo(n: number, places: number): number {
  if (!Number.isFinite(n)) return n
  if (places > 15 || n === 0) return n
  const [m, e] = Math.abs(n).toPrecision(15).split('e')
  const up = Math.round(Number(`${m}e${Number(e ?? 0) + places}`))
  return Math.sign(n) * Number(`${up}e${-places}`)
}

function digits(n: number, spec: string): string {
  if (spec === 'General') return general(n)
  const scale = /,+$/.exec(spec.replace(/\..*$/, ''))?.[0].length ?? 0
  if (scale) spec = spec.replace(/,+(?=$|\.)/, '')
  n /= 1000 ** scale
  const [whole, point = ''] = spec.split('.')
  const max = point.length
  const min = point.replace(/[#]+$/, '').length
  let [w, f = ''] = roundTo(n, max).toFixed(Math.min(max, 100)).split('.')
  while (f.length > min && f.endsWith('0')) f = f.slice(0, -1)
  const least = whole.replace(/[^0?]/g, '').length
  if (w === '0' && least === 0) w = ''
  w = w.padStart(least, '0')
  if (whole.includes(',')) w = group(w)
  return w + (f || spec.endsWith('.') ? `.${f}` : '')
}

function general(n: number): string {
  const size = Math.abs(n)
  if (size !== 0 && (size >= 1e15 || size < 1e-9)) return numberText(n)
  return String(Number(n.toPrecision(11)))
}

const pad = (n: number, width: number) => String(n).padStart(width, '0')

function dated(serial: number, s: Section): string {
  const d = dateOf(serial)
  const half = s.parts.some((p) => p.kind === 'date' && p.text.includes('/'))
  let h = d.getUTCHours()
  const after = h >= 12
  if (half) h = h % 12 || 12
  return s.parts
    .map((p) => {
      if (p.kind === 'text') return p.text
      if (p.kind !== 'date') return ''
      const t = p.text
      const width = Math.min(t.length, 2)
      if (t === 'AM/PM') return after ? 'PM' : 'AM'
      if (t === 'A/P') return after ? 'P' : 'A'
      if (t.startsWith('[h')) return pad(Math.floor(serial * 24 + 1e-9), t.length - 2)
      if (t.startsWith('[m')) return pad(Math.floor(serial * 1440 + 1e-9), t.length - 2)
      if (t.startsWith('[s')) return pad(Math.round(serial * 86_400), t.length - 2)
      switch (t[0]) {
        case 'y':
          return t.length <= 2 ? pad(d.getUTCFullYear() % 100, 2) : pad(d.getUTCFullYear(), 4)
        case 'm': {
          const name = monthNames[d.getUTCMonth()]
          return t.length <= 2 ? pad(d.getUTCMonth() + 1, width) : t.length === 3 ? name.slice(0, 3) : t.length === 5 ? name[0] : name
        }
        case 'd': {
          const name = dayNames[d.getUTCDay()]
          return t.length <= 2 ? pad(d.getUTCDate(), width) : t.length === 3 ? name.slice(0, 3) : name
        }
        case 'h':
          return pad(h, width)
        case 'n':
          return pad(d.getUTCMinutes(), width)
        default: {
          const places = (t.split('.')[1] ?? '').length
          return pad(d.getUTCSeconds(), Math.min(t.split('.')[0].length, 2)) + (places ? '.' + pad(d.getUTCMilliseconds(), 3).slice(0, places) : '')
        }
      }
    })
    .join('')
}

export function show(v: Value, pattern?: string): Shown {
  if (isError(v)) return { text: v.code }
  if (!pattern || /^general$/i.test(pattern)) return { text: typeof v === 'number' ? general(v) : (toText(v) as string) }
  const all = sections(pattern)
  if (typeof v !== 'number') {
    const s = all[3] ?? (all[0].parts.some((p) => p.kind === 'at') ? all[0] : undefined)
    const t = toText(v) as string
    if (!s || v === null) return { text: t }
    return { text: s.parts.map((p) => (p.kind === 'at' ? t : p.kind === 'text' ? p.text : '')).join(''), colour: s.colour }
  }
  const s = v < 0 && all.length > 1 ? all[1] : v === 0 && all.length > 2 ? all[2] : all[0]
  if (s.date) {
    if (v < 0 || v >= lastDate) return { text: '#####' }
    return { text: dated(v, s) }
  }
  if (s.parts.some((p) => p.kind === 'at')) return { text: numberText(v) }
  let n = Math.abs(v)
  for (const p of s.parts) if (p.kind === 'percent') n *= 100
  const power = s.parts.find((p) => p.kind === 'power')
  let exponent = 0
  if (power && n !== 0) {
    exponent = Math.floor(Math.log10(n))
    n /= 10 ** exponent
    if (n >= 9.9999999) {
      n /= 10
      exponent++
    }
  }
  let shown = false
  let some = false // whether the figure shown is anything but nought
  const body = s.parts
    .map((p) => {
      if (p.kind === 'text') return p.text
      if (p.kind === 'percent') return '%'
      if (p.kind === 'power') return `E${exponent < 0 ? '-' : p.plus ? '+' : ''}${pad(Math.abs(exponent), 2)}`
      if (p.kind !== 'digits' || shown) return ''
      shown = true
      const d = digits(n, p.text)
      some = /[1-9]/.test(d)
      return d
    })
    .join('')
  // a pattern with its own part for less than nought says so itself
  return { text: (v < 0 && all.length === 1 && some ? '-' : '') + body, colour: s.colour }
}

// TEXT(value, pattern)
export function textOf(v: Value, pattern: string): string | CellError {
  return isError(v) ? v : show(v, pattern).text
}

// A pattern with one decimal place more or fewer
export function morePlaces(pattern: string | undefined, by: 1 | -1, value?: Value): string {
  if (!pattern || /^general$/i.test(pattern)) {
    const have = typeof value === 'number' ? (general(value).split('.')[1] ?? '').length : 0
    const places = Math.max(0, have + by)
    return places ? `0.${'0'.repeat(places)}` : '0'
  }
  if (isDatePattern(pattern)) return pattern
  return pattern.replace(/("[^"]*")|([0#?][0#?,]*)(\.[0#?]*)?/g, (all, quoted: string | undefined, whole: string | undefined, point = '') => {
    if (quoted || !whole) return all
    const places = Math.max(0, Math.min(10, Math.max(0, point.length - 1) + by))
    return whole + (places ? '.' + '0'.repeat(places) : '')
  })
}
