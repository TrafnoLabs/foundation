import assert from 'node:assert/strict'
import { test } from 'node:test'
import { builtin } from './builtin.ts'
import { checkFlow, checkLayout, checkTokens } from './contrast.ts'
import { flowVars, layoutVars, muiOptions } from './derive.ts'
import { choiceIdOf, madeIdOf, readThemeFile, themeFile, themeFormat } from './made.ts'
import { fixOf, mainColors, makeReadable, themeFromColor } from './make.ts'
import type { ThemeTokens } from './tokens.ts'

// A steady hundred, the same each run, and the corners of the cube
const colors = Array.from({ length: 100 }, (_, i) => '#' + ((i * 2654435761) % 0x1000000).toString(16).padStart(6, '0')).concat('#000000', '#ffffff', '#ff0000', '#00ff00', '#0000ff', '#ffff00', '#00ffff', '#ff00ff', '#808080', '#85ced1')

test('any colour gives a theme everybody can read, light and dark', () => {
  for (const c of colors) {
    for (const mode of ['light', 'dark'] as const) {
      const t = themeFromColor(c, mode)
      assert.deepEqual(checkTokens(t), [], `${c} ${mode}`)
      assert.deepEqual(checkLayout(layoutVars(t)), [], `${c} ${mode} tabs`)
      assert.deepEqual(checkFlow(flowVars(t)), [], `${c} ${mode} canvas`)
    }
  }
})

test('the colour chosen is there', () => {
  assert.equal(themeFromColor('#1f6f75', 'light').accent, '#1f6f75')
  assert.equal(themeFromColor('#85ced1', 'light').button, '#85ced1')
  // from another theme only its shape and fonts are kept
  const dark = themeFromColor('#1f6f75', 'dark', { ...builtin.light.tokens, radius: 3 })
  assert.equal(dark.mode, 'dark')
  assert.equal(dark.radius, 3)
  assert.notEqual(dark.background, builtin.light.tokens.background)
})

test('fixing moves only what fails', () => {
  const pale = { ...builtin.light.tokens, quiet: '#aaaaaa' }
  assert.deepEqual(Object.keys(fixOf(pale, 'quiet')!), ['quiet'])
  assert.equal(fixOf(pale, 'text'), undefined)
  assert.deepEqual(checkTokens({ ...pale, ...fixOf(pale, 'quiet') }), [])
})

test('whatever a model proposes can be made readable', () => {
  const t = builtin.light.tokens
  for (let i = 0; i + 8 < colors.length; i++) {
    const [background, surface, text, quiet, accent, accentText, success, bar] = colors.slice(i)
    assert.deepEqual(checkTokens(makeReadable({ ...t, background, surface, text, quiet, accent, accentText, success, bar, chart: [background, surface] })), [], `${i}`)
  }
})

test('the main colours of a picture', () => {
  const px = (r: number, g: number, b: number, n: number, a = 255) => Array.from({ length: n }, () => [r, g, b, a]).flat()
  // see-through pixels do not count, and near ones are one colour
  assert.deepEqual(mainColors(new Uint8ClampedArray([...px(200, 30, 30, 5), ...px(204, 30, 30, 5), ...px(20, 20, 90, 19), ...px(0, 255, 0, 20, 0)])), ['#14145a', '#ca1e1e'])
})

test('a theme travels in a file, and nothing else does', () => {
  const t = builtin.dark.tokens
  assert.deepEqual(readThemeFile(themeFile('Night', t)), { title: 'Night', tokens: JSON.parse(JSON.stringify(t)) })
  const bad = (change: object, top: object = {}) => JSON.stringify({ format: 'foundation.theme/1', title: 'X', tokens: { ...t, ...change }, ...top })
  for (const f of ['', '[]', 'null', '{}', bad({}, { format: 'other' }), bad({ css: 'x' }), bad({ accent: 'red' }), bad({ text: undefined }), bad({ bodyFont: 'https://x' }), bad({ radius: 1e9 }), bad({ mode: 'sepia' }), bad({ chart: ['url(x)'] })]) {
    assert.throws(() => readThemeFile(f), /theme/)
  }
})

test('a choice names a made theme', () => {
  assert.equal(madeIdOf(choiceIdOf('42')), '42')
  assert.equal(madeIdOf('axiom'), undefined)
})

test('a narrow heading font gets room between its letters, most of all when small', () => {
  const type = muiOptions({ ...themeFromColor('#1f6f75', 'light'), headingFont: 'instrument-serif' }).typography as Record<string, { letterSpacing?: string }>
  assert.equal(type.h6.letterSpacing, '0.045em')
  assert.equal(type.h1.letterSpacing, '0.01em')
})

test('handwriting gets room between its words, and is for headings alone', () => {
  const light = themeFromColor('#1f6f75', 'light')
  const type = muiOptions({ ...light, headingFont: 'great-vibes' }).typography as Record<string, { wordSpacing?: string }>
  assert.equal(type.h6.wordSpacing, '0.14em')
  const file = (tokens: ThemeTokens) => JSON.stringify({ format: themeFormat, title: 'Letters', tokens })
  assert.equal(readThemeFile(file({ ...light, headingFont: 'great-vibes' })).tokens.headingFont, 'great-vibes')
  assert.throws(() => readThemeFile(file({ ...light, bodyFont: 'great-vibes' })))
})

test('handwriting gets room for its letters around a heading, other fonts none', () => {
  const light = themeFromColor('#1f6f75', 'light')
  const h = (headingFont: string) => muiOptions({ ...light, headingFont }).typography as Record<string, { padding?: string }>
  assert.equal(h('great-vibes').h5.padding, '0.333em 0.2em 0.158em')
  assert.equal(h('great-vibes').h6.padding, '0.2em 0.2em 0.025em')
  assert.equal(h('instrument-serif').h5.padding, undefined)
})
