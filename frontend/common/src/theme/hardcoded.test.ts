// A colour written into a component stays as it is when the theme changes.
// Each file that may do so is here with why.

import assert from 'node:assert/strict'
import { readdirSync, readFileSync } from 'node:fs'
import { join, relative } from 'node:path'
import { test } from 'node:test'
import { fileURLToPath } from 'node:url'

const allowed: Record<string, string> = {
  'components/charts/palette.ts': 'the chart colours themselves, checked against both modes',
  'editors/markdown/collab/localUser.ts': "people's presence colours, the same on every screen",
  'editors/richtext/BlockChrome.tsx': "the document's own block colours",
  'editors/richtext/PageView.tsx': 'printed paper',
  'editors/richtext/RichTextView.tsx': "the document's own text and highlight colours",
  'editors/sheet/SheetBar.tsx': "the sheet's own text and fill colours, kept in the file",
  'editors/sheet/paint.ts': "a formula's coloured references, kept readable on the theme's paper, and the colours a number format names",
  'guides/pointer.ts': 'the frame over any page while a place is picked',
  'guides/player/GuidePlayer.tsx': 'the dimmed page behind a guide',
  'maintenance/staleBuild.ts': 'drawn without React, before a theme',
  'ui/renderers/doc/ChatAttachments.tsx': 'the dark ground behind a picture',
  'ui/renderers/doc/HtmlView.tsx': "mail's own page",
  'ui/renderers/doc/htmlSanitize.ts': "mail's own page",
  'ui/renderers/doc/highlights.ts': 'highlighter pens, over any theme',
  'ui/renderers/mui/map/MapCanvas.tsx': 'what is drawn over a printed map, on its paper',
  'ui/renderers/neon/BusMap.tsx': "the monitoring pages' own look",
  'ui/renderers/neon/TimeSeries.tsx': "the monitoring pages' own look",
  'ui/renderers/neon/look.ts': "the monitoring pages' own look",
}

const src = fileURLToPath(new URL('..', import.meta.url))
const color = /#[0-9a-f]{3}(?:[0-9a-f]{3}(?:[0-9a-f]{2})?)?\b(?!;)|\brgba?\(\d/i

function files(dir: string): string[] {
  return readdirSync(dir, { withFileTypes: true }).flatMap((e) => {
    const path = join(dir, e.name)
    if (e.isDirectory()) return files(path)
    return /\.tsx?$/.test(e.name) && !/\.test\.tsx?$/.test(e.name) ? [relative(src, path)] : []
  })
}

const colored = files(src).filter((f) => {
  if (f.startsWith('theme/')) return false
  const code = readFileSync(join(src, f), 'utf8').replace(/\/\*[\s\S]*?\*\//g, '').replace(/(^|\s)\/\/.*$/gm, '')
  return color.test(code)
})

test('colours come from the theme', () => {
  assert.deepEqual(colored.filter((f) => !allowed[f]), [], 'take these from theme.palette, or name the file here with why it may not')
})

test('nothing is allowed that no longer needs it', () => {
  assert.deepEqual(Object.keys(allowed).filter((f) => !colored.includes(f)), [])
})
