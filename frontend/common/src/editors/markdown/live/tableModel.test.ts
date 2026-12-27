// node --test src/**/*.test.ts (yarn test in frontend/common)
import assert from 'node:assert/strict'
import { test } from 'node:test'
import { markdownLanguage } from '@codemirror/lang-markdown'
import type { MarkdownParser } from '@lezer/markdown'
import { Tag, WikiLink } from './obsidianSyntax.ts'
import { tableModel, type Inline } from './tableModel.ts'

const parser = (markdownLanguage.parser as MarkdownParser).configure([WikiLink, Tag])

function read(text: string) {
  let found
  const slice = (a: number, b: number) => text.slice(a, b)
  parser.parse(text).iterate({
    enter: (n) => {
      if (n.name !== 'Table') return true
      found = { model: tableModel(n.node, slice), from: n.from }
      return false
    },
  })
  return found as unknown as { model: ReturnType<typeof tableModel>; from: number }
}

const plain = (content: Inline[]): string =>
  content.map((c) => (c.kind === 'text' ? c.text : c.kind === 'break' ? '\n' : c.kind === 'picture' ? `<${c.url}>` : plain(c.children))).join('')

test('a table has its columns, their alignment and its empty cells', () => {
  const { model } = read('| Who | May |  |\n|:--|:-:|--:|\n| Ana | | 3 |\n| Bo | yes |\n')
  assert.deepEqual(model.align, ['left', 'center', 'right'])
  assert.deepEqual(model.head.map((c) => plain(c.content)), ['Who', 'May', ''])
  assert.deepEqual(model.rows.map((r) => r.map((c) => plain(c.content))), [['Ana', '', '3'], ['Bo', 'yes']])
})

test('a table needs no pipes at its ends, and may be in a quote', () => {
  assert.deepEqual(read('a | b\n--|--\n1 | 2').model.rows.map((r) => r.map((c) => plain(c.content))), [['1', '2']])
  assert.deepEqual(read('> | a | b |\n> |---|---|\n> | 1 | 2 |').model.rows.map((r) => r.map((c) => plain(c.content))), [['1', '2']])
})

test('what is in a cell is drawn, not its marks', () => {
  const { model } = read('| a |\n|---|\n| **Save** *it* ~~now~~ `x \\| y` a\\|b<br>[guide **1**](crm.md) [[Home\\|start]] ![A board](b.jpg "The \\"board\\"") https://x.example |')
  const content = model.rows[0][0].content
  assert.equal(plain(content), 'Save it now x | y a|b\nguide 1 start <b.jpg> https://x.example')
  assert.deepEqual(content.filter((c) => c.kind === 'mark').map((c) => c.mark), ['strong', 'em', 'del', 'code', 'wikilink'])
  assert.deepEqual(content.filter((c) => c.kind === 'link').map((c) => c.url), ['crm.md', 'https://x.example'])
  assert.deepEqual(content.find((c) => c.kind === 'picture'), { kind: 'picture', url: 'b.jpg', alt: 'A board', title: 'The "board"' })
})

test('every text knows where it is in the table', () => {
  const text = 'Before\n\n| a | b \\| c |\n|---|---|\n| **d** | [e](f.md) |\n'
  const { model, from } = read(text)
  const check = (content: Inline[]) => {
    for (const c of content) {
      if (c.kind === 'text') assert.equal(text.slice(from + c.at, from + c.at + c.text.length), c.text)
      else if ('children' in c) check(c.children)
    }
  }
  for (const row of [model.head, ...model.rows]) for (const cell of row) check(cell.content)
})
