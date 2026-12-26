import { moons } from '../sky/Moons.ts'
import type { Dish, Rules } from './Rules.ts'
import type { Say } from './Words.ts'

// The inner pool (the Hum), the Chill and Hunger (forge 375 S8): one pool
// whose size the sky sets; it fills through stillness, a breath in and out
// at a quiet hearth, not with time. Spending it leaves the Chill and
// Hunger spikes; hot food clears them. The numbers and names are the game's.

export interface Body {
  hum: number
  chill: number // 0 to 100
  hunger: number // 0 to 100
}

// What the sky lets the pool hold: little in the greater moon's dark, more
// as it fills, and more again when the lesser is full
export function humPool(night: number, r: Rules): number {
  const m = moons(night, r.moons)
  const { pool } = r.hum
  if (m.greater.lit < r.moons.greater.dark) return pool.dark
  return Math.min(pool.most, pool.base + Math.round(pool.greater * m.greater.lit) + (m.lesser.lit > r.moons.lesser.full ? pool.lesser : 0))
}

const clamp = (v: number) => Math.max(0, Math.min(100, v))

// One breath of stillness at a quiet place
export function breathe(b: Body, pool: number): Body {
  return { ...b, hum: Math.min(pool, b.hum + 1) }
}

// The Hum cadence spends one
export function spendHum(b: Body, r: Rules): Body {
  if (b.hum < 1) return b
  return { hum: b.hum - 1, chill: clamp(b.chill + r.hum.chill), hunger: clamp(b.hunger + r.hum.hunger) }
}

// Time passing: hunger grows, faster while chilled; the chill fades slowly
export function stepBody(b: Body, dt: number, r: Rules): Body {
  const hunger = clamp(b.hunger + (100 / (r.hum.hungerMinutes * 60)) * dt * (1 + b.chill / 50))
  const chill = clamp(b.chill - (100 / (r.hum.chillFadeMinutes * 60)) * dt)
  return { hum: b.hum, chill, hunger }
}

export function cook(b: Body, d: { chill: number; hunger: number }): Body {
  return { hum: b.hum, chill: clamp(b.chill - d.chill), hunger: clamp(b.hunger - d.hunger) }
}

// What the body says, worst first
export function bodyLine(b: Body): 'chilled' | 'ravenous' | 'hungry' | null {
  if (b.chill >= 50) return 'chilled'
  if (b.hunger >= 80) return 'ravenous'
  if (b.hunger >= 55) return 'hungry'
  return null
}

export function rounded(b: Body): Body {
  return { hum: Math.round(b.hum), chill: Math.round(b.chill), hunger: Math.round(b.hunger) }
}

// The Hum's pips, the Chill and Hunger, under the moons
export class BodyHud {
  readonly el: HTMLDivElement
  private pips: HTMLDivElement
  private chill: HTMLDivElement
  private hunger: HTMLDivElement
  private line: HTMLDivElement
  private clock: HTMLDivElement
  private rows: HTMLDivElement[] = []
  private names: HTMLSpanElement[] = []

  constructor(container: HTMLElement, bottom = 56) {
    const el = document.createElement('div')
    el.dataset.body = ''
    el.style.cssText = `position:absolute;left:12px;bottom:${bottom}px;width:150px;padding:6px 8px;border-radius:6px;background:rgba(10,12,20,.6);font:11px system-ui,sans-serif;color:#e8eef4;pointer-events:none;display:none;z-index:2`
    this.clock = document.createElement('div')
    this.clock.dataset.clock = ''
    this.clock.style.cssText = 'font-weight:600;margin-bottom:3px'
    el.appendChild(this.clock)
    this.pips = document.createElement('div')
    this.pips.dataset.hum = ''
    this.pips.style.cssText = 'font-size:13px;letter-spacing:2px;color:#f4d27a'
    const bar = (color: string) => {
      const row = document.createElement('div')
      row.style.cssText = 'display:flex;align-items:center;gap:6px;margin-top:4px'
      const name = document.createElement('span')
      this.names.push(name)
      name.style.width = '44px'
      const track = document.createElement('div')
      track.style.cssText = 'flex:1;height:6px;background:rgba(0,0,0,.6);border-radius:3px;overflow:hidden'
      const fill = document.createElement('div')
      fill.style.cssText = `height:100%;width:0;background:${color}`
      track.appendChild(fill)
      row.append(name, track)
      el.appendChild(row)
      this.rows.push(row)
      return fill
    }
    el.appendChild(this.pips)
    this.chill = bar('#a8d8ff')
    this.hunger = bar('#e8a860')
    this.line = document.createElement('div')
    this.line.style.cssText = 'margin-top:4px;color:#ffd0b0;font-style:italic'
    el.appendChild(this.line)
    container.appendChild(el)
    this.el = el
  }

  // the body once the Hum is known; the clock (S9) whenever it is given
  show(b: Body | null, pool: number, words: Say<'body'>, clock?: string): void {
    this.el.style.display = b || clock ? 'block' : 'none'
    this.clock.textContent = clock ?? ''
    this.clock.style.display = clock ? 'block' : 'none'
    for (const r of [this.pips, this.line, ...this.rows]) r.style.display = b ? '' : 'none'
    if (!b) return
    this.names[0].textContent = words('chill')
    this.names[1].textContent = words('hunger')
    this.pips.textContent = `${words('hum')} ` + '◆'.repeat(Math.min(b.hum, pool)) + '◇'.repeat(Math.max(0, pool - b.hum))
    this.chill.style.width = `${b.chill}%`
    this.hunger.style.width = `${b.hunger}%`
    const line = bodyLine(b)
    this.line.textContent = line ? words(line) : ''
  }
}

// The breathing prompt: a ring that swells for the breath in and falls for the one out
export class BreathPrompt {
  private el: HTMLDivElement | null = null
  private ring: HTMLDivElement | null = null
  private label: HTMLDivElement | null = null
  private t = 0
  private inhale = 0
  private whole = 0
  private words: Say<'stillness'> | null = null
  private readonly container: HTMLElement
  constructor(container: HTMLElement) {
    this.container = container
  }

  get active(): boolean {
    return !!this.el
  }

  start(r: Rules, words: Say<'stillness'>): void {
    if (this.el) return
    this.words = words
    this.inhale = r.hum.breathIn
    this.whole = r.hum.breathIn + r.hum.breathOut
    this.t = 0
    const el = document.createElement('div')
    el.dataset.breath = ''
    el.style.cssText = 'position:absolute;left:50%;top:42%;transform:translate(-50%,-50%);width:180px;height:180px;display:flex;align-items:center;justify-content:center;pointer-events:none;z-index:3'
    const ring = document.createElement('div')
    ring.style.cssText = 'position:absolute;border-radius:50%;border:2px solid rgba(244,210,122,.85);box-shadow:0 0 18px rgba(244,210,122,.35)'
    const label = document.createElement('div')
    label.style.cssText = 'font:15px Georgia,serif;color:#f4e6c0;text-shadow:0 1px 3px #000'
    el.append(ring, label)
    this.container.appendChild(el)
    this.el = el
    this.ring = ring
    this.label = label
  }

  // Advances the prompt; true when a whole breath has been drawn
  step(dt: number): boolean {
    if (!this.el || !this.ring || !this.label) return false
    this.t += dt
    let done = false
    if (this.t >= this.whole) {
      this.t -= this.whole
      done = true
    }
    const inhale = this.t < this.inhale
    const k = inhale ? this.t / this.inhale : 1 - (this.t - this.inhale) / (this.whole - this.inhale)
    const size = 50 + 120 * k
    this.ring.style.width = this.ring.style.height = `${size}px`
    this.label.textContent = this.words!(inhale ? 'in' : 'out', { seconds: Math.ceil((inhale ? this.inhale : this.whole) - this.t) })
    return done
  }

  stop(): void {
    this.el?.remove()
    this.el = this.ring = this.label = null
  }
}

// The cooking panel by a hearth: each dish with the herb it needs
export function showCooking(container: HTMLElement, items: Readonly<Record<string, number>>, onCook: (d: Dish) => void, dishes: readonly Dish[], words: Say<'cooking'>): HTMLDivElement {
  const el = document.createElement('div')
  el.dataset.cooking = ''
  el.style.cssText = 'position:absolute;left:50%;top:50%;transform:translate(-50%,-50%);width:360px;padding:16px 18px;border-radius:6px;background:#efe3c8;color:#3a2a18;font:13px Georgia,serif;box-shadow:0 8px 30px rgba(0,0,0,.6);z-index:4'
  const h = document.createElement('div')
  h.textContent = words('title')
  h.style.cssText = 'font-size:16px;font-weight:bold;margin-bottom:8px'
  el.appendChild(h)
  for (const d of dishes) {
    const have = items[d.herb] ?? 0
    const b = document.createElement('button')
    b.dataset.dish = d.id
    b.disabled = have < 1
    b.style.cssText = 'display:block;width:100%;text-align:left;margin:6px 0;padding:8px 10px;border:1px solid #b39b70;border-radius:4px;background:#f8f0dc;color:inherit;font:inherit;cursor:pointer'
    const title = document.createElement('b')
    title.textContent = d.title
    const needs = document.createElement('span')
    needs.style.opacity = '0.7'
    needs.textContent = words('needs', { herb: d.herb, held: have })
    const line = document.createElement('i')
    line.textContent = d.line
    b.append(title, ' ', needs, document.createElement('br'), line)
    if (have < 1) b.style.opacity = '0.5'
    b.onclick = () => {
      el.remove()
      onCook(d)
    }
    el.appendChild(b)
  }
  const close = document.createElement('div')
  close.textContent = words('close')
  close.style.cssText = 'margin-top:6px;font-size:11px;opacity:.7'
  el.appendChild(close)
  container.appendChild(el)
  return el
}
