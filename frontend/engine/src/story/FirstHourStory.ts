import type { Herb } from './Package.ts'

// The story game's first hour (forge 375 S6, from 375-StoryRPGPlay.md ›
// First hour): the Sheaflands farmstead on the night of the first snow, the
// first howl, the raid signature and the drag marks, the first fight at
// the barn, and the road west to Hawk's Rest, where the character rests
// and draws the first card. The steps are played in the area viewport;
// the server keeps which were reached (game.reachStory, game.story), so
// the hour resumes where the player stopped. The steps, their texts and
// the herbs are the story's package's (Package.ts); here is how the hour's
// scenes are worked out and drawn.

// Where the herbs grow in an area: by its trees and copses, one herb at
// each of the first three, a few metres south of the tree, in the order
// they are given. Spot ids are stable for a layout (the piece's id).
export function herbSpots(pieces: Readonly<Record<string, { id: string; piece: string; x: number; z: number }>>, cell: number, herbs: readonly Herb[]): { spot: string; herb: Herb; x: number; z: number }[] {
  const trees = Object.values(pieces)
    .filter((p) => p.piece === 'tree' || p.piece === 'copse')
    .sort((a, b) => a.z - b.z || a.x - b.x)
  return trees.slice(0, herbs.length).map((t, i) => ({ spot: t.id, herb: herbs[i], x: (t.x + 0.5) * cell, z: (t.z + 1) * cell + 1.5 }))
}

// The herbal (S7): the herbs gathered, with what each is for. Pure DOM.
export function showHerbal(container: HTMLElement, items: Readonly<Record<string, number>>, herbs: readonly Herb[]): HTMLDivElement {
  const el = document.createElement('div')
  el.dataset.herbal = ''
  el.style.cssText =
    'position:absolute;left:50%;top:50%;transform:translate(-50%,-50%);z-index:4;width:min(420px,calc(100% - 32px));padding:16px 18px;border-radius:8px;cursor:pointer;' +
    'background:#efe4c9;border:1px solid #8a6d43;box-shadow:0 6px 30px rgba(0,0,0,0.6);font:14px Georgia,serif;color:#3b2c1a'
  const h = document.createElement('div')
  h.style.cssText = 'font:600 17px Georgia,serif;margin-bottom:8px'
  h.textContent = "The herbal of Hawk's Rest"
  el.append(h)
  for (const herb of herbs) {
    const n = items[herb.id] ?? 0
    const row = document.createElement('div')
    row.dataset.herb = herb.id
    row.style.cssText = `margin:6px 0;opacity:${n ? 1 : 0.45}`
    row.innerHTML = ''
    const t = document.createElement('div')
    t.style.cssText = 'font-weight:600'
    t.textContent = `${herb.title}${n ? ` (${n})` : ' (not found yet)'}`
    const d = document.createElement('div')
    d.style.cssText = 'font-style:italic;line-height:1.35'
    d.textContent = n ? herb.note : '…'
    row.append(t, d)
    el.append(row)
  }
  const foot = document.createElement('div')
  foot.style.cssText = 'margin-top:10px;font:11px system-ui,sans-serif;opacity:0.6'
  foot.textContent = 'Click or press K to close.'
  el.append(foot)
  el.addEventListener('click', () => el.remove())
  container.appendChild(el)
  return el
}

// The lesser deck the cottage keeps. Placeholder cards; the
// first draw sets the tone for the next day.
export interface Card {
  id: string
  title: string
  meaning: string
}

export const LESSER_DECK: readonly Card[] = [
  { id: 'hearth', title: 'The Hearth', meaning: 'Warmth kept is warmth given. Tomorrow, food sits better and the Chill lifts sooner.' },
  { id: 'lantern', title: 'The Lantern', meaning: 'A light carried into the dark. Tomorrow, the first thing hidden near you shows itself.' },
  { id: 'hare', title: 'The Hare', meaning: 'Quick feet, quick fear. Tomorrow, you outrun what you cannot fight.' },
  { id: 'frost', title: 'The Frost', meaning: 'A warning: the cold comes in by the door you leave open.' },
  { id: 'wren', title: 'The Wren', meaning: 'Small and loud. Tomorrow, someone you helped speaks for you.' },
]

// The first card drawn, the same for the same seed
export function drawCard(seed: number): Card {
  // a full integer mix, so seeds a day apart draw unrelated cards (S11)
  let h = (seed | 0) ^ 0x9e3779b9
  h = Math.imul(h ^ (h >>> 16), 0x85ebca6b)
  h = Math.imul(h ^ (h >>> 13), 0xc2b2ae35)
  h ^= h >>> 16
  const i = (h >>> 0) % LESSER_DECK.length
  return LESSER_DECK[i]
}

// The marks the raiders left: a ring at the signature and drag marks from
// it to a point (the barn's door), every 1.5 m, wavering a little
export function dragMarks(from: { x: number; z: number }, to: { x: number; z: number }, seed = 1): { x: number; z: number; heading: number }[] {
  const dx = to.x - from.x
  const dz = to.z - from.z
  const len = Math.hypot(dx, dz)
  if (len < 1) return []
  const heading = Math.atan2(dx, dz)
  const out: { x: number; z: number; heading: number }[] = []
  for (let d = 2; d < len - 2; d += 1.5) {
    const t = d / len
    const wobble = Math.sin(d * 0.7 + seed) * 0.35
    out.push({ x: from.x + dx * t + Math.cos(heading) * wobble, z: from.z + dz * t - Math.sin(heading) * wobble, heading })
  }
  return out
}

// A howl in the distance (the first howl in moondark), made with Web Audio
// like the whistle: a low tone rising and falling, through a little noise
let ctx: AudioContext | null = null

export function howl(volume = 0.1): void {
  try {
    ctx ??= new AudioContext()
    if (ctx.state === 'suspended') void ctx.resume()
    const t0 = ctx.currentTime + 0.05
    const osc = ctx.createOscillator()
    const gain = ctx.createGain()
    osc.type = 'sawtooth'
    osc.frequency.setValueAtTime(220, t0)
    osc.frequency.linearRampToValueAtTime(410, t0 + 0.9)
    osc.frequency.linearRampToValueAtTime(380, t0 + 1.8)
    osc.frequency.linearRampToValueAtTime(190, t0 + 2.6)
    const filter = ctx.createBiquadFilter()
    filter.type = 'lowpass'
    filter.frequency.value = 900
    gain.gain.setValueAtTime(0, t0)
    gain.gain.linearRampToValueAtTime(volume, t0 + 0.4)
    gain.gain.setValueAtTime(volume, t0 + 1.9)
    gain.gain.linearRampToValueAtTime(0, t0 + 2.7)
    osc.connect(filter).connect(gain).connect(ctx.destination)
    osc.start(t0)
    osc.stop(t0 + 2.8)
  } catch {
    // no audio here
  }
}

// The card drawn at the cottage's hearth, shown over the view until clicked
export function showCard(container: HTMLElement, card: Card): HTMLDivElement {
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
  foot.textContent = 'The first card. Click to put it away.'
  el.append(title, meaning, foot)
  el.addEventListener('click', () => el.remove())
  container.appendChild(el)
  return el
}
