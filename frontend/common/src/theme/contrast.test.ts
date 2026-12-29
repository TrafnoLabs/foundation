import assert from 'node:assert/strict'
import { readFileSync } from 'node:fs'
import { test } from 'node:test'
import { builtin } from './builtin.ts'
import { contrastRatio, fromHsl, readable, toHsl } from './color.ts'
import { checkFlow, checkLayout, checkTokens } from './contrast.ts'
import { flowVars, layoutVars } from './derive.ts'
import { themeFromColor } from './make.ts'
import { codeGrounds, looksRed, syntaxOf } from './syntax.ts'
import type { ThemeTokens } from './tokens.ts'

for (const [id, b] of Object.entries(builtin)) {
  test(`${id} can be read`, () => {
    assert.deepEqual(checkTokens(b.tokens), [])
    assert.deepEqual(checkLayout(b.layout), [])
    assert.deepEqual(checkFlow(b.flow), [])
  })
  test(`tabs and canvases worked out from ${id}'s tokens can be read`, () => {
    assert.deepEqual(checkLayout(layoutVars(b.tokens)), [])
    assert.deepEqual(checkFlow(flowVars(b.tokens)), [])
  })
}

test('code can be read and is never red', () => {
  const themes = [builtin.light, builtin.dark, ...(['light', 'dark'] as const).flatMap((mode) => ['#c62828', '#ff5a5f', '#85ced1', '#ffd400', '#7a1fa2', '#808080', '#0a3d0a'].map((c) => ({ tokens: { ...themeFromColor(c, mode), second: '#d32f2f' }, syntax: undefined })))]
  for (const { tokens, syntax } of themes) {
    for (const [name, c] of Object.entries(syntaxOf(tokens, syntax))) {
      assert.ok(!looksRed(c), `${tokens.mode} ${tokens.accent}: ${name} ${c} looks red`)
      for (const on of codeGrounds(tokens)) assert.ok(contrastRatio(c, on) >= 4.5, `${tokens.mode} ${tokens.accent}: ${name} ${c} on ${on}`)
    }
  }
})

test('a failing pair names what to change', () => {
  const [f] = checkTokens({ ...builtin.light.tokens, quiet: '#aaaaaa' })
  assert.equal(f.token, 'quiet')
  assert.equal(f.needs, 4.5)
})

test('the nearest readable shade', () => {
  assert.equal(readable('#000000', ['#ffffff'], 4.5), '#000000')
  const c = readable('#85ced1', ['#ffffff', '#f4fafa'], 4.5)!
  assert.ok(contrastRatio(c, '#f4fafa') >= 4.5)
  assert.ok(contrastRatio(c, '#f4fafa') < 5, 'no darker than it must be')
  assert.equal(readable('#777777', ['#000000', '#ffffff'], 7), undefined)
})

test('hue, saturation and lightness and back', () => {
  for (const c of ['#965d64', '#000000', '#ffffff', '#21d3ee', '#808080']) assert.equal(fromHsl(...toHsl(c)), c)
})

test('the server and the browser agree on what can be read', () => {
  const file = new URL('../../../../backend/features/ui/themes/testdata/contrast.json', import.meta.url)
  const cases: { name: string; tokens: ThemeTokens; fails: string[] }[] = JSON.parse(readFileSync(file, 'utf8'))
  for (const c of cases) assert.deepEqual(checkTokens(c.tokens).map((f) => f.pair), c.fails, c.name)
})
