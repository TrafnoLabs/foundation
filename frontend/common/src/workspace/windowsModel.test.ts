import assert from 'node:assert/strict'
import { test } from 'node:test'
import type { PresentUser } from '../live/usePresence.ts'
import { WorkspaceWindows, type WindowChoice } from './windowsModel.ts'

// A window whose own connection is me, and who its server says is there
function windowOf(me: string[], choices = new Map<string, WindowChoice>()) {
  let seen: (list: PresentUser[]) => void = () => {}
  let failed: (err: Error) => void = () => {}
  const joined: string[] = []
  const windows = new WorkspaceWindows({
    object: (ws) => `ws_1.${ws}`,
    join: (object, s, f) => {
      joined.push(object)
      seen = s
      failed = f
      return () => void joined.splice(joined.indexOf(object), 1)
    },
    isMine: (c) => me.includes(c),
    storedChoice: (ws) => choices.get(ws),
    storeChoice: (ws, choice) => void (choice ? choices.set(ws, choice) : choices.delete(ws)),
  })
  const there = (...connections: string[]) =>
    seen(connections.map((c) => ({ connection: c, userId: '1', name: 'Ada', color: '#000', at: '', actor: c.startsWith('builder') ? 'builder' : undefined })))
  return { windows, there, fail: () => failed(new Error('no')), choices, joined }
}

test('a window alone saves, and is not asked when another comes', () => {
  const w = windowOf(['me'])
  w.windows.enter('a')
  assert.equal(w.windows.get().mode, 'checking')
  w.there('me', 'builder-1')
  assert.equal(w.windows.get().mode, 'saving')
  w.there('me', 'other')
  assert.deepEqual(w.windows.get(), { workspace: 'a', mode: 'saving', others: 1, changedElsewhere: false })
})

test('a second window is asked, and the question goes when the other window does', () => {
  const w = windowOf(['me'])
  w.windows.enter('a')
  w.there('other')
  assert.equal(w.windows.get().mode, 'asking')
  w.there('me', 'other')
  assert.equal(w.windows.get().mode, 'asking')
  w.there('me')
  assert.deepEqual(w.windows.get(), { workspace: 'a', mode: 'saving', others: 0, changedElsewhere: false })
})

test("this window's connection before a reload is not another window", () => {
  const w = windowOf(['me', 'before'])
  w.windows.enter('a')
  w.there('before')
  assert.equal(w.windows.get().mode, 'saving')
})

test('a choice holds beside the other window, and lapses when a window starts alone', () => {
  const choices = new Map<string, WindowChoice>([['a', 'unsaved']])
  const w = windowOf(['me'], choices)
  w.windows.enter('a')
  w.there('me', 'other')
  assert.equal(w.windows.get().mode, 'unsaved')
  // the person's choice stays when the other window goes
  w.there('me')
  assert.equal(w.windows.get().mode, 'unsaved')
  assert.equal(w.windows.get().others, 0)
  const again = windowOf(['me'], choices)
  again.windows.enter('a')
  again.there('me')
  assert.equal(again.windows.get().mode, 'saving')
  assert.equal(choices.has('a'), false)
})

test('choosing ends the question, and a switch leaves the workspace', () => {
  const w = windowOf(['me'])
  w.windows.enter('a')
  w.there('me', 'other')
  w.windows.choose('unsaved')
  assert.equal(w.windows.get().mode, 'unsaved')
  w.windows.noteChangedElsewhere()
  assert.equal(w.windows.get().changedElsewhere, true)
  w.windows.choose('follow')
  assert.deepEqual(w.windows.get(), { workspace: 'a', mode: 'saving', others: 1, changedElsewhere: false })
  w.windows.enter('b')
  assert.deepEqual(w.joined, ['ws_1.b'])
  assert.equal(w.windows.get().mode, 'checking')
})

test('a window that cannot tell who is there saves', () => {
  const w = windowOf(['me'])
  w.windows.enter('a')
  w.fail()
  assert.equal(w.windows.get().mode, 'saving')
})
