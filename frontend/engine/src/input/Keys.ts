import type { Input } from './Input.ts'

// Which key does what, as data. What a player can do is an *action*; a
// *context* is a group of actions that are had together, such as those of
// walking about or of a fight, and the view says which contexts hold now. A
// key goes to the highest context that has it. Every action has the keys it
// comes with, and a player may give it others. Nothing else in the view reads
// a key by its name, so a changed key is changed everywhere, in the texts too:
// {key.herbal} in one is the key that opens the herbal.

export type ContextId = 'camera' | 'play' | 'eyes' | 'fight'

export interface KeyAction {
  title: string
  in: ContextId
  keys: readonly string[] // at most two: a KeyboardEvent's code, or Mouse1 to Mouse4
  held?: boolean // goes on for as long as it is down, else done once a press
}

export const CONTEXTS: Readonly<Record<ContextId, { title: string; order: number }>> = {
  play: { title: 'Playing', order: 1 },
  eyes: { title: "Seeing through the player's eyes", order: 2 },
  fight: { title: 'Fighting', order: 3 },
  camera: { title: 'The view from above', order: 0 },
}

// The server knows these names too (backend/features/game/story/keys.json,
// held to this by Keys.test.ts), to check {key.…} in a game's texts.
export const ACTIONS = {
  panForward: { title: 'Move the view forward', in: 'camera', keys: ['KeyW', 'ArrowUp'], held: true },
  panBack: { title: 'Move the view back', in: 'camera', keys: ['KeyS', 'ArrowDown'], held: true },
  panLeft: { title: 'Move the view left', in: 'camera', keys: ['KeyA', 'ArrowLeft'], held: true },
  panRight: { title: 'Move the view right', in: 'camera', keys: ['KeyD', 'ArrowRight'], held: true },
  panFast: { title: 'Move the view faster', in: 'camera', keys: ['ShiftLeft'], held: true },
  turnLeft: { title: 'Turn the view left', in: 'camera', keys: ['KeyQ'], held: true },
  turnRight: { title: 'Turn the view right', in: 'camera', keys: ['KeyE'], held: true },
  forward: { title: 'Walk forward', in: 'play', keys: ['KeyW', 'ArrowUp'], held: true },
  back: { title: 'Walk back', in: 'play', keys: ['KeyS', 'ArrowDown'], held: true },
  left: { title: 'Walk left', in: 'play', keys: ['KeyA', 'ArrowLeft'], held: true },
  right: { title: 'Walk right', in: 'play', keys: ['KeyD', 'ArrowRight'], held: true },
  view: { title: 'First person, or the view from above', in: 'play', keys: ['KeyV'] },
  rest: { title: 'Rest or sleep', in: 'play', keys: ['KeyR'] },
  herbal: { title: 'The herbal', in: 'play', keys: ['KeyK'] },
  stillness: { title: 'Stillness', in: 'play', keys: ['KeyB'] },
  cook: { title: 'Cook', in: 'play', keys: ['KeyC'] },
  almanac: { title: 'The almanac', in: 'play', keys: ['KeyM'] },
  notes: { title: 'Notes', in: 'play', keys: ['KeyN'] },
  people: { title: 'People and places', in: 'play', keys: ['KeyI'] },
  map: { title: 'The map', in: 'play', keys: ['KeyL'] },
  steps: { title: 'Show or hide the steps', in: 'play', keys: ['KeyJ'] },
  focus: { title: 'Focus the senses', in: 'play', keys: ['KeyF'], held: true },
  keys: { title: 'Change the keys', in: 'play', keys: ['KeyO'] },
  act: { title: 'Talk, go in or attack what is looked at', in: 'eyes', keys: ['Space'] },
  lookLeft: { title: 'Look left', in: 'eyes', keys: ['ArrowLeft', 'KeyQ'], held: true },
  lookRight: { title: 'Look right', in: 'eyes', keys: ['ArrowRight', 'KeyE'], held: true },
  strike: { title: 'Strike', in: 'fight', keys: ['Digit1'] },
  pivot: { title: 'Pivot', in: 'fight', keys: ['Digit2'] },
  guard: { title: 'Guard', in: 'fight', keys: ['Digit3'] },
} as const satisfies Record<string, KeyAction>

export type ActionId = keyof typeof ACTIONS
export const actionIds = Object.keys(ACTIONS) as ActionId[]
const actionOf = (id: ActionId): KeyAction => ACTIONS[id]

// A player's own keys, by action; an action that is left out has those it comes with
export type OwnKeys = Partial<Record<ActionId, readonly string[]>>

export const MOST_KEYS = 2

// What no action may have: Escape always stops, the mouse's first button
// always clicks and its second turns the view, and the rest are the browser's
// or the system's
export function takes(code: string): boolean {
  return /^(Key[A-Z]|Digit\d|Numpad\w+|Arrow\w+|Shift(Left|Right)|Space|Tab|Enter|Delete|Insert|Home|End|PageUp|PageDown|CapsLock|Minus|Equal|Bracket(Left|Right)|Backslash|Semicolon|Quote|Backquote|Comma|Period|Slash|Intl\w+|F([2-46-9]|10)|Mouse[1345])$/.test(code)
}

// The code of a key that was pressed, also of one that says only its name
export function codeOf(e: Pick<KeyboardEvent, 'code' | 'key'>): string {
  if (e.code) return e.code
  if (/^[a-z]$/i.test(e.key)) return `Key${e.key.toUpperCase()}`
  if (/^\d$/.test(e.key)) return `Digit${e.key}`
  return e.key === ' ' ? 'Space' : e.key
}

const NAMES: Readonly<Record<string, string>> = {
  ArrowUp: '↑', ArrowDown: '↓', ArrowLeft: '←', ArrowRight: '→', ShiftLeft: 'Shift', ShiftRight: 'Right Shift', PageUp: 'Page Up', PageDown: 'Page Down',
  CapsLock: 'Caps Lock', Minus: '-', Equal: '=', BracketLeft: '[', BracketRight: ']', Backslash: '\\', Semicolon: ';', Quote: "'", Backquote: '`', Comma: ',', Period: '.', Slash: '/',
  Mouse1: 'Middle button', Mouse3: 'Mouse 4', Mouse4: 'Mouse 5', Mouse5: 'Mouse 6',
}

// What stands on each key of this keyboard, where the browser tells: the key
// that is Q on one is A on another
let printed: ReadonlyMap<string, string> | undefined

export async function readKeyboard(): Promise<void> {
  const k = (navigator as { keyboard?: { getLayoutMap?: () => Promise<ReadonlyMap<string, string>> } }).keyboard
  printed = await k?.getLayoutMap?.().catch(() => undefined)
}

export function keyName(code: string): string {
  const on = printed?.get(code)
  if (on && on.trim()) return on.length === 1 ? on.toUpperCase() : on
  return NAMES[code] ?? code.replace(/^(Key|Digit)/, '').replace(/^Numpad/, 'Num ')
}

const KEY = /\{key\.([a-zA-Z]+)\}/g

export class Keys {
  private own: OwnKeys = {}
  private byKey = new Map<string, ActionId[]>()
  private readonly holds = new Set<ContextId>()
  onChange: ((own: OwnKeys) => void) | null = null

  constructor(own: OwnKeys = {}, holds: readonly ContextId[] = ['camera']) {
    this.setOwn(own)
    this.use(...holds)
  }

  // The contexts that hold now
  use(...contexts: readonly ContextId[]): void {
    this.holds.clear()
    for (const c of contexts) this.holds.add(c)
  }

  // The player's own keys, as they were kept; what is not a key or no longer
  // an action is passed over
  setOwn(own: OwnKeys): void {
    this.own = {}
    for (const id of actionIds) {
      const keys = own[id]
      if (Array.isArray(keys)) this.own[id] = keys.filter((k) => typeof k === 'string' && takes(k)).slice(0, MOST_KEYS)
    }
    this.sort()
  }

  get mine(): OwnKeys {
    return this.own
  }

  private sort(): void {
    this.byKey = new Map()
    for (const id of actionIds) for (const k of this.of(id)) this.byKey.set(k, [...(this.byKey.get(k) ?? []), id])
  }

  of(id: ActionId): readonly string[] {
    return this.own[id] ?? actionOf(id).keys
  }

  // What a key does now: what the highest context that has it says
  action(code: string): ActionId | null {
    let best: ActionId | null = null
    for (const id of this.byKey.get(code) ?? []) {
      const c = actionOf(id).in
      if (this.holds.has(c) && (!best || CONTEXTS[c].order > CONTEXTS[actionOf(best).in].order)) best = id
    }
    return best
  }

  isDown(input: Pick<Input, 'isDown' | 'isButtonDown'>, id: ActionId): boolean {
    return this.of(id).some((k) => (k.startsWith('Mouse') ? input.isButtonDown(Number(k.slice(5))) : input.isDown(k)) && this.action(k) === id)
  }

  // Two actions that are each other's opposite, as -1 to 1
  axis(input: Pick<Input, 'isDown' | 'isButtonDown'>, less: ActionId, more: ActionId): number {
    return Number(this.isDown(input, more)) - Number(this.isDown(input, less))
  }

  // Who has a key where another action would have it
  holder(code: string, but: ActionId): ActionId | null {
    return (this.byKey.get(code) ?? []).find((id) => id !== but && actionOf(id).in === actionOf(but).in) ?? null
  }

  // Gives an action a key at a place, 0 or 1, and takes it from whoever had
  // it in the same context: returns that one. Null takes the key away.
  give(id: ActionId, place: number, code: string | null): ActionId | null {
    if (code !== null && !takes(code)) return null
    const from = code === null ? null : this.holder(code, id)
    if (from) this.own[from] = this.of(from).filter((k) => k !== code)
    const keys: (string | null)[] = [...this.of(id)].filter((k) => k !== code || code === null)
    keys[Math.min(place, keys.length)] = code
    this.own[id] = keys.filter((k): k is string => !!k).slice(0, MOST_KEYS)
    this.changed()
    return from
  }

  // An action, or all of them, as they came; whoever has been given one of
  // its keys meanwhile loses it
  reset(id?: ActionId): void {
    if (id) {
      delete this.own[id]
      for (const k of this.of(id)) {
        const other = this.holder(k, id)
        if (other) this.own[other] = this.of(other).filter((x) => x !== k)
      }
    } else this.own = {}
    this.changed()
  }

  private changed(): void {
    for (const id of actionIds) {
      const own = this.own[id]
      if (own && JSON.stringify(own) === JSON.stringify(actionOf(id).keys)) delete this.own[id]
    }
    this.sort()
    this.onChange?.(this.own)
  }

  // The name of the key that does it, for a text
  name(id: ActionId): string {
    const k = this.of(id)[0]
    return k ? keyName(k) : '(no key)'
  }

  // A text with its {key.…} filled in
  say(text: string): string {
    return text.replace(KEY, (whole, id: string) => (Object.hasOwn(ACTIONS, id) ? this.name(id as ActionId) : whole))
  }

  // The same of everything a game says
  sayAll<T>(pack: T): T {
    return JSON.stringify(pack).includes('{key.') ? (this.each(pack) as T) : pack
  }

  private each(v: unknown): unknown {
    if (typeof v === 'string') return this.say(v)
    if (Array.isArray(v)) return v.map((x) => this.each(x))
    if (v && typeof v === 'object') return Object.fromEntries(Object.entries(v).map(([k, x]) => [k, this.each(x)]))
    return v
  }
}
