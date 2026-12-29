import assert from 'node:assert/strict'
import { test } from 'node:test'
import { arrive, follow } from './followed.ts'

const one = '# One\n\n[Two](../two.md#more)'
const two = '# Two\n\nText.\n\n## More'

test('a link between files is shown from where it leads, once', () => {
  assert.equal(follow('1', 'crm/one.md', one, '../two.md#more'), 'two.md')
  assert.equal(arrive('1', 'two.md', one), undefined, 'the old text is still there')
  assert.equal(arrive('1', 'two.md', ''), undefined)
  assert.equal(arrive('2', 'two.md', two), undefined, 'the same path in another Library')
  assert.equal(arrive('1', 'two.md', two), 5)
  assert.equal(arrive('1', 'two.md', two), undefined)
})

test('without a heading, or with one the file has not, it is shown from its top', () => {
  for (const href of ['two.md', 'two.md#none']) {
    assert.equal(follow('1', 'one.md', one, href), 'two.md')
    assert.equal(arrive('1', 'two.md', two), 1)
  }
})

test('what leads to no other file of the Library is not followed', () => {
  for (const href of ['#more', 'one.md#more', '../../out.md', 'https://example.com/a.md', 'picture.png']) assert.equal(follow('1', 'one.md', one, href), undefined, href)
})
