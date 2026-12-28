import assert from 'node:assert/strict'
import { test } from 'node:test'
import type { UiNode } from '../types.ts'
import { placesAt } from './places.ts'

const tree: UiNode = {
  type: 'mui.stack', key: 'root', src: 'appFrame@2:root page:/mine',
  children: [
    { type: 'mui.heading', key: 'title', src: 'appFrame@2:root/title' },
    {
      type: 'mui.stack', key: 'page_mine', src: 'board@3:root page:/mine',
      children: [{ type: 'mui.kanban', key: 'kb', src: 'board@3:root/kb', slots: { cards: [{ type: 'mui.card', key: 'kb_a', src: 'card@1:root board@3:root/kb/card', children: [{ type: 'mui.chip', key: 'due', src: 'card@1:root/due' }] }] } }],
    },
  ],
}

test('a thing is followed outwards, through children and slots', () => {
  assert.deepEqual(placesAt(tree, ['page_mine', 'kb', 'kb_a', 'due']), [
    'card@1:root/due', 'card@1:root', 'board@3:root/kb/card', 'board@3:root/kb', 'board@3:root', 'page:/mine', 'appFrame@2:root',
  ])
  assert.deepEqual(placesAt(tree, ['title']), ['appFrame@2:root/title', 'appFrame@2:root', 'page:/mine'])
})

test('a path the tree no longer has gives what is left of it', () => {
  assert.deepEqual(placesAt(tree, ['page_mine', 'gone', 'x']), ['board@3:root', 'page:/mine', 'appFrame@2:root'])
  assert.deepEqual(placesAt({ type: 'mui.box', key: 'root' }, []), [])
})
