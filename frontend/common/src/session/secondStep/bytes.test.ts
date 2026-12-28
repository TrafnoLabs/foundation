import assert from 'node:assert/strict'
import { test } from 'node:test'
import { bytesOf, optionsOf, textOf } from './bytes.ts'

test('bytes go to base64url and back', () => {
  for (const bytes of [[], [0], [251, 255], [255, 254, 253, 62, 63]]) {
    const text = textOf(new Uint8Array(bytes).buffer)!
    assert.match(text, /^[A-Za-z0-9_-]*$/)
    assert.deepEqual([...bytesOf(text)], bytes)
  }
  assert.equal(textOf(null), undefined)
})

test('only what must be bytes becomes bytes', () => {
  const o = optionsOf({ challenge: '-_8', rpId: 'axiom.example.com', user: { id: 'MQ', name: 'dana' }, excludeCredentials: [{ id: 'AQ', type: 'public-key' }] })
  assert.deepEqual(o, {
    challenge: new Uint8Array([251, 255]), rpId: 'axiom.example.com', user: { id: new Uint8Array([49]), name: 'dana' },
    excludeCredentials: [{ id: new Uint8Array([1]), type: 'public-key' }],
  })
})
