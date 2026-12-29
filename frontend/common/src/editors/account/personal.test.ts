import { test } from 'node:test'
import assert from 'node:assert/strict'
import { asked, closing, length, listed, mayTurn, room, whom, whyStay } from './personal.ts'
import type { PersonalQuestion, Question, Side } from '../../services/Tenants.ts'

const side = (more: Partial<Side> = {}): Side => ({ id: '10', name: 'Books', owner: true, people: [], questions: [], helps: [], problems: [], ...more })
const waits = (kind: PersonalQuestion['kind'], state: PersonalQuestion['state']): PersonalQuestion => ({ id: '1', kind, name: 'ben', state, expires: '' })
const people = ['Ana', 'Ben'].map((name, i) => ({ userId: `${i}`, name }))

test('names are listed as people say them', () => {
  assert.deepEqual([[], ['Ana'], ['Ana', 'Ben'], ['Ana', 'Ben', 'Cal']].map(listed), ['', 'Ana', 'Ana and Ben', 'Ana, Ben and Cal'])
})

test('each question says what a yes does', () => {
  const q = (kind: Question['kind']): Question => ({ id: '1', kind, tenantId: '10', tenant: 'Books', from: 'Ana', people: ['Ana', 'Ben'], expires: '' })
  assert.match(asked(q('turn'), 3).text, /at most 3 people/)
  assert.match(asked(q('join'), 3).text, /^Ana and Ben are in it\./)
  assert.match(asked(q('own'), 3).title, /take over Books/)
  const help = asked({ ...q('help'), helper: 'Claude', hours: 72, note: 'The board is empty' }, 3)
  assert.match(help.title, /^Ana asks to let Claude help in Books$/)
  assert.match(help.text, /“The board is empty”.*For 3 days, Claude would see.*no records, documents or chats/)
  assert.match(asked({ ...q('help'), helper: 'Ana', hours: 24 }, 3).title, /let them help/)
  assert.deepEqual([1, 5, 24, 30, 72].map(length), ['1 hour', '5 hours', '1 day', '30 hours', '3 days'])
  assert.equal(new Set((['turn', 'join', 'own'] as const).map((k) => asked(q(k), 3).yes)).size, 3)
})

test('a tenant is offered to its Owner alone, who has none', () => {
  assert.equal(mayTurn(side()), true)
  assert.equal(mayTurn(side({ problems: [{ code: 'too_many', text: '' }] })), true, 'pressing it says why not')
  for (const no of [{ owner: false }, { personal: true }, { problems: [{ code: 'has_one', text: '' }] }, { problems: [{ code: 'reserved', text: '' }] }]) assert.equal(mayTurn(side(no)), false)
})

test('those asked in take a place while they wait', () => {
  assert.equal(room(side({ people }), 3), 1)
  assert.equal(room(side({ people, questions: [waits('join', 'waiting')] }), 3), 0)
  assert.equal(room(side({ people, closesAt: '2027-01-12T00:00:00Z' }), 3), 0, 'nobody comes into one that closes')
  assert.equal(room(side({ people, questions: [waits('join', 'no'), waits('own', 'waiting')] }), 3), 1)
})

test('an address is mailed, a username is asked', () => {
  assert.deepEqual(whom('ana.b'), { username: 'ana.b' })
  assert.deepEqual(whom('ana@home.example'), { email: 'ana@home.example' })
})

test('nobody leaves the tenant they stand in', () => {
  assert.equal(whyStay(side(), '1'), undefined)
  assert.match(whyStay(side(), '10') ?? '', /Switch/)
  assert.equal(whyStay(side({ cannotLeave: 'It is your own' }), '10'), 'It is your own')
})

test('closing names whom it tells', () => {
  assert.match(closing(side(), []).text, /^It closes at once\..*60 days/)
  const one = closing(side(), ['Ben'])
  assert.equal(one.action, 'Close it and tell Ben')
  assert.match(one.text, /^Ben is in it too and is told now\./)
  assert.match(closing(side(), ['Ben', 'Cal']).text, /^Ben and Cal are in it too.*each of them gets a copy/)
})
