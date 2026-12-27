import assert from 'node:assert/strict'
import { test } from 'node:test'
import { inFence, placed, toggleMark } from './markdownKeys.ts'

// The selection is written «like this», a caret |
function at(s: string) {
  const caret = s.indexOf('|')
  if (caret >= 0) return { text: s.replace('|', ''), start: caret, end: caret }
  const start = s.indexOf('«')
  return { text: s.replace(/[«»]/g, ''), start, end: s.indexOf('»') - 1 }
}
const shown = (e: { text: string; start: number; end: number }) =>
  e.start === e.end ? e.text.slice(0, e.start) + '|' + e.text.slice(e.start) : e.text.slice(0, e.start) + '«' + e.text.slice(e.start, e.end) + '»' + e.text.slice(e.end)

test('Ctrl-B and Ctrl-I put marks on and take them off', () => {
  for (const [from, mark, to] of [
    ['a «word» b', '**', 'a **«word»** b'],
    ['a **«word»** b', '**', 'a «word» b'],
    ['a «**word**» b', '**', 'a «word» b'],
    ['a «word» b', '*', 'a *«word»* b'],
    ['a **«word»** b', '*', 'a ***«word»*** b'],
    ['a ***«word»*** b', '**', 'a *«word»* b'],
    ['a ***«word»*** b', '*', 'a **«word»** b'],
    ['a« word »b', '**', 'a **«word»** b'],
    ['hi |', '**', 'hi **|**'],
    ['hi **|**', '**', 'hi |'],
    ['hi **bold|**', '**', 'hi **bold**|'],
    ['hi *slant|*', '*', 'hi *slant*|'],
    ['hi **|**', '*', 'hi ***|***'],
  ] as const)
    assert.equal(shown(toggleMark(at(from), mark)), to, from + ' ' + mark)
})

test('Enter in open code is a new line', () => {
  assert.equal(inFence('```', 3), true)
  assert.equal(inFence('```go\nx', 7), true)
  assert.equal(inFence('```go\nx\n```', 11), false)
  assert.equal(inFence('```go\nx\n```', 7), true)
  assert.equal(inFence('```one line```', 14), false)
  assert.equal(inFence('hello', 5), false)
})

test('pasted Markdown goes on lines of its own when it needs them', () => {
  assert.deepEqual(placed('see  now', 4, 4, '**this**'), { text: 'see **this** now', caret: 12 })
  assert.deepEqual(placed('', 0, 0, '- a\n- b'), { text: '- a\n- b', caret: 7 })
  assert.equal(placed('New: here', 5, 9, '- a').text, 'New: \n\n- a'.replace(': ', ':'))
  assert.equal(placed('one\ntwo', 4, 4, '## b').text, 'one\n\n## b\n\ntwo')
})
