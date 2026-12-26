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

export type Condition = (s: StoryState) => boolean
type Value = boolean | number | string
type Kind = 'boolean' | 'number' | 'string'
interface Expr {
  kind: Kind
  read: (s: StoryState) => Value
}

const TOKEN = /\s+|\d+(?:\.\d+)?|'[^'"\\]*'|"[^'"\\]*"|[A-Za-z][A-Za-z0-9]*|&&|\|\||[=!<>]=|[<>!+\-*/%().]/y
const FACTS: Readonly<Record<string, Kind>> = { told: 'string', day: 'number', hour: 'number', night: 'number', dark: 'boolean', greater: 'number', lesser: 'number' }

const compiled = new Map<string, Condition>()

// Compiles a condition; throws when it does not read as one
export function condition(src: string): Condition {
  let c = compiled.get(src)
  if (!c) compiled.set(src, (c = compile(src)))
  return c
}

function compile(src: string): Condition {
  const fail = (why: string): never => {
    throw new Error(`${JSON.stringify(src)}: ${why}`)
  }
  const tokens: string[] = []
  TOKEN.lastIndex = 0
  for (let at = 0; at < src.length; at = TOKEN.lastIndex) {
    const t = TOKEN.exec(src)?.[0]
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
    if (t === 'done' || t === 'items') {
      const id = take('.') ? tokens[i++] : undefined
      if (!id || !/^[A-Za-z]/.test(id)) return fail(`${t} needs a name, such as ${t}.${t === 'done' ? 'arrive' : 'sage'}`)
      return t === 'done' ? { kind: 'boolean', read: (s) => Object.hasOwn(s.done, id) && s.done[id] } : { kind: 'number', read: (s) => (Object.hasOwn(s.items, id) ? s.items[id] : 0) }
    }
    if (!Object.hasOwn(FACTS, t)) return fail(`there is nothing called ${t} to read`)
    return { kind: FACTS[t], read: (s) => s[t as keyof StoryState] as Value }
  }

  const e = or()
  if (i < tokens.length) fail(`${tokens[i]} is out of place`)
  if (e.kind !== 'boolean') fail('it must say whether something holds')
  return (s) => e.read(s) === true
}
