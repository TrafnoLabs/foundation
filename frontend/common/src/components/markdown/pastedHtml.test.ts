import assert from 'node:assert/strict'
import { test } from 'node:test'
import { markdownOfHtml, type HtmlNode } from './pastedHtml.ts'

// A small reader of well-formed HTML, in place of the browser's
function html(source: string): HtmlNode {
  type N = { nodeType: number; nodeName: string; nodeValue: string | null; childNodes: N[]; getAttribute(name: string): string | null }
  const el = (name: string, attrs: Record<string, string> = {}): N => ({ nodeType: 1, nodeName: name.toUpperCase(), nodeValue: null, childNodes: [], getAttribute: (a) => attrs[a] ?? null })
  const root = el('body')
  const open = [root]
  for (const m of source.matchAll(/<\/(\w+)>|<(\w+)((?:\s+[\w-]+(?:="[^"]*")?)*)\s*>|([^<]+)/g)) {
    const top = open[open.length - 1]
    if (m[1]) open.pop()
    else if (m[2]) {
      const n = el(m[2], Object.fromEntries([...m[3].matchAll(/([\w-]+)(?:="([^"]*)")?/g)].map((a) => [a[1], a[2] ?? ''])))
      top.childNodes.push(n)
      if (!/^(br|hr|img|input|meta)$/.test(m[2])) open.push(n)
    } else top.childNodes.push({ ...el('#text'), nodeType: 3, nodeValue: m[4] })
  }
  return root
}
const md = (s: string) => markdownOfHtml(html(s))

test('a note copied as it is drawn keeps its formatting', () => {
  assert.equal(
    md(`<meta charset="utf-8"><p class="x"><strong>What's new</strong></p>
<p>Here's the quick list.</p>
<h2 style="font-weight: 600"><strong>New apps</strong></h2>
<ul class="list-disc">
<li><strong>Ideas</strong>: catch an <em>idea</em></li>
<li><p><strong>Story Desk</strong>: write novels</p>
<ul>
<li>Bring in books</li>
</ul>
</li>
</ul>
<hr>
<ol start="3"><li>Go to <a href="https://example.com/a">the shop</a></li></ol>`),
    "**What's new**\n\nHere's the quick list.\n\n## New apps\n\n- **Ideas**: catch an *idea*\n- **Story Desk**: write novels\n  - Bring in books\n\n---\n\n3. Go to [the shop](https://example.com/a)",
  )
})

test('code, quotes, tables and check lists', () => {
  assert.equal(md('<p>Run <code>make</code></p><pre><button>Copy</button><code class="hljs language-go">a := 1\n\nb()\n</code></pre>'), 'Run `make`\n\n```go\na := 1\n\nb()\n```')
  assert.equal(md('<blockquote><p>said<br>twice</p></blockquote>'), '> said\n> twice')
  assert.equal(md('<table><tbody><tr><th>a</th><th>b</th></tr><tr><td><b>1</b></td><td><p>x</p><p>y</p></td></tr></tbody></table>'), '| a | b |\n| --- | --- |\n| **1** | x y |')
  assert.equal(md('<ul><li><input type="checkbox" checked> done</li><li><input type="checkbox"> not</li></ul>'), '- [x] done\n- [ ] not')
})

// What 099-083 lost (forge 099-084)
test('two line breaks begin a paragraph, and nothing in it loses its marks', () => {
  assert.equal(md('<div>Hi <b>Ann</b>,<br><br>See <a href="https://e.com">the plan</a><br> <br>\n<br>today<br>or <i>soon</i></div>'), 'Hi **Ann**,\n\nSee [the plan](https://e.com)\n\ntoday\nor *soon*')
  assert.equal(md('<ul><li>one <b>x</b><br><br>two</li><li>three</li></ul>'), '- one **x**\n\n  two\n- three')
})

test('line ends show where the page shows them', () => {
  const said = 'one\ntwo <b>bold</b>\n\nfour'
  assert.equal(md(`<div style="white-space: pre-wrap">${said}</div>`), 'one\ntwo **bold**\n\nfour')
  assert.equal(md(`<div style="white-space-collapse: preserve">${said}</div>`), 'one\ntwo **bold**\n\nfour')
  assert.equal(md(`<div>${said}</div>`), 'one two **bold** four')
  assert.equal(md(`<div style="white-space: pre-wrap"><p style="white-space: normal">${said}</p></div>`), 'one two **bold** four')
})

test('lines of code, however the page holds them', () => {
  const code = (inside: string) => md(`<p><b>x</b></p><pre><code>${inside}</code></pre>`)
  const want = '**x**\n\n```\na\n\n  b\nc\n```'
  assert.equal(code('a\n\n  b\nc\n'), want)
  assert.equal(code('<div>a</div><div><br></div><div>  b</div><div>c</div>'), want)
  assert.equal(code('<div>a<br></div><div><br></div><div>  b<br></div><div>c<br></div>'), want)
  assert.equal(code('<span style="display: block">a</span>\n<span style="display: block">b</span>'), '**x**\n\n```\na\nb\n```')
  assert.equal(code('<span>a</span>\n<span>b</span>'), '**x**\n\n```\na\nb\n```')
})

test('Word: lists are paragraphs with their bullet as text', () => {
  const item = (level: number, mark: string, text: string) => `<p class="MsoListParagraph" style="text-indent:-.25in;mso-list:l0 level${level} lfo1"><span style="font-family:Symbol"><span style="mso-list:Ignore">${mark}<span>\u00a0\u00a0 </span></span></span>${text}</p>\n`
  assert.equal(
    md('<p>Before</p>' + item(1, '·', 'one <b>bold</b>') + item(2, 'o', 'in it') + item(1, '·', 'two') + '<p>Between</p>' + item(1, '3.', 'three') + item(2, 'a)', 'deep') + item(1, '4.', 'four') + '<p>After</p>'),
    'Before\n\n- one **bold**\n  - in it\n- two\n\nBetween\n\n3. three\n   1. deep\n4. four\n\nAfter',
  )
})

test('Google Docs: styles for bold, and a <b> that is not', () => {
  assert.equal(
    md('<b style="font-weight:normal;" id="docs-internal-guid-1"><p><span style="font-weight:400">so </span><span style="font-weight:700">bold</span></p><ul><li><p><span>one</span></p></li><ul><li><p><span>in it</span></p></li></ul></ul></b>'),
    'so **bold**\n\n- one\n  - in it',
  )
})

test('what has no formatting is left to its bare words', () => {
  assert.equal(md('<span style="color: red">just words</span>'), undefined)
  // Markdown copied out of a code editor, which colours and bolds it
  assert.equal(md('<div style="white-space: pre"><div><span style="color:#569cd6;font-weight: bold">**Ideas**</span></div><div><span>- one</span></div></div>'), undefined)
  assert.equal(md('<pre><code>**Ideas**\n- one</code></pre>'), undefined)
  assert.equal(md('<img src="https://example.com/a.png">'), undefined)
})

test('nothing of the page but its words and safe links', () => {
  assert.equal(md('<p><b>a</b> <a href="javascript:alert(1)">press</a><script>alert(1)</script><style>p{}</style></p>'), '**a** press')
  assert.equal(md('<p><b>a</b> &lt;b&gt; *not* this</p>')!.startsWith('**a** '), true)
  assert.equal(md('<p><b>a</b> *not* this</p>'), '**a** \\*not\\* this')
})
