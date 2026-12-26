import { cook, spendHum, type Body } from './Hum.ts'
import type { Card, CardDef, Dish, EffectDef, Rules } from './Rules.ts'
import type { Say } from './Words.ts'

// The day's card (forge 375 S11): a daily one-card draw gives a tone for
// the day, a light buff or warning. Each morning's card is the same for a
// story and a day, so it needs no saving. The deck and what each card does
// are the game's.

export interface Effect {
  speed: number // walking speed, times
  chill: number // the chill a spent Hum leaves, times
  cook: number // what hot food clears, times
  hum: number // Hum added to the sky's pool
  reveal: boolean // what is hidden nearby glows
  ache: number // the chill does not fall below this
}

// What several effects change together
export function together(effects: readonly (EffectDef | undefined)[]): Effect {
  const all: Effect = { speed: 1, chill: 1, cook: 1, hum: 0, reveal: false, ache: 0 }
  for (const e of effects) {
    if (!e) continue
    all.speed *= e.speed ?? 1
    all.chill *= e.chill ?? 1
    all.cook *= e.cook ?? 1
    all.hum += e.hum ?? 0
    all.reveal ||= !!e.reveal
    all.ache = Math.max(all.ache, e.ache ?? 0)
  }
  return all
}

// The card drawn from a deck, the same for the same seed
export function drawCard(deck: readonly CardDef[], seed: number): CardDef {
  // a full integer mix, so seeds a day apart draw unrelated cards (S11)
  let h = (seed | 0) ^ 0x9e3779b9
  h = Math.imul(h ^ (h >>> 16), 0x85ebca6b)
  h = Math.imul(h ^ (h >>> 13), 0xc2b2ae35)
  h ^= h >>> 16
  return deck[(h >>> 0) % deck.length]
}

// A Hum spent under the day's effects
export function spendWith(b: Body, e: Pick<Effect, 'chill'>, r: Rules): Body {
  const after = spendHum(b, r)
  if (after === b || e.chill === 1) return after
  return { ...after, chill: Math.min(100, b.chill + (after.chill - b.chill) * e.chill) }
}

// A dish eaten under the day's effects
export function cookWith(b: Body, d: Dish, e: Pick<Effect, 'cook'>): Body {
  return cook(b, { chill: (d.chill ?? 0) * e.cook, hunger: (d.hunger ?? 0) * e.cook })
}

// The body while something held aches: the Chill does not fade below it
export function aching(b: Body, ache: number): Body {
  return b.chill < ache ? { ...b, chill: ache } : b
}

// The card drawn by a hearth, shown over the view until clicked
export function showCard(container: HTMLElement, card: Card, words: Say<'card'>): HTMLDivElement {
  const el = document.createElement('div')
  el.dataset.card = card.id
  el.style.cssText =
    'position:absolute;left:50%;top:50%;transform:translate(-50%,-50%);z-index:4;width:220px;padding:18px 16px;border-radius:10px;cursor:pointer;' +
    'background:linear-gradient(#2a2218,#18130d);border:2px solid #b08a4a;box-shadow:0 6px 30px rgba(0,0,0,0.7);' +
    'font:14px Georgia,serif;color:#efe2c4;text-align:center'
  const title = document.createElement('div')
  title.style.cssText = 'font:600 18px Georgia,serif;color:#e7bf6a;margin:6px 0 12px'
  title.textContent = card.title
  const meaning = document.createElement('div')
  meaning.style.cssText = 'line-height:1.45'
  meaning.textContent = card.meaning
  const foot = document.createElement('div')
  foot.style.cssText = 'margin-top:14px;font:11px system-ui,sans-serif;opacity:0.6'
  foot.textContent = words('foot')
  el.append(title, meaning, foot)
  el.addEventListener('click', () => el.remove())
  container.appendChild(el)
  return el
}
