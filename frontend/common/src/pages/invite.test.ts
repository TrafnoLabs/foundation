import { test } from 'node:test'
import assert from 'node:assert/strict'
import { nameFrom } from './invite.ts'

test('a username is made of an address, as the server takes them', () => {
  assert.deepEqual(['Ana.Lima@home.example', 'ana+axiom@x.example', '_a_@x.example', 'jo@x.example', '', undefined].map(nameFrom), ['ana.lima', 'ana-axiom', '', '', '', ''])
})
