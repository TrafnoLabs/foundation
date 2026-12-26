import assert from 'node:assert/strict'
import { readFileSync } from 'node:fs'
import { test } from 'node:test'
import { condition, type StoryState } from './Condition.ts'

const NOTHING: StoryState = { done: {}, items: {}, told: '', day: 0, hour: 0, night: 0, dark: false, greater: 0, lesser: 0 }

test('a condition holds, and is refused, as the server has it', () => {
  const shared = JSON.parse(readFileSync(new URL('../../../../backend/features/game/story/testdata/conditions.json', import.meta.url), 'utf8')) as { states: Record<string, Partial<StoryState>>; cases: { when: string; holds: string[] | null }[] }
  for (const c of shared.cases) {
    if (!c.holds) {
      assert.throws(() => condition(c.when), Error, c.when)
      continue
    }
    for (const [name, s] of Object.entries(shared.states)) assert.equal(condition(c.when)({ ...NOTHING, ...s }), c.holds.includes(name), `${c.when} of ${name}`)
  }
})
