import assert from 'node:assert/strict'
import { test } from 'node:test'
import { segmentLines } from './segmentLines.ts'

test('a citation names lines only where a reader sees them', () => {
  assert.equal(segmentLines({ path: 'veritas/notes.md', startLine: 3, endLine: 9 }), 'L3–L9')
  assert.equal(segmentLines({ path: 'veritas/notes.md', startLine: 3, endLine: 3 }), 'L3')
  for (const path of ['legal/Lease.pdf', 'legal/Terms.docx']) assert.equal(segmentLines({ path, startLine: 3, endLine: 9 }), '')
  assert.equal(segmentLines({ path: 'p/1.doc.json', link: 'workbench:docsPage/1', startLine: 3 }), '')
  assert.equal(segmentLines({}), '')
})
