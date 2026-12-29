import assert from 'node:assert/strict'
import { test } from 'node:test'
import type { Conversation } from '../../services/Conversation.ts'
import { historyGroups, mergeListed, mergeRounds, prependThreads, withoutGone } from './chatHistory.ts'

const chat = (id: string, lastRoundAt: string, extra: Partial<Conversation> = {}): Conversation => ({ id, created: lastRoundAt, lastRoundAt, ...extra })

test('chats are grouped by when they were last used, at the viewer’s midnight', () => {
  const now = new Date('2026-12-24T18:00:00Z') // noon in Chicago
  const list = [
    chat('6', '2026-12-24T06:30:00Z'), // half past midnight
    chat('5', '2026-12-24T05:30:00Z'), // the evening before
    chat('4', '2026-12-18T12:00:00Z'),
    chat('3', '2026-12-17T12:00:00Z'),
    chat('2', '2026-12-01T12:00:00Z'),
    chat('1', '2026-10-05T12:00:00Z'),
  ]
  const groups = historyGroups(list, { now, zone: 'America/Chicago', locale: 'en-US' }).map((g) => [g.label, g.conversations.map((c) => c.id).join()])
  assert.deepEqual(groups, [
    ['Today', '6'],
    ['Yesterday', '5'],
    ['Previous 7 days', '4,3'],
    ['Previous 30 days', '2'],
    ['October 2026', '1'],
  ])
})

test('a chat the server’s clock puts just after midnight is today’s', () => {
  assert.equal(historyGroups([chat('1', '2026-12-25T00:00:01Z')], { now: new Date('2026-12-24T23:59:59Z'), zone: 'UTC' })[0].label, 'Today')
})

test('an earlier chat already in the scroll is not shown twice', () => {
  const a = { conversation: chat('1', '2026-12-01T00:00:00Z') }
  const b = { conversation: chat('2', '2026-12-02T00:00:00Z') }
  const fresh = {}
  assert.deepEqual(prependThreads([a, b], [b, fresh]), [a, b, fresh])
})

test('a changed name reaches the scroll and leaves the mode chosen here', () => {
  const mine = { key: 'new-1', conversation: chat('1', '2026-12-01T00:00:00Z', { title: 'Old', mode: 'writer' }) }
  const other = { key: 'new-2' }
  const [first, second] = mergeListed([mine, other], [chat('1', '2026-12-02T00:00:00Z', { title: 'New', mode: 'personal' })])
  assert.equal(first.conversation?.title, 'New')
  assert.equal(first.conversation?.mode, 'writer')
  assert.equal(first.key, 'new-1')
  assert.equal(second, other)
})

test('a deleted chat leaves the scroll, and the last one leaves an empty chat', () => {
  const a = { conversation: chat('1', '2026-12-01T00:00:00Z') }
  const b = { conversation: chat('2', '2026-12-02T00:00:00Z') }
  const fresh = {}
  const empty = {}
  const list = [a.conversation, b.conversation]
  assert.deepEqual(withoutGone([a, b, fresh], ['1'], [], () => empty), [b, fresh])
  assert.equal(withoutGone([a, b], ['1'], [], () => empty).at(-1), b)
  assert.equal(withoutGone([a, b], ['2'], [], () => empty).at(-1), empty)
  assert.deepEqual(withoutGone([a, b], ['1', '2'], list, () => empty), [a, b])
  assert.deepEqual(withoutGone([a, b], ['1'], [a.conversation], () => empty), [a, b], 'one not asked for stays')
})

test('rounds added in another tab arrive, and what this one knows of its own stays', () => {
  const mine = [{ id: '1', status: 200, followed: true }, { id: 'local-1', status: 200 }, { id: '2', status: 0, reply: '' }]
  const stored = [{ id: '1', status: 200 }, { id: '2', status: 200, reply: 'Done' }, { id: '3', status: 0 }]
  assert.deepEqual(mergeRounds<{ id: string; status: number }>(mine, stored), [mine[0], mine[1], stored[1], stored[2]])
})
