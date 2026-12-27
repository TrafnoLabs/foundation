import assert from 'node:assert/strict'
import { test } from 'node:test'
import { docOf, markdownOf, postDoc, type DocNode } from './messageDoc.ts'

const p = (...content: DocNode[]): DocNode => ({ type: 'doc', content: [{ type: 'paragraph', content }] })
const t = (text: string, ...marks: string[]): DocNode => ({ type: 'text', text, ...(marks.length ? { marks: marks.map((type) => ({ type })) } : {}) })
const link = (text: string, href: string): DocNode => ({ type: 'text', text, marks: [{ type: 'link', attrs: { href } }] })

test('a message is the same after the editor', () => {
  for (const s of [
    'hello', 'one\ntwo', 'one\n\ntwo', '**bold** and *slanted* and ~~gone~~', '***both***', '*a **b** c*', '**a *b***',
    'see [the plan](https://example.com/a) now', 'https://example.com/a_b_c', '(https://example.com)', 'www.example.com', '[a](<https://x.com/a_(b)>)',
    'a `b*c*` d', '`` ` ``', '```go\nfunc a() {\n\n}\n```', '````\n```\n````', '- one\n- two\n  - three', '1. one\n2. two', '3. three\n4. four',
    '- [ ] to do\n- [x] done', '> said\n> twice\n>\n> again', '# Title\n\ntext', '---', 'snake_case and 2 * 3 * 4', '@ana_lima hi', '<b>not bold</b>',
    '| a | b |\n| --- | --- |\n| **1** | 2 |', '![cat](https://example.com/cat.png)', '😁 **ok**', '**[link](https://example.com)**',
  ])
    assert.equal(markdownOf(docOf(s)), s)
})

test('what only looks like Markdown is escaped', () => {
  for (const s of ['# not a title', '- not a list', '1. not a list', '> not said', '*stars*', '`ticks`', 'a\\*b', '```', '+ plus', '~~x~~']) {
    const md = markdownOf(p(t(s)))
    assert.notEqual(md, s)
    assert.deepEqual(docOf(md), p(t(s)), md)
  }
  // An address is a link wherever it is, but never one with another name
  assert.equal(markdownOf(p(t('[a](https://b.com)'))), '\\[a\\](https://b.com)')
  assert.equal(markdownOf(p(t('a'), { type: 'hardBreak' }, t('- b'))), 'a\n\\- b')
})

test('marks stay on the words', () => {
  assert.equal(markdownOf(p(t('a'), t(' word ', 'bold'), t('b'))), 'a **word** b')
  assert.equal(markdownOf(p(t('a ', 'italic'), t('b', 'italic', 'bold'), t(' c', 'italic'))), '*a **b** c*')
  assert.equal(markdownOf(p(t('x ', 'bold'))), '**x**')
  assert.equal(markdownOf(p(t('Note:', 'bold'), t('this'))), '**Note**:this')
  assert.equal(markdownOf(p(t('Note:', 'bold'), t(' this'))), '**Note:** this')
})

test('links are kept only when safe', () => {
  assert.equal(markdownOf(p(link('here', 'https://example.com'))), '[here](https://example.com)')
  assert.equal(markdownOf(p(link('https://example.com', 'https://example.com'))), 'https://example.com')
  assert.equal(markdownOf(p(link('here', 'javascript:alert(1)'))), 'here')
  assert.equal(markdownOf(p(link('https://good.com', 'https://bad.com'))), '[https://good.com](https://bad.com)')
})

test('lists and empty lines', () => {
  const li = (s: string): DocNode => ({ type: 'listItem', content: [{ type: 'paragraph', content: [t(s)] }] })
  const doc: DocNode = { type: 'doc', content: [{ type: 'bulletList', content: [li('a')] }, { type: 'bulletList', content: [li('b')] }, { type: 'paragraph' }, { type: 'paragraph', content: [t('c')] }] }
  assert.equal(markdownOf(doc), '- a\n\n* b\n\nc')
  assert.equal(markdownOf({ type: 'doc', content: [{ type: 'paragraph' }] }), '')
})

test("a post's document", () => {
  assert.equal(postDoc('  \n'), undefined)
  assert.deepEqual(postDoc('one **two**\nthree'), p(t('one '), t('two', 'bold'), { type: 'hardBreak' }, t('three')))
  assert.deepEqual(postDoc('**`x`** ![cat](https://e.com/c.png)'), p(t('x', 'code'), t(' '), link('cat', 'https://e.com/c.png')))
  assert.deepEqual(postDoc('- [x] done')?.content, [{ type: 'taskList', content: [{ type: 'taskItem', attrs: { checked: true }, content: [{ type: 'paragraph', content: [t('done')] }] }] }])
  const cell = (type: string, s: string): DocNode => ({ type, content: [{ type: 'paragraph', content: [t(s)] }] })
  assert.deepEqual(postDoc('|a|\n|-|\n|b|')?.content, [{ type: 'table', content: [{ type: 'tableRow', content: [cell('tableHeader', 'a')] }, { type: 'tableRow', content: [cell('tableCell', 'b')] }] }])
  assert.deepEqual(postDoc('[x](javascript:alert(1))'), p(t('[x](javascript:alert(1))')))
})

test("a post's document goes back to its Markdown", () => {
  for (const s of ['# Title\n\n**one** and *two*', '- [x] done\n  - more\n- [ ] not yet', '- a\n  1. b\n  2. c', '| a | b |\n| --- | --- |\n| **1** | x \\| y |', '> said\n>\n> - so', '```go\nx := 1\n```'])
    assert.equal(markdownOf(postDoc(s)!), s)
  // What Markdown has no words for is left out, its text kept
  const doc: DocNode = { type: 'doc', content: [{ type: 'callout', content: [{ type: 'paragraph', content: [t('red', 'textStyle', 'bold')] }, { type: 'paragraph', content: [t('two')] }] }] }
  assert.equal(markdownOf(doc), '**red**\n\ntwo')
})
