import { test } from 'node:test'
import assert from 'node:assert/strict'
import { commandLink, linkAddress, readFavorites, targetOf, type Favorite, viewLink } from './favorites.ts'

const chat: Favorite = { link: 'command:open-chat', title: 'Chat' }
const design: Favorite = { link: 'workbench:nexusChannel/c1', title: 'design', icon: 'tag' }
const space: Favorite = { link: viewLink('spaces', 'a/b c'), title: 'Studio' }

test('a link names a command, a view with its place, or a subject', () => {
  assert.deepEqual(targetOf(commandLink('open-app-mail')), { kind: 'command', id: 'open-app-mail' })
  assert.deepEqual(targetOf(viewLink('context')), { kind: 'view', id: 'context' })
  assert.deepEqual(targetOf(space.link), { kind: 'view', id: 'spaces', at: 'a/b c' })
  assert.deepEqual(targetOf(design.link), { kind: 'subject', href: design.link })
  for (const bad of ['', 'command:', 'view:', 'view:/x', 'view:x/', 'view:x/%', 'https://example.com', 'javascript:alert(1)']) assert.equal(targetOf(bad), undefined, bad)
})

test('what is stored is read without malformed or repeated items', () => {
  assert.deepEqual(readFavorites(undefined), [])
  assert.deepEqual(readFavorites('x'), [])
  assert.deepEqual(readFavorites([chat, null, { link: 3 }, { link: 'https://x', title: 'x' }, { ...chat, title: 'Again' }, design]), [chat, design])
})

test('the address of a favorite, to send to somebody', () => {
  assert.equal(linkAddress({ link: 'workbench:nexusChannel/a?tenant=2' }, 'https://x.example'), 'https://x.example/workbench?open=workbench%3AnexusChannel%2Fa%3Ftenant%3D2')
  assert.equal(linkAddress({ link: 'command:open-chat' }, 'https://x.example'), undefined)
  assert.equal(linkAddress({ link: 'view:context' }, 'https://x.example'), undefined)
})
