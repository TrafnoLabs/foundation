import assert from 'node:assert/strict'
import { readFileSync } from 'node:fs'
import { test } from 'node:test'
import { condition, goal, type StoryState, type WorldState } from './Condition.ts'

const NOTHING: StoryState = { done: {}, items: {}, told: '', day: 0, hour: 0, night: 0, dark: false, greater: 0, lesser: 0 }

interface Case {
  when: string
  holds: string[] | null
}
const EMPTY: WorldState = { walked: false, flown: false, laid: {}, built: {}, handedIn: {}, pack: {}, hold: {}, food: 0 }
const shared = JSON.parse(readFileSync(new URL('../../../../backend/features/game/story/testdata/conditions.json', import.meta.url), 'utf8')) as {
  states: Record<string, Partial<StoryState>>
  cases: Case[]
  worlds: Record<string, Partial<WorldState>>
  goals: Case[]
}

function agree<S>(cases: Case[], states: Record<string, Partial<S>>, nothing: S, compile: (src: string) => (s: S) => boolean): void {
  for (const c of cases) {
    if (!c.holds) {
      assert.throws(() => compile(c.when), Error, c.when)
      continue
    }
    for (const [name, s] of Object.entries(states)) assert.equal(compile(c.when)({ ...nothing, ...s }), c.holds.includes(name), `${c.when} of ${name}`)
  }
}

test('a condition holds, and is refused, as the server has it', () => agree(shared.cases, shared.states, NOTHING, condition))
test("so does a world's goal", () => agree(shared.goals, shared.worlds, EMPTY, goal))
