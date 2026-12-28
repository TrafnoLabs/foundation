import { test } from 'node:test'
import assert from 'node:assert/strict'
import { schema } from 'prosemirror-schema-basic'
import { Node } from 'prosemirror-model'
import { picked } from './view.ts'
import { whereSaid } from './said.ts'

const text = (text: string, ...marks: string[]) => ({ type: 'text', text, marks: marks.map((type) => ({ type })) })
const p = (...content: object[]) => ({ type: 'paragraph', content })
const doc = Node.fromJSON(schema, { type: 'doc', content: [
  p(text('The deposit is held.')),
  p(text('The 𝒙 deposit '), text(' comes', 'strong'), text(' back,'), { type: 'hard_break' }, text('less costs. Later.')),
  { type: 'blockquote', content: [p(text('Heat'), text('ing', 'em')), p(text('60 a month'))] },
] })

test('the words of a sentence are found in the blocks named', () => {
  const said = (blocks: number[], words: string) => {
    const r = whereSaid(doc, blocks, words)
    return r && doc.textBetween(r.from, r.to, '|', '/')
  }
  assert.equal(said([1], 'The 𝒙 deposit comes back, less costs.'), 'The 𝒙 deposit  comes back,/less costs.')
  assert.equal(said([1, 2], 'Heating 60 a month'), 'Heating|60 a month')
  assert.equal(said([0], 'The deposit'), 'The deposit')
  assert.equal(said([1, 2], 'The deposit is held.'), undefined) // in another block
  assert.equal(said([1], ''), undefined)
  assert.equal(said([], 'The deposit'), undefined)
})

test('what is selected is given with the words around it', () => {
  assert.deepEqual(picked(' ninety\n days ', 'Either party may end it with ninety  days of notice.'), { text: 'ninety days', context: 'Either party may end it with  …  of notice.' })
  assert.deepEqual(picked('elsewhere', 'Either party'), { text: 'elsewhere', context: '' })
  assert.deepEqual(picked('  ', 'Either party'), { text: '', context: '' })
})
