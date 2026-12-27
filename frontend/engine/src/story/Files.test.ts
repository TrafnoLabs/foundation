import assert from 'node:assert/strict'
import { test } from 'node:test'
import { changed, nameOf } from './Files.ts'

test('files are drawn again only when their bytes are others', () => {
  const pump = { id: 'pump', type: 'glb', sha256: 'aa' }
  assert.equal(changed({ pump }, { pump: { ...pump, title: 'Pump' } }), false)
  assert.equal(changed({ pump }, { pump: { ...pump, sha256: 'bb' } }), true)
  assert.equal(changed({}, { pump }), true)
  assert.equal(changed({ pump }, {}), true)
})

test('a file that is not here is called by its name', () => {
  assert.equal(nameOf({ id: 'pump', type: 'glb' }, 'pump'), 'pump.glb')
  assert.equal(nameOf(undefined, 'gone'), 'gone')
})
