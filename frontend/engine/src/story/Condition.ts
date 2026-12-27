// Conditions: when a step is ready, when a person says something else. The
// small language the server checks when it loads a game's package
// (backend/features/game/story/Condition.go, which describes it): it reads
// the state of play and compares it, and can do nothing else.
// testdata/conditions.json there is what both agree on.

export interface StoryState {
  done: Readonly<Record<string, boolean>>
  items: Readonly<Record<string, number>>
  told: string
  day: number
  hour: number
  night: number // the calendar night the moons follow
  dark: boolean
  greater: number // how much of each moon is lit, 0 to 1
  lesser: number
}

// What a goal of a world reads (GoalFacts in the server's Condition.go)
export interface WorldState {
  walked: boolean
  flown: boolean
  laid: Readonly<Record<string, boolean>>
  built: Readonly<Record<string, boolean>>
  handedIn: Readonly<Record<string, boolean>>
  pack: Readonly<Record<string, number>>
  hold: Readonly<Record<string, number>>
  food: number
}

export type Condition = (s: StoryState) => boolean
export type Goal = (s: WorldState) => boolean
type State = Readonly<Record<string, unknown>>
type Value = boolean | number | string
type Kind = 'boolean' | 'number' | 'string'
interface Expr {
  kind: Kind
  read: (s: State) => Value
}

// What a condition may read: facts by name, and things held by an id
interface Facts {
  facts: Readonly<Record<string, Kind>>
  of: Readonly<Record<string, 'boolean' | 'number'>>
  such: string
  quoted?: boolean // an id may be ['with-a-dash'] as well as .plain
}

const TOKEN = /\s+|\d+(?:\.\d+)?|'[^'"\\]*'|"[^'"\\]*"|[A-Za-z][A-Za-z0-9]*|&&|\|\||[=!<>]=|[<>!+\-*/%().]/y
const QUOTED = new RegExp(`${TOKEN.source}|[[\\]]`, 'y')
const STORY: Facts = {
  facts: { told: 'string', day: 'number', hour: 'number', night: 'number', dark: 'boolean', greater: 'number', lesser: 'number' },
  of: { done: 'boolean', items: 'number' },
  such: 'done.arrive or items.sage',
}
const WORLD: Facts = {
  facts: { walked: 'boolean', flown: 'boolean', food: 'number' },
  of: { laid: 'boolean', built: 'boolean', handedIn: 'boolean', pack: 'number', hold: 'number' },
  such: "built.hut or handedIn['first-job']",
  quoted: true,
}

// Compiles a condition; throws when it does not read as one
export const condition = compiler<StoryState>(STORY)
// The same of a world's goal
export const goal = compiler<WorldState>(WORLD)

function compiler<S extends object>(facts: Facts): (src: string) => (s: S) => boolean {
  const compiled = new Map<string, (s: S) => boolean>()
  return (src) => {
    let c = compiled.get(src)
    if (!c) {
      const holds = compile(src, facts)
      compiled.set(src, (c = (s) => holds(s as unknown as State)))
    }
    return c
  }
}

function compile(src: string, { facts, of, such, quoted }: Facts): (s: State) => boolean {
  const fail = (why: string): never => {
    throw new Error(`${JSON.stringify(src)}: ${why}`)
  }
  const tokens: string[] = []
  const token = quoted ? QUOTED : TOKEN
  token.lastIndex = 0
  for (let at = 0; at < src.length; at = token.lastIndex) {
    const t = token.exec(src)?.[0]
    if (!t) return fail(`${src[at]} has no place in a condition`)
    if (t.trim()) tokens.push(t)
  }
  let i = 0
  const take = (...any: string[]) => (any.includes(tokens[i]) ? tokens[i++] : undefined)
  const both = (a: Expr, b: Expr, kind: Kind, op: string) => (a.kind === kind && b.kind === kind ? undefined : fail(`${op} cannot join these`))

  const or = (): Expr => {
    let a = and()
    while (take('||')) {
      const [l, r] = [a, and()]
      both(l, r, 'boolean', '||')
      a = { kind: 'boolean', read: (s) => l.read(s) || r.read(s) }
    }
    return a
  }
  const and = (): Expr => {
    let a = compare()
    while (take('&&')) {
      const [l, r] = [a, compare()]
      both(l, r, 'boolean', '&&')
      a = { kind: 'boolean', read: (s) => l.read(s) && r.read(s) }
    }
    return a
  }
  const compare = (): Expr => {
    const l = sum()
    const op = take('==', '!=', '<', '<=', '>', '>=')
    if (!op) return l
    const r = sum()
    if (op === '==' || op === '!=') {
      if (l.kind !== r.kind) fail(`${op} compares two different kinds of thing`)
      return { kind: 'boolean', read: (s) => (l.read(s) === r.read(s)) === (op === '==') }
    }
    both(l, r, 'number', op)
    return {
      kind: 'boolean',
      read: (s) => {
        const [a, b] = [l.read(s), r.read(s)]
        return op === '<' ? a < b : op === '<=' ? a <= b : op === '>' ? a > b : a >= b
      },
    }
  }
  const sum = (): Expr => {
    let a = product()
    for (let op = take('+', '-'); op; op = take('+', '-')) a = arithmetic(op, a, product())
    return a
  }
  const product = (): Expr => {
    let a = single()
    for (let op = take('*', '/', '%'); op; op = take('*', '/', '%')) a = arithmetic(op, a, single())
    return a
  }
  const arithmetic = (op: string, l: Expr, r: Expr): Expr => {
    both(l, r, 'number', op)
    return {
      kind: 'number',
      read: (s) => {
        const [a, b] = [l.read(s) as number, r.read(s) as number]
        return op === '+' ? a + b : op === '-' ? a - b : op === '*' ? a * b : op === '/' ? a / b : a % b
      },
    }
  }
  const single = (): Expr => {
    const t = tokens[i++]
    if (t === undefined) return fail('it ends too soon')
    if (t === '!' || t === '-') {
      const e = single()
      if (e.kind !== (t === '!' ? 'boolean' : 'number')) fail(`${t} cannot be put before this`)
      return { kind: e.kind, read: (s) => (t === '!' ? !e.read(s) : -(e.read(s) as number)) }
    }
    if (t === '(') {
      const e = or()
      if (!take(')')) fail('a ( is not closed')
      return e
    }
    if (/^\d/.test(t)) return { kind: 'number', read: () => Number(t) }
    if (/^['"]/.test(t)) return { kind: 'string', read: () => t.slice(1, -1) }
    if (t === 'true' || t === 'false') return { kind: 'boolean', read: () => t === 'true' }
    if (Object.hasOwn(of, t)) {
      let id = take('.') ? tokens[i++] : undefined
      if (id && !/^[A-Za-z]/.test(id)) id = undefined
      if (!id && quoted && take('[')) {
        id = /^['"]/.test(tokens[i] ?? '') ? tokens[i++].slice(1, -1) : undefined
        if (!take(']')) id = undefined
      }
      if (!id) return fail(`${t} needs a name, such as ${such}`)
      const name = id
      const kind = of[t]
      return {
        kind,
        read: (s) => {
          const held = s[t] as Readonly<Record<string, Value>>
          return Object.hasOwn(held, name) ? held[name] : kind === 'number' ? 0 : false
        },
      }
    }
    if (!Object.hasOwn(facts, t)) return fail(`there is nothing called ${t} to read`)
    return { kind: facts[t], read: (s) => s[t] as Value }
  }

  const e = or()
  if (i < tokens.length) fail(`${tokens[i]} is out of place`)
  if (e.kind !== 'boolean') fail('it must say whether something holds')
  return (s) => e.read(s) === true
}
