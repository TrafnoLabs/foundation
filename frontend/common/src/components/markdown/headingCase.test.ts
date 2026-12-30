import assert from 'node:assert/strict'
import { test } from 'node:test'
import { mixedCase } from './headingCase.ts'
import { docOf, markdownOf } from './messageDoc.ts'
import { headingCase, messageTree } from './messageTree.ts'

const shown = (s: string) => mixedCase([s])[0]

test('a heading typed in capitals is shown in mixed case', () => {
  assert.equal(shown('NEW APPS'), 'New Apps')
  assert.equal(shown("WHAT'S NEW IN AXIOM 0.5.0"), "What's New in Axiom 0.5.0")
  assert.equal(shown('BUILD, GROW AND RUN: THE PLAN'), 'Build, Grow and Run: The Plan')
  assert.equal(shown('ÉTÉ À PARIS'), 'Été À Paris')
  assert.equal(shown('CONTACT US'), 'Contact Us')
})

test('abbreviations keep their capitals', () => {
  assert.equal(shown('THE CRM AND ITS API'), 'The CRM and Its API')
  assert.equal(shown('PART IV: PDF FILES'), 'Part IV: PDF Files')
  assert.equal(shown('FAQ'), 'FAQ')
  assert.equal(shown('GPT4 AND MP3S'), 'GPT4 and MP3S')
})

test('a heading with a small letter stays as it was typed', () => {
  for (const s of ['New apps', 'iOS APPS', 'NEW apps', '', '2027', '新しいアプリ']) assert.equal(shown(s), s)
})

test('a word may be split between pieces', () => {
  assert.deepEqual(mixedCase(['NEW AP', 'PS', ' TO TRY']), ['New Ap', 'ps', ' to Try'])
})

test('a message heading, but for its code and addresses', () => {
  const heading = (text: string) => {
    const [b] = messageTree(text)
    return b.t === 'h' ? headingCase(b.c) : assert.fail('no heading')
  }
  assert.deepEqual(heading('## NEW **APPS**'), ['New ', { t: 'b', c: ['Apps'] }])
  assert.deepEqual(heading('# RUN `MAKE ALL` NOW'), ['Run ', { t: 'code', text: 'MAKE ALL' }, ' Now'])
  assert.deepEqual(heading('# SEE [THE PLAN](https://x.test/A)'), ['See ', { t: 'a', href: 'https://x.test/A', c: ['the Plan'] }])
})

test('editing a message keeps the capitals typed', () => {
  assert.equal(markdownOf(docOf('# NEW APPS')), '# NEW APPS')
})
