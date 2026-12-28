// The functions a formula may call. Each takes what its arguments came to
// (one value, or an Area of them) and gives one value or an Area. An error
// in an argument is the answer, unless the function is about errors.

import { roundTo, textOf } from './format.ts'
import { CellError, compare, dateOf, dateSerial, isError, lastDate, nowSerial, readNumber, toBoolean, toNumber, toText, type Value } from './values.ts'

export class Area {
  readonly rows: number
  readonly cols: number
  readonly values: Value[] // row by row
  // A block of cells, not something worked out: its text and true or false
  // are passed over in a sum
  readonly cells: boolean
  private found?: Map<string, number>[] // by column, for lookups

  constructor(rows: number, cols: number, values: Value[], cells = false) {
    this.rows = rows
    this.cols = cols
    this.values = values
    this.cells = cells
  }

  at(row: number, col: number): Value {
    return this.values[row * this.cols + col]
  }

  // The first row of a column that equals v, or -1
  find(v: Value, col: number): number {
    this.found ??= []
    let index = this.found[col]
    if (!index) {
      index = new Map()
      for (let r = this.rows - 1; r >= 0; r--) {
        const k = keyOf(this.at(r, col))
        if (k !== undefined) index.set(k, r)
      }
      this.found[col] = index
    }
    const k = keyOf(v)
    return k === undefined ? -1 : (index.get(k) ?? -1)
  }
}

const keyOf = (v: Value) => (v === null || isError(v) ? undefined : typeof v === 'string' ? `s${v.toLowerCase()}` : typeof v === 'number' ? `n${Number(v.toPrecision(15))}` : `b${v}`)

export type Result = Value | Area
export type Arg = Result | undefined // left out

export interface Call {
  // Unread arguments, for functions that need only some of them
  arg(i: number): Result
  count: number
  has(i: number): boolean
  // Where the formula is, and what cells an argument names, from 0
  here(): { row: number; col: number }
  block(i: number): { row: number; col: number; rows: number; cols: number } | undefined
}

export interface Fn {
  min: number
  max: number
  about: string // its arguments, then what it gives
  run?(args: Arg[]): Result
  lazy?(call: Call): Result
  changes?: boolean // with the clock
}

export const functions = new Map<string, Fn>()

const err = (code: ConstructorParameters<typeof CellError>[0], why = '') => new CellError(code, why)

// Thrown inside a function: its answer is this error
class Stop extends Error {
  readonly error: CellError
  constructor(error: CellError) {
    super(error.code)
    this.error = error
  }
}
const stop = (code: ConstructorParameters<typeof CellError>[0], why = ''): never => {
  throw new Stop(err(code, why))
}

export function call(fn: Fn, args: Arg[]): Result {
  try {
    return tidy(fn.run!(args))
  } catch (e) {
    if (e instanceof Stop) return e.error
    throw e
  }
}

export function callLazy(fn: Fn, c: Call): Result {
  try {
    return tidy(fn.lazy!(c))
  } catch (e) {
    if (e instanceof Stop) return e.error
    throw e
  }
}

const tidy = (v: Result): Result => (typeof v === 'number' && !Number.isFinite(v) ? err('#NUM!', 'the answer is too large, or is not a number') : v)

const one = (a: Arg): Value => {
  const v = a === undefined ? null : a instanceof Area ? (a.values.length === 1 ? a.values[0] : stop('#VALUE!', 'one cell is wanted here, and this is several')) : a
  if (isError(v)) throw new Stop(v)
  return v
}
const num = (a: Arg, or = 0): number => {
  if (a === undefined) return or
  const n = toNumber(one(a))
  if (isError(n)) throw new Stop(n)
  return n
}
const whole = (a: Arg, or = 0) => Math.trunc(num(a, or))
const str = (a: Arg, or = ''): string => (a === undefined ? or : (toText(one(a)) as string))
const bool = (a: Arg, or = false): boolean => {
  if (a === undefined) return or
  const b = toBoolean(one(a))
  if (isError(b)) throw new Stop(b)
  return b
}
const area = (a: Arg): Area => (a instanceof Area ? a : new Area(1, 1, [a ?? null]))

// The numbers of a sum: every number in a block of cells, and whatever is
// given by itself read as one
function numbers(args: Arg[]): number[] {
  const out: number[] = []
  for (const a of args) {
    if (a === undefined) continue
    if (a instanceof Area) {
      for (const v of a.values) {
        if (typeof v === 'number') out.push(v)
        else if (isError(v)) throw new Stop(v)
        else if (!a.cells && typeof v === 'boolean') out.push(Number(v))
      }
    } else out.push(num(a))
  }
  return out
}

// Sums to 15 digits: 0.1 ten times is 1, and what is left of 0.3-0.1-0.2
// is nothing. Kahan's way of carrying what each step loses.
export function sum(list: readonly number[]): number {
  let total = 0
  let lost = 0
  let largest = 0
  for (const n of list) {
    const t = total + n
    lost += Math.abs(total) >= Math.abs(n) ? total - t + n : n - t + total
    total = t
    largest = Math.max(largest, Math.abs(n))
  }
  const s = total + lost
  return Math.abs(s) < largest * 1e-15 ? 0 : s
}

// What a condition such as ">5", "<>paid" or "ren*" asks of a value
export function condition(c: Value): (v: Value) => boolean {
  if (isError(c)) return () => false
  if (typeof c !== 'string') return (v) => (c === null ? v === 0 : v !== null && !isError(v) && typeof v === typeof c && compare(v, c) === 0)
  const m = /^(<=|>=|<>|=|<|>)?([\s\S]*)$/.exec(c)!
  const [op, text] = [m[1] ?? '=', m[2]]
  const n = readNumber(text)?.value
  const b = /^(true|false)$/i.test(text) ? /^true$/i.test(text) : undefined
  if (op === '=' || op === '<>') {
    let same: (v: Value) => boolean
    if (text === '') same = m[1] ? (v) => v === null : (v) => v === null || v === ''
    else if (n !== undefined) same = (v) => (typeof v === 'number' ? compare(v, n) === 0 : typeof v === 'string' && v.toLowerCase() === text.toLowerCase())
    else if (b !== undefined) same = (v) => v === b
    else {
      const re = wildcard(text)
      same = (v) => typeof v === 'string' && re.test(v)
    }
    return op === '=' ? same : (v) => !same(v)
  }
  const than: Value = n ?? text
  return (v) => {
    if (v === null || typeof v !== typeof than) return false
    const d = compare(v, than)
    return op === '<' ? d < 0 : op === '>' ? d > 0 : op === '<=' ? d <= 0 : d >= 0
  }
}

function wildcard(text: string, whole = true): RegExp {
  let re = ''
  for (let i = 0; i < text.length; i++) {
    const c = text[i]
    if (c === '~' && /[*?~]/.test(text[i + 1] ?? '')) re += `\\${text[++i]}`
    else if (c === '*') re += re.endsWith('[^]*') ? '' : '[^]*'
    else if (c === '?') re += '[^]'
    else re += c.replace(/[\\^$.*+?()[\]{}|/]/, '\\$&')
  }
  return new RegExp(whole ? `^${re}$` : re, 'i')
}

// The places where every pair of block and condition holds
function matching(pairs: Arg[]): { size: Area; rows: number[] } {
  if (pairs.length % 2) stop('#N/A', 'a condition is missing')
  const size = area(pairs[0])
  const tests = []
  for (let i = 0; i < pairs.length; i += 2) {
    const a = area(pairs[i])
    if (a.rows !== size.rows || a.cols !== size.cols) stop('#VALUE!', 'the blocks are not the same size')
    tests.push({ a, test: condition(one(pairs[i + 1])) })
  }
  const rows: number[] = []
  for (let i = 0; i < size.values.length; i++) if (tests.every((t) => t.test(t.a.values[i]))) rows.push(i)
  return { size, rows }
}

function picked(values: Arg, pairs: Arg[]): number[] {
  const { size, rows } = matching(pairs)
  const from = values === undefined ? size : area(values)
  if (from.rows !== size.rows || from.cols !== size.cols) stop('#VALUE!', 'the blocks are not the same size')
  const out: number[] = []
  for (const i of rows) {
    const v = from.values[i]
    if (isError(v)) throw new Stop(v)
    if (typeof v === 'number') out.push(v)
  }
  return out
}

const mean = (list: number[]) => (list.length ? sum(list) / list.length : stop('#DIV/0!', 'there are no numbers here'))

function spread(list: number[], sample: boolean): number {
  const n = list.length - (sample ? 1 : 0)
  if (n < 1) stop('#DIV/0!', 'there are too few numbers here')
  const m = mean(list)
  return sum(list.map((x) => (x - m) ** 2)) / n
}

const sorted = (list: number[]) => [...list].sort((a, b) => a - b)

const date = (a: Arg, or = 0) => {
  const n = num(a, or)
  if (n < 0 || n >= lastDate) stop('#NUM!', 'this is not a date')
  return n
}
const parts = (serial: number) => {
  const d = dateOf(Math.floor(serial))
  return { y: d.getUTCFullYear(), m: d.getUTCMonth() + 1, d: d.getUTCDate(), w: d.getUTCDay() }
}
const lastOf = (y: number, m: number) => new Date(Date.UTC(y, m, 0)).getUTCDate()

function monthsOn(serial: number, by: number, end: boolean): number {
  const p = parts(serial)
  const at = p.y * 12 + p.m - 1 + by
  const [y, m] = [Math.floor(at / 12), (at % 12) + 1]
  if (y < 1900 || y > 9999) stop('#NUM!', 'this is not a date')
  return dateSerial(y, m, end ? lastOf(y, m) : Math.min(p.d, lastOf(y, m)))
}

const free = (a: Arg) => new Set(a === undefined ? [] : numbers([a]).map(Math.floor))
const weekend = (serial: number) => [0, 6].includes(parts(serial).w)

// What a payment plan comes to: rate for each period, payments at its end
// (0) or its start (1)
const due = (a: Arg) => (num(a) ? 1 : 0)
const growth = (r: number, n: number) => (1 + r) ** n
function payment(r: number, n: number, pv: number, fv: number, start: number): number {
  if (n === 0) stop('#NUM!', 'there are no payments')
  if (r === 0) return -(pv + fv) / n
  return (-r * (pv * growth(r, n) + fv)) / ((1 + r * start) * (growth(r, n) - 1))
}
function future(r: number, n: number, pmt: number, pv: number, start: number): number {
  if (r === 0) return -(pv + pmt * n)
  return -(pv * growth(r, n) + (pmt * (1 + r * start) * (growth(r, n) - 1)) / r)
}
function interest(r: number, per: number, n: number, pv: number, fv: number, start: number): number {
  if (per < 1 || per > n) stop('#NUM!', 'there is no such payment')
  const pmt = payment(r, n, pv, fv, start)
  if (start && per === 1) return 0
  const i = future(r, per - 1, pmt, pv, start) * r
  return start ? i / (1 + r) : i
}

// Where f is nought: Newton's way, then halving between two signs
function root(f: (x: number) => number, guess: number): number {
  let x = guess
  for (let i = 0; i < 60; i++) {
    const y = f(x)
    const h = Math.max(1e-7, Math.abs(x) * 1e-7)
    const slope = (f(x + h) - f(x - h)) / (2 * h)
    if (!Number.isFinite(y) || !Number.isFinite(slope) || slope === 0) break
    const next = x - y / slope
    if (next <= -1) break
    if (Math.abs(next - x) < 1e-12) return next
    x = next
  }
  const steps = [-0.9999, -0.9, -0.5, -0.2, -0.1, -0.05, -0.01, 1e-9, 0.01, 0.05, 0.1, 0.2, 0.5, 1, 2, 5, 10, 100]
  for (let i = 1; i < steps.length; i++) {
    let [a, b] = [steps[i - 1], steps[i]]
    let [fa, fb] = [f(a), f(b)]
    if (!(fa * fb <= 0)) continue
    for (let k = 0; k < 200 && b - a > 1e-13; k++) {
      const m = (a + b) / 2
      const fm = f(m)
      if (fa * fm <= 0) [b, fb] = [m, fm]
      else [a, fa] = [m, fm]
    }
    return (a + b) / 2
  }
  return stop('#NUM!', 'no answer was found')
}

// Where v is in a line of values: exactly (0), or the last not past it in
// a line that goes up (1) or down (-1)
function position(v: Value, line: Area, how: number): number {
  const n = line.values.length
  if (how === 0) {
    if (typeof v === 'string' && /[*?~]/.test(v)) {
      const re = wildcard(v)
      return line.values.findIndex((x) => typeof x === 'string' && re.test(x))
    }
    if (line.cols === 1) return line.find(v, 0)
    const k = keyOf(v)
    return k === undefined ? -1 : line.values.findIndex((x) => keyOf(x) === k)
  }
  let [low, high] = [0, n]
  while (low < high) {
    // past cells of another kind to one that can be compared
    const mid = (low + high) >> 1
    let at = mid
    while (at < high && (line.values[at] === null || isError(line.values[at]) || typeof line.values[at] !== typeof v)) at++
    if (at === high) high = mid
    else if (compare(line.values[at], v) * how <= 0) low = at + 1
    else high = mid
  }
  let at = low - 1
  while (at >= 0 && typeof line.values[at] !== typeof v) at--
  return at
}

const line = (a: Arg): Area => {
  const l = area(a)
  return l.rows === 1 || l.cols === 1 ? l : stop('#N/A', 'one row or one column is wanted here')
}

const missing = (v: Value) => err('#N/A', `“${toText(v)}” was not found`)

// Adds functions of the kind that take all their arguments worked out
function add(name: string, min: number, max: number, about: string, run: (args: Arg[]) => Result, more: Partial<Fn> = {}) {
  functions.set(name, { min, max, about, run, ...more })
}
function lazy(name: string, min: number, max: number, about: string, run: (c: Call) => Result) {
  functions.set(name, { min, max, about, lazy: run })
}
const many = 255

// Sums and numbers
add('SUM', 1, many, '(numbers…): what they come to together', (a) => sum(numbers(a)))
add('PRODUCT', 1, many, '(numbers…): all of them multiplied', (a) => numbers(a).reduce((x, y) => x * y, 1))
add('SUMIF', 2, 3, '(block, condition, [numbers]): the sum where the condition holds', ([b, c, s]) => sum(picked(s, [b, c])))
add('SUMIFS', 3, many, '(numbers, block, condition, …): the sum where every condition holds', ([s, ...pairs]) => sum(picked(s, pairs)))
add('SUMPRODUCT', 1, many, '(blocks…): each place multiplied, then the sum', (a) => {
  const blocks = a.map(area)
  if (blocks.some((b) => b.rows !== blocks[0].rows || b.cols !== blocks[0].cols)) stop('#VALUE!', 'the blocks are not the same size')
  return sum(
    blocks[0].values.map((_, i) =>
      blocks.reduce((p, b) => {
        const v = b.values[i]
        if (isError(v)) throw new Stop(v)
        return p * (typeof v === 'number' ? v : 0)
      }, 1),
    ),
  )
})
add('ABS', 1, 1, '(number): without its sign', ([n]) => Math.abs(num(n)))
add('SIGN', 1, 1, '(number): 1, 0 or -1', ([n]) => Math.sign(num(n)))
add('SQRT', 1, 1, '(number): its square root', ([n]) => Math.sqrt(num(n)))
add('POWER', 2, 2, '(number, power)', ([n, p]) => num(n) ** num(p))
add('EXP', 1, 1, '(power): e to that power', ([n]) => Math.exp(num(n)))
add('LN', 1, 1, '(number): its natural logarithm', ([n]) => Math.log(num(n)))
add('LOG', 1, 2, '(number, [base]): its logarithm, to 10 unless said', ([n, b]) => (b === undefined || num(b) === 10 ? Math.log10(num(n)) : Math.log(num(n)) / Math.log(num(b))))
add('LOG10', 1, 1, '(number): its logarithm to 10', ([n]) => Math.log10(num(n)))
add('PI', 0, 0, '(): 3.14159…', () => Math.PI)
add('MOD', 2, 2, '(number, by): what is left after dividing', ([n, d]) => {
  const [x, y] = [num(n), num(d)]
  if (y === 0) stop('#DIV/0!', 'this divides by nothing')
  const left = x - y * Math.floor(x / y)
  return Math.abs(left - y) < Math.abs(y) * 1e-12 ? 0 : Number(left.toPrecision(15))
})
add('INT', 1, 1, '(number): down to a whole number', ([n]) => Math.floor(num(n)))
add('TRUNC', 1, 2, '(number, [places]): the rest cut off', ([n, p]) => cut(num(n), whole(p), 0))
add('ROUND', 1, 2, '(number, [places]): to the nearest', ([n, p]) => roundTo(num(n), whole(p)))
add('ROUNDUP', 1, 2, '(number, [places]): away from nought', ([n, p]) => cut(num(n), whole(p), 1))
add('ROUNDDOWN', 1, 2, '(number, [places]): towards nought', ([n, p]) => cut(num(n), whole(p), 0))
add('MROUND', 2, 2, '(number, multiple): to the nearest multiple', ([n, m]) => multiple(num(n), num(m), Math.round))
add('CEILING', 1, 2, '(number, [multiple]): up to a multiple', ([n, m]) => multiple(num(n), num(m, 1), Math.ceil))
add('FLOOR', 1, 2, '(number, [multiple]): down to a multiple', ([n, m]) => multiple(num(n), num(m, 1), Math.floor))

function cut(n: number, places: number, up: 0 | 1): number {
  const scaled = Number((Math.abs(n) * 10 ** places).toPrecision(15))
  return Math.sign(n) * Number(((up ? Math.ceil(scaled) : Math.floor(scaled)) / 10 ** places).toPrecision(15))
}
function multiple(n: number, m: number, how: (x: number) => number): number {
  if (m === 0) return 0
  const size = Math.abs(m)
  const times = Number((n / size).toPrecision(15))
  const to = how === Math.round ? Math.sign(times) * Math.round(Math.abs(times)) : how(times)
  return Number((to * size).toPrecision(15))
}

// Counting and statistics
add('AVERAGE', 1, many, '(numbers…): their mean', (a) => mean(numbers(a)))
add('AVERAGEIF', 2, 3, '(block, condition, [numbers]): the mean where it holds', ([b, c, s]) => mean(picked(s, [b, c])))
add('AVERAGEIFS', 3, many, '(numbers, block, condition, …): the mean where all hold', ([s, ...pairs]) => mean(picked(s, pairs)))
add('COUNT', 1, many, '(values…): how many are numbers', (a) =>
  a.reduce<number>((n, x) => n + (x instanceof Area ? x.values.filter((v) => typeof v === 'number').length : x !== undefined && x !== null && !isError(x) && !isError(toNumber(x)) ? 1 : 0), 0))
add('COUNTA', 1, many, '(values…): how many are not empty', (a) => a.reduce<number>((n, x) => n + area(x).values.filter((v) => v !== null).length, 0))
add('COUNTBLANK', 1, 1, '(block): how many are empty', ([a]) => area(a).values.filter((v) => v === null || v === '').length)
add('COUNTIF', 2, 2, '(block, condition): how many it holds for', (a) => matching(a).rows.length)
add('COUNTIFS', 2, many, '(block, condition, …): how many all hold for', (a) => matching(a).rows.length)
add('MAX', 1, many, '(numbers…): the largest', (a) => largest(numbers(a)))
add('MIN', 1, many, '(numbers…): the smallest', (a) => -largest(numbers(a).map((n) => -n)) || 0)
add('MINIFS', 3, many, '(numbers, block, condition, …): the smallest where all hold', ([s, ...pairs]) => -largest(picked(s, pairs).map((n) => -n)) || 0)
add('MAXIFS', 3, many, '(numbers, block, condition, …): the largest where all hold', ([s, ...pairs]) => largest(picked(s, pairs)))
add('MEDIAN', 1, many, '(numbers…): the middle one', (a) => {
  const l = sorted(numbers(a))
  if (!l.length) stop('#NUM!', 'there are no numbers here')
  const m = l.length >> 1
  return l.length % 2 ? l[m] : (l[m - 1] + l[m]) / 2
})
add('STDEV', 1, many, '(numbers…): how far a sample spreads', (a) => Math.sqrt(spread(numbers(a), true)))
add('STDEV.S', 1, many, '(numbers…): how far a sample spreads', (a) => Math.sqrt(spread(numbers(a), true)))
add('STDEV.P', 1, many, '(numbers…): how far all of them spread', (a) => Math.sqrt(spread(numbers(a), false)))
add('VAR', 1, many, '(numbers…): a sample’s variance', (a) => spread(numbers(a), true))
add('VAR.S', 1, many, '(numbers…): a sample’s variance', (a) => spread(numbers(a), true))
add('VAR.P', 1, many, '(numbers…): the variance of all of them', (a) => spread(numbers(a), false))
add('LARGE', 2, 2, '(block, nth): the nth largest', ([a, k]) => sorted(numbers([a])).at(-nth(k)) ?? err('#NUM!', 'there are not so many'))
add('SMALL', 2, 2, '(block, nth): the nth smallest', ([a, k]) => sorted(numbers([a]))[nth(k) - 1] ?? err('#NUM!', 'there are not so many'))
add('RANK', 2, 3, '(number, block, [upward]): its place among them', ([n, a, up]) => {
  const x = num(n)
  const l = numbers([a])
  if (!l.includes(x)) stop('#N/A', 'the number is not among them')
  return 1 + l.filter((v) => (bool(up) ? v < x : v > x)).length
})
function largest(l: number[]): number {
  let m = l.length ? l[0] : 0
  for (const n of l) if (n > m) m = n
  return m
}
const nth = (k: Arg) => {
  const n = whole(k)
  return n < 1 ? stop('#NUM!', 'the first is 1') : n
}

// Text
add('CONCATENATE', 1, many, '(texts…): one after another', (a) => a.map((x) => str(x)).join(''))
add('CONCAT', 1, many, '(texts or blocks…): one after another', (a) => a.flatMap((x) => area(x).values).map((v) => str(v)).join(''))
add('TEXTJOIN', 3, many, '(between, skip empty, texts…): joined', ([between, skip, ...a]) => {
  const all = a.flatMap((x) => area(x).values).map((v) => str(v))
  return (bool(skip) ? all.filter((t) => t !== '') : all).join(str(between))
})
const length = (a: Arg, or: number) => {
  const n = whole(a, or)
  return n < 0 ? stop('#VALUE!', 'this cannot be less than nothing') : n
}
add('LEFT', 1, 2, '(text, [letters])', ([t, n]) => str(t).slice(0, length(n, 1)))
add('RIGHT', 1, 2, '(text, [letters])', ([t, n]) => {
  const k = length(n, 1)
  return k ? str(t).slice(-k) : ''
})
add('MID', 3, 3, '(text, first, letters)', ([t, from, n]) => {
  const f = whole(from)
  if (f < 1) stop('#VALUE!', 'the first letter is 1')
  return str(t).slice(f - 1, f - 1 + length(n, 0))
})
add('LEN', 1, 1, '(text): how many letters', ([t]) => str(t).length)
add('LOWER', 1, 1, '(text)', ([t]) => str(t).toLowerCase())
add('UPPER', 1, 1, '(text)', ([t]) => str(t).toUpperCase())
add('PROPER', 1, 1, '(text): Each Word So', ([t]) => str(t).toLowerCase().replace(/(^|[^\p{L}])(\p{L})/gu, (_, a: string, b: string) => a + b.toUpperCase()))
add('TRIM', 1, 1, '(text): without spaces to spare', ([t]) => str(t).trim().replace(/ +/g, ' '))
add('EXACT', 2, 2, '(text, text): the same, capitals too', ([a, b]) => str(a) === str(b))
add('REPT', 2, 2, '(text, times)', ([t, n]) => {
  const [s, k] = [str(t), length(n, 0)]
  return s.length * k > 32_767 ? stop('#VALUE!', 'the text is too long') : s.repeat(k)
})
add('SUBSTITUTE', 3, 4, '(text, old, new, [which]): old replaced', ([t, old, fresh, which]) => {
  const [s, o, f] = [str(t), str(old), str(fresh)]
  if (!o) return s
  if (which === undefined) return s.replaceAll(o, () => f)
  const k = nth(which)
  let at = -1
  for (let i = 0; i < k; i++) {
    at = s.indexOf(o, at < 0 ? 0 : at + o.length)
    if (at < 0) return s
  }
  return s.slice(0, at) + f + s.slice(at + o.length)
})
add('REPLACE', 4, 4, '(text, first, letters, new)', ([t, from, n, fresh]) => {
  const [s, f] = [str(t), whole(from)]
  if (f < 1) stop('#VALUE!', 'the first letter is 1')
  return s.slice(0, f - 1) + str(fresh) + s.slice(f - 1 + length(n, 0))
})
const where = (at: number) => (at < 0 ? stop('#VALUE!', 'it is not in the text') : at + 1)
add('FIND', 2, 3, '(what, text, [from]): where it is, capitals counted', ([w, t, from]) => where(str(t).indexOf(str(w), Math.max(0, whole(from, 1) - 1))))
add('SEARCH', 2, 3, '(what, text, [from]): where it is, * and ? standing for any', ([w, t, from]) => {
  const start = Math.max(0, whole(from, 1) - 1)
  const at = str(t).slice(start).search(wildcard(str(w), false))
  return where(at < 0 ? -1 : at + start)
})
add('TEXT', 2, 2, '(value, pattern): as text, such as "0.00" or "d mmm"', ([v, p]) => textOf(one(v), str(p)))
add('VALUE', 1, 1, '(text): the number it says', ([t]) => num(t))
add('CHAR', 1, 1, '(number): the letter of that number', ([n]) => {
  const k = whole(n)
  return k < 1 || k > 0x10ffff || (k >= 0xd800 && k < 0xe000) ? stop('#VALUE!', 'there is no such letter') : String.fromCodePoint(k)
})
add('CODE', 1, 1, '(text): its first letter’s number', ([t]) => str(t).codePointAt(0) ?? err('#VALUE!', 'the text is empty'))

// Dates
add('TODAY', 0, 0, '(): the date now', () => Math.floor(nowSerial()), { changes: true })
add('NOW', 0, 0, '(): the date and time now', () => nowSerial(), { changes: true })
add('DATE', 3, 3, '(year, month, day)', ([y, m, d]) => {
  const year = whole(y)
  const s = dateSerial(year < 1900 ? year + 1900 : year, whole(m), whole(d))
  return s < 0 || s >= lastDate ? stop('#NUM!', 'this is not a date') : s
})
add('DATEVALUE', 1, 1, '(text): the date it says', ([t]) => {
  const v = one(t)
  return typeof v === 'number' ? Math.floor(v) : Math.floor(readNumber(str(t))?.value ?? stop('#VALUE!', 'this is not a date'))
})
add('TIME', 3, 3, '(hours, minutes, seconds)', ([h, m, s]) => {
  const t = (whole(h) * 3600 + whole(m) * 60 + whole(s)) / 86_400
  return t < 0 ? stop('#NUM!', 'this is not a time') : t % 1
})
add('YEAR', 1, 1, '(date)', ([d]) => parts(date(d)).y)
add('MONTH', 1, 1, '(date): 1 to 12', ([d]) => parts(date(d)).m)
add('DAY', 1, 1, '(date): 1 to 31', ([d]) => parts(date(d)).d)
add('HOUR', 1, 1, '(time): 0 to 23', ([d]) => dateOf(date(d)).getUTCHours())
add('MINUTE', 1, 1, '(time)', ([d]) => dateOf(date(d)).getUTCMinutes())
add('SECOND', 1, 1, '(time)', ([d]) => dateOf(date(d)).getUTCSeconds())
add('WEEKDAY', 1, 2, '(date, [kind]): 1 is Sunday, or with kind 2 Monday', ([d, k]) => {
  const w = parts(date(d)).w
  const kind = whole(k, 1)
  return kind === 1 ? w + 1 : kind === 2 ? ((w + 6) % 7) + 1 : kind === 3 ? (w + 6) % 7 : stop('#NUM!', 'the kind is 1, 2 or 3')
})
add('WEEKNUM', 1, 2, '(date, [kind]): the week of the year; kind 21 is ISO’s', ([d, k]) => {
  const s = Math.floor(date(d))
  const p = parts(s)
  const kind = whole(k, 1)
  if (kind === 21) {
    const thursday = s - ((p.w + 6) % 7) + 3
    return Math.floor((thursday - dateSerial(parts(thursday).y, 1, 1)) / 7) + 1
  }
  const first = dateSerial(p.y, 1, 1)
  const lead = (parts(first).w + (kind === 2 ? 6 : 0)) % 7
  return Math.floor((s - first + lead) / 7) + 1
})
add('EDATE', 2, 2, '(date, months): so many months on', ([d, n]) => monthsOn(date(d), whole(n), false))
add('EOMONTH', 2, 2, '(date, months): the last day of that month', ([d, n]) => monthsOn(date(d), whole(n), true))
add('DAYS', 2, 2, '(end, start): the days between', ([e, s]) => Math.floor(date(e)) - Math.floor(date(s)))
add('DATEDIF', 3, 3, '(start, end, "y", "m" or "d"): whole years, months or days', ([s, e, u]) => {
  const [a, b] = [Math.floor(date(s)), Math.floor(date(e))]
  if (a > b) stop('#NUM!', 'the end is before the start')
  const [p, q] = [parts(a), parts(b)]
  const m = (q.y - p.y) * 12 + q.m - p.m - (q.d < p.d ? 1 : 0)
  switch (str(u).toLowerCase()) {
    case 'd':
      return b - a
    case 'm':
      return m
    case 'y':
      return Math.floor(m / 12)
    case 'ym':
      return m % 12
    case 'md':
      return b - monthsOn(a, m, false)
    case 'yd':
      return b - monthsOn(a, Math.floor(m / 12) * 12, false)
  }
  return stop('#NUM!', 'the last is "y", "m" or "d"')
})
add('NETWORKDAYS', 2, 3, '(start, end, [days off]): working days, both counted', ([s, e, off]) => {
  const [a, b] = [Math.floor(date(s)), Math.floor(date(e))]
  const [from, to] = a <= b ? [a, b] : [b, a]
  const weeks = Math.floor((to - from + 1) / 7)
  let n = weeks * 5
  for (let d = from + weeks * 7; d <= to; d++) if (!weekend(d)) n++
  for (const d of free(off)) if (d >= from && d <= to && !weekend(d)) n--
  return a <= b ? n : -n
})
add('WORKDAY', 2, 3, '(start, days, [days off]): so many working days on', ([s, n, off]) => {
  let d = Math.floor(date(s))
  const none = free(off)
  let left = whole(n)
  if (Math.abs(left) > 1_000_000) stop('#NUM!', 'this is not a date')
  const step = Math.sign(left)
  while (left !== 0) {
    d += step
    if (!weekend(d) && !none.has(d)) left -= step
  }
  return date(d)
})

// Looking up
add('VLOOKUP', 3, 4, '(what, table, column, [nearly]): from the row that begins with it; nearly is TRUE unless said', ([v, t, c, near]) => {
  const [x, table, col] = [one(v), area(t), whole(c)]
  if (col < 1) stop('#VALUE!', 'the first column is 1')
  if (col > table.cols) stop('#REF!', 'the table has fewer columns')
  const first = table.cols === 1 ? table : new Area(table.rows, 1, table.values.filter((_, i) => i % table.cols === 0))
  const exact = !bool(near, true)
  const at = exact && !(typeof x === 'string' && /[*?~]/.test(x)) ? table.find(x, 0) : position(x, first, exact ? 0 : 1)
  return at < 0 ? missing(x) : table.at(at, col - 1)
})
add('HLOOKUP', 3, 4, '(what, table, row, [nearly]): from the column that begins with it', ([v, t, r, near]) => {
  const [x, table, row] = [one(v), area(t), whole(r)]
  if (row < 1) stop('#VALUE!', 'the first row is 1')
  if (row > table.rows) stop('#REF!', 'the table has fewer rows')
  const at = position(x, new Area(1, table.cols, table.values.slice(0, table.cols)), bool(near, true) ? 1 : 0)
  return at < 0 ? missing(x) : table.at(row - 1, at)
})
add('XLOOKUP', 3, 6, '(what, where, from, [if none], [how], [direction]): exactly, unless how is -1 (or the next smaller), 1 (larger) or 2 (* and ?)', ([v, w, from, none, how, back]) => {
  const [x, l, f] = [one(v), line(w), area(from)]
  const n = l.values.length
  const down = l.cols === 1
  if ((down ? f.rows : f.cols) !== n) stop('#VALUE!', 'the blocks are not the same size')
  const mode = whole(how)
  let at = -1
  if (mode === 0 && down && whole(back, 1) >= 0) at = l.find(x, 0)
  else {
    const re = mode === 2 && typeof x === 'string' ? wildcard(x) : undefined
    let best: Value = null
    const from1 = whole(back, 1) >= 0
    for (let k = 0; k < n; k++) {
      const i = from1 ? k : n - 1 - k
      const y = l.values[i]
      if (y === null || isError(y)) continue
      if (re ? typeof y === 'string' && re.test(y) : typeof y === typeof x && compare(y, x) === 0) {
        at = i
        break
      }
      if ((mode === 1 || mode === -1) && typeof y === typeof x && compare(y, x) * mode > 0 && (best === null || compare(y, best) * mode < 0)) {
        best = y
        at = i
      }
    }
  }
  if (at < 0) return none === undefined ? missing(x) : none
  if (down) return f.cols === 1 ? f.at(at, 0) : new Area(1, f.cols, f.values.slice(at * f.cols, (at + 1) * f.cols))
  return f.rows === 1 ? f.at(0, at) : new Area(f.rows, 1, f.values.filter((_, i) => i % f.cols === at))
})
add('MATCH', 2, 3, '(what, where, [how]): its place; how is 0 for exactly', ([v, w, how]) => {
  const x = one(v)
  const at = position(x, line(w), Math.sign(num(how, 1)))
  return at < 0 ? missing(x) : at + 1
})
add('INDEX', 2, 3, '(block, row, [column]): the value there', ([a, r, c]) => {
  const b = area(a)
  let [row, col] = [whole(r), c === undefined ? undefined : whole(c)]
  if (col === undefined && b.rows === 1) [row, col] = [1, row]
  col ??= b.cols === 1 ? 1 : 0
  if (row < 0 || col < 0) stop('#VALUE!', 'the first is 1')
  if (row > b.rows || col > b.cols) stop('#REF!', 'the block is not so large')
  if (row && col) return b.at(row - 1, col - 1)
  if (row) return new Area(1, b.cols, b.values.slice((row - 1) * b.cols, row * b.cols), b.cells)
  if (col) return new Area(b.rows, 1, b.values.filter((_, i) => i % b.cols === col - 1), b.cells)
  return b
})
lazy('CHOOSE', 2, many, '(which, values…): the first, second and so on', (c) => {
  const k = whole(c.arg(0))
  return k < 1 || k >= c.count ? stop('#VALUE!', 'there is no such choice') : c.arg(k)
})
lazy('ROW', 0, 1, '([cell]): its row’s number', (c) => (c.count ? (c.block(0) ?? stop('#VALUE!', 'a cell is wanted here')).row : c.here().row) + 1)
lazy('COLUMN', 0, 1, '([cell]): its column’s number', (c) => (c.count ? (c.block(0) ?? stop('#VALUE!', 'a cell is wanted here')).col : c.here().col) + 1)
lazy('ROWS', 1, 1, '(block): how many rows', (c) => c.block(0)?.rows ?? area(c.arg(0)).rows)
lazy('COLUMNS', 1, 1, '(block): how many columns', (c) => c.block(0)?.cols ?? area(c.arg(0)).cols)

// Choosing
lazy('IF', 2, 3, '(condition, then, [else])', (c) => (bool(c.arg(0)) ? c.arg(1) : c.count > 2 ? c.arg(2) : false))
lazy('IFS', 2, many, '(condition, then, …): the first that holds', (c) => {
  for (let i = 0; i + 1 < c.count; i += 2) if (bool(c.arg(i))) return c.arg(i + 1)
  return err('#N/A', 'none of the conditions holds')
})
lazy('SWITCH', 3, many, '(value, is, then, …, [else])', (c) => {
  const v = one(c.arg(0))
  let i = 1
  for (; i + 1 < c.count; i += 2) if (compare(v, one(c.arg(i))) === 0) return c.arg(i + 1)
  return i < c.count ? c.arg(i) : err('#N/A', 'it is none of these')
})
lazy('IFERROR', 1, 2, '(value, instead): instead when the value is an error', (c) => {
  const v = c.arg(0)
  const failed = v instanceof Area ? v.values.length === 1 && isError(v.values[0]) : isError(v)
  return failed ? (c.count > 1 ? c.arg(1) : null) : v
})
lazy('IFNA', 2, 2, '(value, instead): instead when nothing was found', (c) => {
  const v = c.arg(0)
  return isError(v) && v.code === '#N/A' ? c.arg(1) : v
})
function truths(args: Arg[]): boolean[] {
  const out: boolean[] = []
  for (const a of args) {
    if (a instanceof Area) {
      for (const v of a.values) {
        if (isError(v)) throw new Stop(v)
        if (typeof v === 'boolean' || typeof v === 'number') out.push(!!v)
      }
    } else if (a !== undefined) out.push(bool(a))
  }
  return out.length ? out : stop('#VALUE!', 'there is nothing here that is true or false')
}
add('AND', 1, many, '(conditions…): whether all hold', (a) => truths(a).every(Boolean))
add('OR', 1, many, '(conditions…): whether any holds', (a) => truths(a).some(Boolean))
add('XOR', 1, many, '(conditions…): whether an odd number hold', (a) => truths(a).filter(Boolean).length % 2 === 1)
add('NOT', 1, 1, '(condition)', ([a]) => !bool(a))
add('TRUE', 0, 0, '()', () => true)
add('FALSE', 0, 0, '()', () => false)
add('NA', 0, 0, '(): #N/A, for what is not known', () => err('#N/A'))
const raw = (a: Arg): Value => (a instanceof Area ? (a.values.length === 1 ? a.values[0] : err('#VALUE!')) : (a ?? null))
add('ISBLANK', 1, 1, '(value): whether it is empty', ([a]) => raw(a) === null)
add('ISNUMBER', 1, 1, '(value)', ([a]) => typeof raw(a) === 'number')
add('ISTEXT', 1, 1, '(value)', ([a]) => typeof raw(a) === 'string')
add('ISLOGICAL', 1, 1, '(value): whether it is true or false', ([a]) => typeof raw(a) === 'boolean')
add('ISERROR', 1, 1, '(value)', ([a]) => isError(raw(a)))
add('ISNA', 1, 1, '(value): whether it is #N/A', ([a]) => {
  const v = raw(a)
  return isError(v) && v.code === '#N/A'
})

// Money
add('PMT', 3, 5, '(rate, payments, loan, [left over], [at start]): each payment', ([r, n, pv, fv, s]) => payment(num(r), num(n), num(pv), num(fv), due(s)))
add('IPMT', 4, 6, '(rate, which, payments, loan, [left over], [at start]): the interest in one', ([r, p, n, pv, fv, s]) => interest(num(r), num(p), num(n), num(pv), num(fv), due(s)))
add('PPMT', 4, 6, '(rate, which, payments, loan, [left over], [at start]): what one pays off', ([r, p, n, pv, fv, s]) =>
  payment(num(r), num(n), num(pv), num(fv), due(s)) - interest(num(r), num(p), num(n), num(pv), num(fv), due(s)))
add('FV', 3, 5, '(rate, payments, payment, [now], [at start]): what it grows to', ([r, n, p, pv, s]) => future(num(r), num(n), num(p), num(pv), due(s)) || 0)
add('PV', 3, 5, '(rate, payments, payment, [at the end], [at start]): what it is worth now', ([r, n, p, fv, s]) => {
  const [rate, k, pmt, f, start] = [num(r), num(n), num(p), num(fv), due(s)]
  if (rate === 0) return -(f + pmt * k) || 0
  return -(f + (pmt * (1 + rate * start) * (growth(rate, k) - 1)) / rate) / growth(rate, k)
})
add('NPER', 3, 5, '(rate, payment, loan, [left over], [at start]): how many payments', ([r, p, pv, fv, s]) => {
  const [rate, pmt, v, f] = [num(r), num(p), num(pv), num(fv)]
  if (rate === 0) return pmt === 0 ? stop('#NUM!', 'nothing is paid') : -(v + f) / pmt
  const k = (pmt * (1 + rate * due(s))) / rate
  return Math.log((k - f) / (k + v)) / Math.log(1 + rate)
})
add('RATE', 3, 6, '(payments, payment, loan, [left over], [at start], [guess]): the rate for each', ([n, p, pv, fv, s, g]) => {
  const [k, pmt, v, f, start] = [num(n), num(p), num(pv), num(fv), due(s)]
  return root((r) => (Math.abs(r) < 1e-11 ? v + pmt * k + f : v * growth(r, k) + (pmt * (1 + r * start) * (growth(r, k) - 1)) / r + f), num(g, 0.1))
})
add('NPV', 2, many, '(rate, amounts…): what later amounts are worth now', ([r, ...a]) => {
  const rate = num(r)
  if (rate === -1) stop('#DIV/0!')
  return sum(numbers(a).map((v, i) => v / growth(rate, i + 1)))
})
add('IRR', 1, 2, '(amounts, [guess]): the rate they earn', ([a, g]) => {
  const l = numbers([a])
  if (!l.some((v) => v > 0) || !l.some((v) => v < 0)) stop('#NUM!', 'some must be paid and some received')
  return root((r) => l.reduce((t, v, i) => t + v / growth(r, i), 0), num(g, 0.1))
})
