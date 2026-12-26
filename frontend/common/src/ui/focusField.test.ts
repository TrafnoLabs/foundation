import assert from 'node:assert/strict'
import { test } from 'node:test'
import { fieldKey, focusField, insertion, onFocusField } from './focusField.ts'

const key = fieldKey('mailDraft', 'd1', 'body')

test('an editor shown after the request takes the focus once', () => {
  let n = 0
  focusField(key, 1000)
  onFocusField(fieldKey('mailDraft', 'd2', 'body'), () => assert.fail('another draft'), 1500)()
  const off = onFocusField(key, () => n++, 2000)
  assert.equal(n, 1)
  off()
  onFocusField(key, () => n++, 2500)()
  assert.equal(n, 1)
})

test('one already shown takes it at once, each time', () => {
  let n = 0
  const off = onFocusField(key, () => n++)
  focusField(key)
  focusField(key)
  assert.equal(n, 2)
  off()
})

test('a request too long ago is forgotten', () => {
  focusField(key, 1000)
  onFocusField(key, () => assert.fail('too late'), 12_000)()
})

test('text to put in goes with the request, waiting or not', () => {
  const got: (string | undefined)[] = []
  focusField(key, 1000, 'one')
  const off = onFocusField(key, (t) => got.push(t), 2000)
  focusField(key, 2000, 'two')
  focusField(key, 2000)
  off()
  assert.deepEqual(got, ['one', 'two', undefined])
})

test('text goes in at the cursor, or at the end on its own paragraph', () => {
  assert.deepEqual(insertion('Hi , ok', { from: 3, to: 3 }, '{{name}}'), { from: 3, to: 3, insert: '{{name}}' })
  assert.deepEqual(insertion('Hi', undefined, '{{name}}'), { from: 2, to: 2, insert: '{{name}}' })
  assert.deepEqual(insertion('', undefined, 'a\n\nb'), { from: 0, to: 0, insert: 'a\n\nb' })
  assert.deepEqual(insertion('Hi', undefined, 'a\nb'), { from: 2, to: 2, insert: '\n\na\nb' })
  assert.deepEqual(insertion('Hi\n', undefined, 'a\nb'), { from: 3, to: 3, insert: '\na\nb' })
})
