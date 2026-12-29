// Figures in words, as the server's figures.Say writes them (forge 72c-1).

export type Unit = 'count' | 'rate' | 'seconds' | 'bytes' | 'bytesRate' | 'share' | 'usd'

const UNITS: Unit[] = ['count', 'rate', 'seconds', 'bytes', 'bytesRate', 'share', 'usd']
export const unitOf = (v: unknown): Unit => (UNITS.includes(v as Unit) ? (v as Unit) : 'count')

function trim(v: number, digits: number): string {
  let s = v.toFixed(digits)
  if (s.includes('.')) s = s.replace(/0+$/, '').replace(/\.$/, '')
  return s === '-0' ? '0' : s
}

function group(s: string): string {
  const [whole, rest] = s.split('.')
  return whole.replace(/\B(?=(\d{3})+(?!\d))/g, ',') + (rest ? `.${rest}` : '')
}

function count(v: number): string {
  const a = Math.abs(v)
  if (a >= 1e9) return `${trim(v / 1e9, 1)}B`
  if (a >= 1e6) return `${trim(v / 1e6, 1)}M`
  if (a >= 1e4) return `${trim(v / 1e3, 1)}K`
  if (a >= 100 || Number.isInteger(v)) return group(trim(v, 0))
  if (a >= 0.095) return trim(v, 1)
  return a > 0 ? '<0.1' : '0'
}

function bytes(v: number): string {
  for (const [name, power] of [['TB', 40], ['GB', 30], ['MB', 20], ['KB', 10]] as const) {
    const n = v / 2 ** power
    if (Math.abs(n) >= 1) return `${trim(n, Math.abs(n) >= 100 ? 0 : 1)} ${name}`
  }
  return `${trim(v, 0)} B`
}

export function lasted(seconds: number): string {
  for (const [name, of] of [['day', 86400], ['hour', 3600], ['minute', 60]] as const) {
    if (seconds >= of) {
      const n = Math.round(seconds / of)
      return n === 1 ? `1 ${name}` : `${n} ${name}s`
    }
  }
  return 'under a minute'
}

function time(v: number): string {
  if (v <= 0) return '0 ms'
  if (v < 0.0001) return '<0.1 ms'
  if (v < 0.01) return `${trim(v * 1000, 1)} ms`
  if (v < 1) return `${trim(v * 1000, 0)} ms`
  if (v < 10) return `${trim(v, 1)} s`
  return v < 120 ? `${trim(v, 0)} s` : lasted(v)
}

export function say(v: number, unit: Unit): string {
  if (v < 0) return `-${say(-v, unit)}`
  switch (unit) {
    case 'seconds':
      return time(v)
    case 'bytes':
      return bytes(v)
    case 'bytesRate':
      return `${bytes(v)}/s`
    case 'share':
      return `${trim(v * 100, v > 0 && v < 0.1 ? 1 : 0)}%`
    case 'usd':
      return v > 0 && v < 0.01 ? '<$0.01' : `$${group(v.toFixed(2))}`
    case 'rate':
      return `${count(v)}/s`
  }
  return count(v)
}

// The values of an axis from 0 to at least max: few, and round in its unit
export function ticksOf(max: number, unit: Unit, wanted = 4): number[] {
  if (!(max > 0)) return [0, 1]
  let scale = 1
  if (unit === 'bytes' || unit === 'bytesRate') scale = 1024 ** Math.max(0, Math.floor(Math.log2(max) / 10))
  if (unit === 'seconds' && max >= 120) scale = max >= 7200 ? 3600 : 60
  const raw = max / scale / wanted
  const power = 10 ** Math.floor(Math.log10(raw))
  const step = ([1, 2, 2.5, 5, 10].find((m) => m * power >= raw * 0.999) ?? 10) * power * scale
  const out: number[] = []
  for (let i = 0; i <= Math.ceil(max / step - 1e-6); i++) out.push(Number((i * step).toPrecision(12)))
  return out
}

// The axis of figures that may go below nothing: always with 0 on it
export function axis(low: number, high: number, unit: Unit, wanted = 4): number[] {
  if (low >= 0) return ticksOf(high, unit, wanted)
  const step = ticksOf(Math.max(high, -low), unit, wanted)[1]
  const out: number[] = []
  for (let i = Math.floor(low / step + 1e-6); i <= Math.ceil(high / step - 1e-6); i++) out.push(Number((i * step).toPrecision(12)))
  return out
}

// An axis value: more digits than say gives where its neighbours need them
export function sayTick(v: number, unit: Unit, step: number): string {
  if (v < 0) return `-${sayTick(-v, unit, step)}`
  if (v === 0) return unit === 'share' ? '0%' : unit === 'usd' ? '$0' : '0'
  if (unit === 'seconds' && v >= 120) return v >= 7200 ? `${trim(v / 3600, 1)} h` : `${trim(v / 60, 1)} min`
  if (unit === 'seconds' && v < 1) return `${trim(v * 1000, step < 0.001 ? 1 : 0)} ms`
  if (unit === 'usd') return `$${group(trim(v, step < 1 ? Math.min(6, Math.ceil(-Math.log10(step))) : 0))}`
  if ((unit === 'count' || unit === 'rate') && step < 1) return trim(v, Math.min(6, Math.ceil(-Math.log10(step) + 0.01))) + (unit === 'rate' ? '/s' : '')
  return say(v, unit)
}
