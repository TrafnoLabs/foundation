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
<li><p><strong>Manuscript</strong>: write novels</p>
<ul>
<li>Bring in books</li>
</ul>
</li>
</ul>
<hr>
<ol start="3"><li>Go to <a href="https://example.com/a">the shop</a></li></ol>`),
    "**What's new**\n\nHere's the quick list.\n\n## New apps\n\n- **Ideas**: catch an *idea*\n- **Manuscript**: write novels\n  - Bring in books\n\n---\n\n3. Go to [the shop](https://example.com/a)",
  )
})

test('code, quotes, tables and check lists', () => {
  assert.equal(md('<p>Run <code>make</code></p><pre><button>Copy</button><code class="hljs language-go">a := 1\n\nb()\n</code></pre>'), 'Run `make`\n\n```go\na := 1\n\nb()\n```')
  assert.equal(md('<blockquote><p>said<br>twice</p></blockquote>'), '> said\n> twice')
  assert.equal(md('<table><tbody><tr><th>a</th><th>b</th></tr><tr><td><b>1</b></td><td><p>x</p><p>y</p></td></tr></tbody></table>'), '| a | b |\n| --- | --- |\n| **1** | x y |')
  assert.equal(md('<ul><li><input type="checkbox" checked> done</li><li><input type="checkbox"> not</li></ul>'), '- [x] done\n- [ ] not')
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
