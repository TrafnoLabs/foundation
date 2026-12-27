import { fill } from './Package.ts'
import { WORLD_WORDS } from './WorldWords.ts'

// The engine's own words, by scene and name (WorldWords.ts has those of a
// world). It says them when a game has none of its own: a scene of texts with
// the same id, any of whose names it may leave out. The server checks a
// game's words against the same list (backend/features/game/story/words.json,
// held to this one by Words.test.ts), so change both. {names} are filled in.
export const WORDS = {
  opening: {
    start: 'The story begins.',
    over: 'The story is over.',
  },
  light: {
    dawn: 'Dawn.',
    dusk: 'Dusk.',
    clock: 'Day {day} · {time}',
    clockNight: 'Day {day} · {time} · night',
  },
  card: {
    foot: 'The day\'s card. Click to put it away.',
    today: '{card}: {effect}',
  },
  body: {
    hum: 'Pool',
    chill: 'Cold',
    hunger: 'Hunger',
    chilled: 'Your hands are cold: something hot would help',
    ravenous: 'Ravenous',
    hungry: 'Hungry',
  },
  stillness: {
    begins: 'Breathe in for {in}, out for {out}.',
    breaks: 'The stillness breaks.',
    full: 'The pool is full: {hum} tonight.',
    fighting: 'Not in a fight',
    far: 'Stillness needs a quiet place: stand by a hearth',
    already: 'The pool is already full',
    in: 'In… {seconds}',
    out: 'Out… {seconds}',
  },
  cooking: {
    title: 'At the hearth',
    needs: '({herb}: {held})',
    far: 'Stand by a hearth to cook',
    close: 'Press C or click outside a dish to close.',
  },
  herbal: {
    title: 'What was gathered',
    held: '{herb} ({held})',
    missing: '{herb} (not found yet)',
    unknown: '…',
    close: 'Click or press K to close.',
  },
  sleep: {
    restFar: 'Stand by the hearth to rest',
    far: 'Stand by a hearth to sleep',
    early: 'Too early to sleep: night falls at {hour}:00',
    morning: 'Day {day}; the day\'s card: {card}.',
    plain: 'You sleep by the hearth. {morning}',
    healed: 'You sleep warm by the hearth, and wake whole. {morning}',
    wounded: 'You sleep by the hearth, and still ache. {morning}',
    warded: 'A quiet night behind the ward. {morning}',
    wardedHealed: 'A quiet night behind the ward, and you wake whole. {morning}',
  },
  dream: {
    on: 'Click to go on',
    wake: 'Click to wake',
  },
  reading: {
    title: 'A reading for {who}',
    foot: 'Click each card to turn it, left to right.',
  },
  notes: {
    empty: 'Nothing to write down yet.',
    title: 'My notes',
    about: 'Click two notes that belong together. N closes.',
    person: 'People',
    place: 'Places',
    evidence: 'Evidence',
    apart: 'These do not fit together.',
    so: 'So: {text}',
  },
  almanac: {
    title: 'The moon almanac',
    about: '{clock}. The greater moon runs {greater} nights, the lesser {lesser}.',
    bothFull: 'Both moons full',
    bothDark: 'Both moons dark',
    greaterDark: 'The greater moon is dark',
    greaterWaning: 'The greater moon wanes',
    greaterWaxing: 'The greater moon waxes',
    lesserDark: 'The lesser moon is dark',
    lesserFull: 'The lesser moon is full',
    tonight: 'Tonight',
    tomorrow: 'Tomorrow',
    later: 'In {nights} nights',
    foot: '◆ what the pool holds that night',
    close: 'press M to close',
  },
  fight: {
    one: 'A foe.',
    many: '{foes} foes.',
    it: 'It',
    wide: 'Your swing goes wide.',
    hacked: 'hacked',
    futile: 'You cut {foe} half through. It keeps coming.',
    heart: 'Through the heart. {foe} falls.',
    neck: 'Beheaded. {foe} falls.',
    won: 'Quiet again.',
    read: 'You read the lunge and turn it. An opening.',
    guarded: 'Your guard takes most of it (-{damage}).',
    dodged: 'You pivot clear of the claws.',
    clawed: 'Claws rake you (-{damage}).',
    cadence: 'Strike, Pivot, Guard. Your next strike is aimed.',
    spent: 'Strike, Pivot, Guard: it takes one from the pool. Your next strike is aimed; your hands go cold.',
    fallen: 'You go down. Press Stop to try again.',
    overwhelmed: 'You were overwhelmed',
    ally: 'hit',
    parried: 'parried',
    health: 'Health',
    strike: 'Strike',
    pivot: 'Pivot',
    guard: 'Guard',
  },
  defence: {
    watched: '{watcher} keeps the watch in {house}. Listen for the whistle.',
    unwatched: 'Nobody keeps the watch in {house} tonight.',
    heard: '♪ {meaning} ({where})',
    here: 'by the hearth',
    away: 'from the house',
    one: 'One blast: the stone has moved.',
    two: 'Two blasts: something has come through.',
    three: 'Three blasts: the watch is about to die.',
    through: 'The hearthstone heaves. Something comes up out of the dark.',
    settled: 'The hearthstone stirs once, and settles.',
    taken: 'The whistle stops. {watcher} is gone.',
    takenUnwatched: 'The house is lost: nobody kept the watch.',
    lost: 'The house was lost. Press Stop to try the night again.',
    dawn: 'Dawn. The house held.',
    held: 'The house held until dawn',
    clock: 'The watch · {time} to dawn',
    clockDawn: 'The watch · dawn',
    watcher: 'Watcher {health} / {most}',
    noWatcher: 'Nobody on watch in the house',
    barrel: 'a barrel on the hearthstone',
    bare: 'nothing on the hearthstone',
    inside: '{foes} came through',
  },
  hints: {
    talking: 'Pick an answer · 1 to 9 · Esc to end the talk',
    story: 'The story · click to walk, talk or go through a door · J hides the steps',
    rest: 'R to rest by the hearth',
    herbal: 'K: the herbal',
    stillness: 'B: stillness',
    cook: 'C: cook',
    almanac: 'M: the almanac',
    sleep: 'R: sleep',
    notes: 'N: notes',
    focus: 'hold F to focus your senses',
    focusing: 'focusing: your senses sharpen',
    fighting: 'Fighting · click a foe to attack it · 1 Strike · 2 Pivot · 3 Guard · click the ground to back away',
  },
  ...WORLD_WORDS,
} as const satisfies Record<string, Record<string, string>>

export type WordScene = keyof typeof WORDS
export type Vars = Readonly<Record<string, string | number>>

// One scene's words, as whoever shows them asks for them
export type Say<S extends WordScene> = (name: keyof (typeof WORDS)[S] & string, vars?: Vars) => string

// A scene's words: the game's where it has them, else the engine's
export function wordsOf<S extends WordScene>(scene: S, own?: () => Readonly<Record<string, string>> | undefined): Say<S> {
  return (name, vars) => fill(own?.()?.[name] ?? (WORDS[scene] as Readonly<Record<string, string>>)[name], vars)
}
