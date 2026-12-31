import { test } from 'node:test'
import assert from 'node:assert/strict'
import { markParts } from './markText.ts'

const said = (text: string, words: unknown) => markParts(text, words).map((x) => (x.marked ? `[${x.text}]` : x.text)).join('')

test('the words looked for are marked where they stand by themselves', () => {
  assert.equal(said('The lamp, the lamplighter and a lamp.', ['lamp']), 'The [lamp], the lamplighter and a [lamp].')
  assert.equal(said('harbour lamps by the harbour', ['harbour', 'harbour lamps']), '[harbour lamps] by the [harbour]')
  assert.equal(said('港の灯りが消えた', ['灯り']), '港の[灯り]が消えた')
  assert.equal(said('wet — and cold', ['—']), 'wet [—] and cold')
  for (const words of [undefined, 'lamp', [], ['', 3]]) assert.equal(said('a lamp', words), 'a lamp')
})
