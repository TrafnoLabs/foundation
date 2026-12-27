import assert from 'node:assert/strict'
import { readFileSync } from 'node:fs'
import { test } from 'node:test'
import { builtin } from './builtin.ts'
import { contrastRatio } from './color.ts'
import { themeFonts } from './fonts.ts'
import { fixColor, hardToRead, lookKinds, lookOf, renewed, shown, updateArgs, updateOf, withPart, type LookKind, type ThemedPage } from './pageLook.ts'

const kinds = Object.keys(lookKinds) as LookKind[]
const light = builtin.light.tokens
const dark = builtin.dark.tokens

test('a theme that can be read gives pages that can be read', () => {
  for (const t of [light, dark]) {
    for (const k of kinds) {
      for (const [name] of lookKinds[k].colors) assert.ok(!hardToRead(lookOf(t, k), k, name), `${t.mode} ${k} ${name}: ${hardToRead(lookOf(t, k), k, name)}`)
    }
  }
})

test('an invoice is printed on white, a dark theme or not', () => {
  assert.ok(contrastRatio(lookOf(dark, 'document').accent as string, '#ffffff') >= 4.5)
})

// Fonts a visitor's browser lacks fall back, and none is fetched: a font is a
// plain list of names that ends in one every browser has, as the page's own
// check takes it (landinghtml's fontRE)
test('fonts fall back', () => {
  for (const { id } of themeFonts) {
    for (const k of ['landing', 'email'] as const) {
      const look = lookOf({ ...light, bodyFont: id, headingFont: id }, k)
      for (const f of [look.font, look.headingFont]) {
        if (f === undefined) continue
        assert.match(f as string, /^[A-Za-z0-9 ,'-]{1,120}$/)
        assert.match(f as string, /, (sans-)?serif$/)
      }
    }
    assert.ok(lookKinds.form.fonts!.some((f) => f.value === lookOf({ ...light, bodyFont: id }, 'form').font))
  }
})

test('square corners stay square', () => {
  assert.equal(lookOf({ ...light, radius: 0 }, 'landing').radius, 1)
  assert.equal(lookOf({ ...light, radius: 0 }, 'form').radius, 0)
})

test('what is left out is what the renderers draw', () => {
  const read = (path: string) => readFileSync(new URL(`../../../../backend/features/${path}`, import.meta.url), 'utf8')
  for (const [k, path] of [['landing', 'text/landinghtml/model.go'], ['email', 'text/emailhtml/model.go']] as const) {
    const said = read(path).split('DefaultTheme = Theme{')[1].split('\n}')[0].toLowerCase()
    for (const [name, v] of Object.entries(lookKinds[k].defaults)) assert.ok(said.includes(typeof v === 'number' ? `${name}: ${v}`.toLowerCase() : `${name}: "${v}"`.toLowerCase()), `${k} ${name}`)
  }
  const form = read('forms/public/templates/form.html').split('\n').find((l) => l.startsWith(':root'))!
  for (const [name, v] of [['--bg', '#fff'], ['--fg', '#1b1b1f'], ['--accent', '#3b5bdb'], ['--radius', '6px']]) assert.ok(form.includes(`${name}: ${v};`), name)
})

test('a colour typed short, or none at all', () => {
  assert.equal(shown({ accent: '#0a7' }, 'landing').accent, '#00aa77')
  assert.equal(shown({ accent: 'teal' }, 'landing').accent, lookKinds.landing.defaults.accent)
  assert.equal(shown({ background: '#000000' }, 'form').background, '#ffffff', 'a form takes both or neither')
  assert.deepEqual(withPart({}, 'form', 'background', '#eeeeee'), { background: '#eeeeee', text: '#1b1b1f' })
})

test('hard to read is said and fixed', () => {
  const pale = { accent: '#85ced1' }
  assert.equal(hardToRead(pale, 'landing', 'accent'), 'background and cards and bands')
  assert.equal(hardToRead({}, 'landing', 'background'), undefined)
  assert.equal(hardToRead({ ...pale, accent: fixColor(pale, 'landing', 'accent') }, 'landing', 'accent'), '')
})

test('choosing a font chooses it for the headings too', () => {
  assert.deepEqual(withPart({ font: 'a', headingFont: 'b' }, 'landing', 'font', 'c'), { font: 'c' })
  assert.deepEqual(withPart({ font: 'a', headingFont: 'b' }, 'landing', 'radius', 4), { font: 'a', headingFont: 'b', radius: 4 })
})

test('new colours leave what somebody changed by hand', () => {
  const from = { id: '7', title: 'Harbour', theme: lookOf(light, 'landing') }
  const look: Record<string, unknown> = { ...lookOf(light, 'landing'), width: 960, accent: '#aa0000' }
  assert.equal(updateOf(look, from, light, 'landing'), undefined, 'the theme is as it was')
  const next = updateOf(look, from, dark, 'landing')!
  assert.deepEqual(next, { ...lookOf(dark, 'landing'), width: 960, accent: '#aa0000' })
  assert.deepEqual(renewed(next, { ...from, theme: lookOf(dark, 'landing') }, lookOf(dark, 'landing')), next)
})

test('what a page is sent', () => {
  const theme = { id: '7', title: 'Harbour', tokens: dark }
  const page = (p: Partial<ThemedPage>): ThemedPage => ({ entity: 'gtmLandingPage', id: '9', name: 'Spring', look: 'landing', theme: lookOf(light, 'landing'), from: { id: '7', title: 'Old name', theme: lookOf(light, 'landing') }, command: 'record.update', field: 'theme', ...p })
  assert.deepEqual(updateArgs(page({}), theme), { target: '9', args: { entity: 'gtmLandingPage', set: { theme: lookOf(dark, 'landing'), themeFrom: { id: '7', title: 'Harbour', theme: lookOf(dark, 'landing') } } } })
  const bill = lookOf(light, 'document')
  assert.deepEqual(updateArgs(page({ entity: 'billingSettings', id: 'business', look: 'document', theme: bill.accent, from: { id: '7', theme: bill }, field: 'brandColor' }), theme)!.args,
    { entity: 'billingSettings', set: { brandColor: lookOf(dark, 'document').accent, themeFrom: { id: '7', title: 'Harbour', theme: lookOf(dark, 'document') } } })
  assert.deepEqual(Object.keys(updateArgs(page({ command: 'store.shop.design' }), theme)!.args), ['theme', 'themeFrom'])
  assert.equal(updateArgs(page({ theme: lookOf(dark, 'landing') }), theme), undefined)
})
