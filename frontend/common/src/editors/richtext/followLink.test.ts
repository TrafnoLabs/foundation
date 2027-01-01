import assert from 'node:assert/strict'
import { test } from 'node:test'
import { Schema } from '@tiptap/pm/model'
import type { EditorView } from '@tiptap/pm/view'
import { followLink, linkableHeadings, linkedHeading, typedAddress } from './followLink.ts'

const schema = new Schema({
  nodes: { doc: { content: 'block+' }, heading: { group: 'block', content: 'text*', attrs: { level: { default: 1 } } }, paragraph: { group: 'block', content: 'text*' }, text: {} },
})
const block = (type: string, text: string) => ({ type, content: text ? [{ type: 'text', text }] : [] })
const doc = schema.nodeFromJSON({ type: 'doc', content: [block('heading', 'Hours'), block('paragraph', 'Hours'), block('heading', ''), block('heading', 'Hours')] })

test('a link names a heading of its document', () => {
  assert.deepEqual(linkableHeadings(doc).map((h) => h.href), ['#hours', '#hours-1'])
  assert.equal(linkedHeading(doc, '#hours')?.index, 0)
  assert.equal(linkedHeading(doc, '#hours-1')?.index, 3)
  assert.equal(linkedHeading(doc, '#prices'), undefined)
  assert.equal(linkedHeading(doc, 'hours'), undefined)
})

test('an address as somebody types it', () => {
  assert.equal(typedAddress(' acme.com/about '), 'https://acme.com/about')
  assert.equal(typedAddress('acme.com:8080'), 'https://acme.com:8080')
  for (const url of ['#hours', 'https://acme.com', 'mailto:a@acme.com', 'workbench:docsPage/1', 'javascript:alert(1)']) assert.equal(typedAddress(url), url)
})

test('a link is followed to where it leads, or says that it leads nowhere', async () => {
  const went: string[] = []
  let problems = 0
  ;(globalThis as { window?: unknown }).window = { open: (url: string) => went.push(url) }
  const follow = (href: string) =>
    followLink({ state: { doc } } as unknown as EditorView, href, '', { onLink: (h) => h.startsWith('workbench:') && went.push(h) > 0, problem: () => problems++ })
  await follow('https://acme.com')
  await follow('acme.com')
  await follow('workbench:docsPage/1')
  assert.deepEqual(went, ['https://acme.com', 'https://acme.com', 'workbench:docsPage/1'])
  assert.equal(problems, 0)
  await follow('#prices')
  await follow('javascript:alert(1)')
  assert.equal(problems, 2)
  assert.equal(went.length, 3)
})
