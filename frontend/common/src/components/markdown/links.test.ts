import { test } from 'node:test'
import assert from 'node:assert/strict'
import { safeHref, webAddress } from './links.ts'

test('a url field opens a web address, typed with or without its scheme', () => {
  assert.equal(webAddress('https://github.com/ada'), 'https://github.com/ada')
  assert.equal(webAddress(' http://acme.test '), 'http://acme.test')
  assert.equal(webAddress('github.com/ada'), 'https://github.com/ada')
  assert.equal(webAddress('acme.com'), 'https://acme.com')
  assert.equal(webAddress('news.ycombinator.com/user?id=ada'), 'https://news.ycombinator.com/user?id=ada')
  assert.equal(webAddress('localhost.test:8080/x'), 'https://localhost.test:8080/x')
})

test('a url field opens nothing else', () => {
  for (const v of ['', null, undefined, 42, 'ada', '@ada', 'not a link', 'acme.com and more', 'javascript:alert(1)', 'javascript://acme.com/%0aalert(1)', 'data:text/html,x', 'mailto:ada@acme.com', 'ada@acme.com', 'https://', 'https:///x']) {
    assert.equal(webAddress(v), undefined, String(v))
  }
  assert.equal(safeHref('javascript:alert(1)'), undefined)
})
