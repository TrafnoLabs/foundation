import { moons, type MoonPhase } from '../sky/Moons.ts'
import { humPool } from './Hum.ts'
import type { Rules } from './Rules.ts'
import type { Say } from './Words.ts'

// The story's clock and the moon almanac. How long an hour
// is, when night falls and which calendar night the story starts on are the
// game's rules. A night belongs to the evening it starts in, so the small
// hours count as the night before.

export interface Clock {
  day: number // days since the story's first night
  hour: number // 0 to 24
}

export function clockStart(r: Rules): Clock {
  return { day: 0, hour: r.clock.startHour }
}

export function stepClock(c: Clock, dt: number, r: Rules): Clock {
  let hour = c.hour + dt / r.clock.secondsPerHour
  let day = c.day
  while (hour >= 24) {
    hour -= 24
    day++
  }
  return { day, hour }
}

export function isDay(c: Clock, r: Rules): boolean {
  return c.hour >= r.clock.dawn && c.hour < r.clock.dusk
}

// The calendar night the moons follow
export function nightOf(c: Clock, r: Rules): number {
  return r.clock.firstNight + c.day - (c.hour < r.clock.dawn ? 1 : 0)
}

// The story's day a calendar night falls on
export function dayOf(night: number, r: Rules): number {
  return night - r.clock.firstNight
}

// Sleeping by a hearth: wake the next morning (the same one in the small hours)
export function sleep(c: Clock, r: Rules): Clock {
  return { day: c.hour < r.clock.dawn ? c.day : c.day + 1, hour: r.clock.wake }
}

// The clock once something that takes days is over
export function after(c: Clock, passes: { days: number; hour: number }): Clock {
  return { day: c.day + passes.days, hour: passes.hour }
}

// Of a day on the road, this many hours are walked
export const ROAD_HOURS = 10

// The clock at the end of a journey of so many days: what is left over the
// whole ones is hours on the road
export function arrived(c: Clock, days: number): Clock {
  const whole = Math.floor(days)
  const hour = c.hour + (days - whole) * ROAD_HOURS
  return { day: c.day + whole + Math.floor(hour / 24), hour: hour % 24 }
}

// Night falls or is falling: a hearth will let you sleep
export function canSleep(c: Clock, r: Rules): boolean {
  return c.hour >= r.clock.dusk - 1 || c.hour < r.clock.dawn
}

export function clockText(c: Clock, r: Rules, words: Say<'light'>): string {
  const h = Math.floor(c.hour)
  const m = Math.floor((c.hour - h) * 60)
  return words(isDay(c, r) ? 'clock' : 'clockNight', { day: c.day + 1, time: `${String(h).padStart(2, '0')}:${String(m).padStart(2, '0')}` })
}

// A moon's glyph for its phase
export function moonGlyph(m: MoonPhase): string {
  const glyphs = ['🌑', '🌒', '🌓', '🌔', '🌕', '🌖', '🌗', '🌘']
  return glyphs[Math.round(m.phase * 8) % 8]
}

export interface AlmanacRow {
  night: number
  greater: MoonPhase
  lesser: MoonPhase
  hum: number
  note: SkyNote | null
}

export type SkyNote = 'bothFull' | 'bothDark' | 'greaterDark' | 'lesserFull' | 'lesserDark' | 'greaterWaning' | 'greaterWaxing'

// What a night's sky is, by the name of the game's words for it
export function skyNote(night: number, r: Rules): SkyNote | null {
  const { greater, lesser } = r.moons
  const m = moons(night, r.moons)
  // both full (or dark) within half a night: rare
  const near = (p: number, at: number, period: number) => Math.abs(p - at) <= 0.5 / period + 1e-9 || Math.abs(p - at - 1) <= 0.5 / period + 1e-9
  if (near(m.greater.phase, 0.5, greater.period) && near(m.lesser.phase, 0.5, lesser.period)) return 'bothFull'
  if (near(m.greater.phase, 0, greater.period) && near(m.lesser.phase, 0, lesser.period)) return 'bothDark'
  if (m.greater.lit < greater.dark) return 'greaterDark'
  if (m.lesser.lit > lesser.full) return 'lesserFull'
  if (m.lesser.lit < lesser.dark) return 'lesserDark'
  if (!m.greater.waxing && m.greater.lit < 0.4) return 'greaterWaning'
  if (m.greater.waxing && m.greater.lit > 0.6) return 'greaterWaxing'
  return null
}

// The next n nights from a night
export function almanac(from: number, r: Rules, n = 14): AlmanacRow[] {
  return Array.from({ length: n }, (_, i) => {
    const night = from + i
    const m = moons(night, r.moons)
    return { night, greater: m.greater, lesser: m.lesser, hum: humPool(night, r), note: skyNote(night, r) }
  })
}

// The almanac's page, styled as the herbal is
export function showAlmanac(container: HTMLElement, clock: Clock, r: Rules, words: Say<'almanac'>, light: Say<'light'>): HTMLDivElement {
  const el = document.createElement('div')
  el.dataset.almanac = ''
  el.style.cssText = 'position:absolute;left:50%;top:50%;transform:translate(-50%,-50%);width:440px;max-height:calc(100% - 40px);overflow-y:auto;padding:16px 18px;border-radius:6px;background:#efe3c8;color:#3a2a18;font:13px Georgia,serif;box-shadow:0 8px 30px rgba(0,0,0,.6);z-index:4;box-sizing:border-box'
  const h = document.createElement('div')
  h.textContent = words('title')
  h.style.cssText = 'font-size:16px;font-weight:bold'
  const sub = document.createElement('div')
  sub.textContent = words('about', { clock: clockText(clock, r, light), greater: r.moons.greater.period, lesser: r.moons.lesser.period })
  sub.style.cssText = 'font-style:italic;margin:4px 0 8px'
  el.append(h, sub)
  const tonight = nightOf(clock, r)
  for (const row of almanac(tonight, r)) {
    const line = document.createElement('div')
    line.dataset.night = String(row.night)
    line.style.cssText = `display:flex;gap:8px;align-items:center;padding:3px 0;border-top:1px solid #d8c8a4${row.night === tonight ? ';font-weight:bold' : ''}`
    const when = document.createElement('span')
    when.style.width = '74px'
    when.textContent = row.night === tonight ? words('tonight') : row.night === tonight + 1 ? words('tomorrow') : words('later', { nights: row.night - tonight })
    const sky = document.createElement('span')
    sky.style.cssText = 'width:52px;font-size:15px'
    sky.textContent = moonGlyph(row.greater) + moonGlyph(row.lesser)
    sky.title = `Greater ${Math.round(row.greater.lit * 100)}% lit, lesser ${Math.round(row.lesser.lit * 100)}%`
    const hum = document.createElement('span')
    hum.style.cssText = 'width:56px;color:#7a5a10'
    hum.textContent = '◆'.repeat(row.hum)
    const note = document.createElement('span')
    note.style.cssText = 'flex:1;font-style:italic'
    note.textContent = row.note ? words(row.note) : ''
    line.append(when, sky, hum, note)
    el.appendChild(line)
  }
  const close = document.createElement('div')
  close.textContent = `${words('foot')} · ${words('close')}`
  close.style.cssText = 'margin-top:8px;font-size:11px;opacity:.7'
  el.appendChild(close)
  container.appendChild(el)
  return el
}
