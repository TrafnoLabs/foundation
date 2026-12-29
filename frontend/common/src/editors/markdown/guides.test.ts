import assert from 'node:assert/strict'
import { test } from 'node:test'
import { guideLines, guidesIn, inGuide } from './guides.ts'

test('the guides left out of a Library, by their path in it', () => {
  const left = ['managed/axiom-docs/crm', 'managed/axiom-docs-old/mail', 'managed/other/tasks']
  assert.deepEqual(guidesIn(left, ['managed', 'axiom-docs']), ['crm'])
  assert.deepEqual(guidesIn(left, ['notes']), [])
})

test('a guide is its page and its folder, and nothing that only begins alike', () => {
  assert.equal(inGuide(['crm'], 'crm.md'), true)
  assert.equal(inGuide(['crm'], 'crm'), true)
  assert.equal(inGuide(['crm'], 'crm/mail.md'), true)
  assert.equal(inGuide(['crm'], 'crm-mail.md'), false)
  assert.equal(inGuide([], 'crm.md'), false)
})

test("an index page's list items that lead to a guide", () => {
  const text = '# Guides\n\n- [CRM](crm.md): deals\n- [Chat](chat.md)\n- [CRM mail](crm-mail.md)\n* [Roles](./crm/roles.md#who)\n\nSee [CRM](crm.md).\n'
  assert.deepEqual(guideLines(text.split('\n'), ['crm']), [3, 6])
  assert.deepEqual(guideLines(text.split('\n'), []), [])
})
