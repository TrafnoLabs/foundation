import assert from 'node:assert/strict'
import { test } from 'node:test'
import { addressOf, headingAnchors, headingAt, headingLine, linkedFile, linkedPicture } from './links.ts'

test('a relative link leads to a file of the Library', () => {
  const at = ['managed', 'axiom-docs', 'crm', 'getting-started']
  assert.equal(linkedFile(at, 'mail.md'), 'managed/axiom-docs/crm/mail.md')
  assert.equal(linkedFile(at, '../crm.md#stages'), 'managed/axiom-docs/crm.md')
  assert.equal(linkedFile(at, './a%20b.doc.json'), 'managed/axiom-docs/crm/a b.doc.json')
  for (const href of ['https://x.example/a.md', 'mailto:a@b.md', 'workbench:markdown/1', '/a.md', '#here', 'picture.png', '%E0.md', '../../../../up.md'])
    assert.equal(linkedFile(at, href), undefined, href)
})

test('a relative picture is found from its file', () => {
  const at = ['managed', 'axiom-docs', 'crm', 'mail.md']
  assert.equal(linkedPicture(at, '../board.jpg'), 'managed/axiom-docs/board.jpg')
  assert.equal(linkedPicture(at, 'my%20board.PNG'), 'managed/axiom-docs/crm/my board.PNG')
  for (const href of ['mail.md', 'https://x.example/a.png', '/a.png', 'data:image/png;base64,AA', '../../../../a.png', 'a.svg']) assert.equal(linkedPicture(at, href), undefined, href)
  assert.equal(addressOf('a b/c#d.png'), 'a%20b/c%23d.png')
})

test('an anchor leads to its heading', () => {
  const text = '# CRM: Reference\n\n```\n## Who may do what\n```\n\n## Who may do what?\n'
  assert.equal(headingLine(text, 'crm-reference'), 1)
  assert.equal(headingLine(text, 'who-may-do-what'), 7)
  assert.equal(headingLine(text, 'nothing'), undefined)
  assert.equal(headingLine('# Hours\n## Hours\n', 'hours-1'), 2)
})

test('each heading has an anchor of its own, and a link names one', () => {
  const list = ['Opening hours', 'Übersicht & Preise', 'Opening hours', ' ']
  assert.deepEqual(headingAnchors(list), ['opening-hours', 'übersicht--preise', 'opening-hours-1', ''])
  assert.equal(headingAt(list, '#Opening-Hours'), 0)
  assert.equal(headingAt(list, '#opening-hours-1'), 2)
  assert.equal(headingAt(list, '#%C3%BCbersicht--preise'), 1)
  for (const href of ['#', '#closed', '#%E0']) assert.equal(headingAt(list, href), undefined, href)
})
