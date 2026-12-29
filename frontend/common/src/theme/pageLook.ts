// How a page a customer sees takes a made theme's look (forge 82g-3): the
// tokens it is given, which of its colours meet, and what a theme that
// changed since would give it. The page keeps the copy it took; nothing here
// repaints one. Pure, tested by pageLook.test.ts.

import { contrastRatio, isHex, readable } from './color.ts'
import type { ThemeTokens } from './tokens.ts'

export type LookKind = 'landing' | 'email' | 'form' | 'document'

// A page's own theme, by the names its renderer reads (Foundation's
// landinghtml, emailhtml and forms/public)
export type PageLook = Record<string, unknown>

// Where a look was copied from, and the copy as it was taken
export interface LookFrom {
  id?: string
  title?: string
  theme?: PageLook
}

// One page with a copy, as the themes.pages query gives it
export interface ThemedPage {
  entity: string
  id: string
  name: string
  look: LookKind
  theme: unknown // the look, or a document's one colour
  from: LookFrom
  command: string
  field: string
}

interface Kind {
  colors: [name: string, label: string][]
  pairs: [name: string, on: string][] // words and what they are read on, 4.5:1
  // What the renderer draws in place of what is left out
  defaults: PageLook
  fonts?: { value: string; title: string }[]
}

const paper = '#ffffff'

// The fonts by a theme's font ids. A visitor's browser fetches none: it draws
// the font when the computer has it, else the ones after it.
const sans = 'system-ui, Segoe UI, Roboto, Helvetica, Arial, sans-serif'
const serif = 'Georgia, Times New Roman, serif'
const stacks: Record<string, string> = {
  standard: 'Roboto, Helvetica, Arial, sans-serif',
  system: sans,
  georgia: serif,
  inter: `Inter, ${sans}`,
  'hanken-grotesk': `Hanken Grotesk, ${sans}`,
  nunito: `Nunito, ${sans}`,
  'source-serif': `'Source Serif 4', ${serif}`,
  'instrument-serif': `Instrument Serif, ${serif}`,
  'great-vibes': `Great Vibes, ${serif}`,
}
const titles: Record<string, string> = { standard: 'Standard', system: 'The visitor’s own', georgia: 'Georgia' }
const pageFonts = ['standard', 'system', 'georgia'].map((id) => ({ value: stacks[id], title: titles[id] }))
const formFonts: Record<string, string> = { georgia: 'serif', 'source-serif': 'serif', 'instrument-serif': 'serif', 'great-vibes': 'serif', nunito: 'rounded' }

export const lookKinds: Record<LookKind, Kind> = {
  landing: {
    colors: [['background', 'Background'], ['surface', 'Cards and bands'], ['text', 'Text'], ['muted', 'Quiet text'], ['accent', 'Links and buttons'], ['buttonText', 'Words on buttons']],
    pairs: [['text', 'background'], ['text', 'surface'], ['muted', 'background'], ['muted', 'surface'], ['accent', 'background'], ['accent', 'surface'], ['buttonText', 'accent']],
    defaults: { background: '#ffffff', surface: '#f6f7f9', text: '#111827', muted: '#6b7280', accent: '#2563eb', buttonText: '#ffffff', font: 'system-ui, -apple-system, Segoe UI, Roboto, Helvetica, Arial, sans-serif', radius: 10 },
    fonts: pageFonts,
  },
  email: {
    colors: [['background', 'Around the message'], ['body', 'The message'], ['text', 'Text'], ['muted', 'Quiet text'], ['accent', 'Links and buttons'], ['buttonText', 'Words on buttons'], ['line', 'Lines']],
    pairs: [['text', 'body'], ['muted', 'body'], ['accent', 'body'], ['buttonText', 'accent']],
    defaults: { background: '#f4f4f5', body: '#ffffff', text: '#1f2937', muted: '#6b7280', accent: '#2563eb', line: '#e5e7eb', buttonText: '#ffffff', font: 'Helvetica, Arial, sans-serif', radius: 6 },
    fonts: pageFonts,
  },
  form: {
    // The words on its button are black or white, whichever is read
    colors: [['background', 'Background'], ['text', 'Text'], ['accent', 'Links and buttons']],
    pairs: [['text', 'background'], ['accent', 'background']],
    defaults: { background: '#ffffff', text: '#1b1b1f', accent: '#3b5bdb', font: 'system', radius: 6 },
    fonts: [{ value: 'system', title: 'The visitor’s own' }, { value: 'serif', title: 'Serif' }, { value: 'rounded', title: 'Rounded' }, { value: 'mono', title: 'Monospace' }],
  },
  document: { colors: [['accent', 'Colour']], pairs: [['accent', 'paper']], defaults: { accent: '#1f6feb', paper } },
}

// What a theme gives a page of a kind
export function lookOf(t: ThemeTokens, kind: LookKind): PageLook {
  const colors = { background: t.background, text: t.text, accent: t.accent }
  // A landing page and an email read 0 as left out
  const radius = Math.max(1, t.radius)
  switch (kind) {
    case 'landing':
      return { ...colors, surface: t.surface, muted: t.quiet, buttonText: t.accentText, font: stacks[t.bodyFont] ?? stacks.standard, headingFont: stacks[t.headingFont] ?? stacks.standard, radius }
    case 'email':
      return { ...colors, body: t.surface, muted: t.quiet, line: t.line, buttonText: t.accentText, font: stacks[t.bodyFont] ?? stacks.standard, radius }
    case 'form':
      return { ...colors, font: formFonts[t.bodyFont] ?? 'system', radius: t.radius }
    case 'document':
      // Printed on white, whatever the theme's own page is
      return { accent: readable(t.accent, [paper], 4.5) ?? t.text }
  }
}

// #abc as #aabbcc, which the colour picker and the sums take
const long = (c: unknown) => (typeof c === 'string' && /^#[0-9a-f]{3}$/i.test(c) ? '#' + [...c.slice(1)].map((x) => x + x).join('') : c)

// A look with what is left out, or is no colour, as the page draws it. A
// form's background and text count only together.
export function shown(look: PageLook, kind: LookKind): PageLook {
  const { colors, defaults } = lookKinds[kind]
  const out = { ...defaults, ...Object.fromEntries(Object.entries(look).filter(([, v]) => v !== undefined && v !== null && v !== '')) }
  for (const [name] of colors) {
    out[name] = long(out[name])
    if (!isHex(out[name])) out[name] = defaults[name]
  }
  if (kind === 'form' && !(look.background && look.text)) return { ...out, background: defaults.background, text: defaults.text }
  return out
}

// Where a colour is hard to read; '' when it is easy, undefined when no words are drawn in it
export function hardToRead(look: PageLook, kind: LookKind, name: string): string | undefined {
  const { colors, pairs } = lookKinds[kind]
  const s = shown(look, kind) as Record<string, string>
  const on = pairs.filter(([n]) => n === name)
  if (!on.length) return undefined
  const label = (n: string) => (colors.find(([c]) => c === n)?.[1] ?? 'white paper').toLowerCase()
  return new Intl.ListFormat('en').format(on.filter(([, o]) => contrastRatio(s[name], s[o]) < 4.5).map(([, o]) => label(o)))
}

// The nearest shade that can be read everywhere it is drawn; undefined when there is none
export function fixColor(look: PageLook, kind: LookKind, name: string): string | undefined {
  const s = shown(look, kind) as Record<string, string>
  return readable(s[name], lookKinds[kind].pairs.filter(([n]) => n === name).map(([, o]) => s[o]), 4.5)
}

// One thing changed. A form's background and text go together.
export function withPart(look: PageLook, kind: LookKind, name: string, value: unknown): PageLook {
  const s = shown(look, kind)
  const pair = kind === 'form' && (name === 'background' || name === 'text') ? { background: s.background, text: s.text } : {}
  // Headings follow the font a person picks
  const { headingFont, ...rest } = look
  return { ...(name === 'font' || headingFont === undefined ? rest : look), ...pair, [name]: value }
}

// The look a page would have with its theme's colours as they are now:
// what somebody changed by hand since the copy stays as they left it.
export function renewed(look: PageLook, from: LookFrom, now: PageLook): PageLook {
  const out = { ...look }
  for (const [k, v] of Object.entries(now)) if (out[k] === from.theme?.[k]) out[k] = v
  return out
}

export const sameLook = (a: PageLook, b: PageLook) => Object.keys({ ...a, ...b }).every((k) => a[k] === b[k])

// The page's look and where it came from once it takes its theme's new
// colours; undefined when it would look as it does
export function updateOf(look: PageLook, from: LookFrom, tokens: ThemeTokens, kind: LookKind): PageLook | undefined {
  const next = renewed(look, from, lookOf(tokens, kind))
  return sameLook(next, look) ? undefined : next
}

// What a page's command is sent to take new colours (themes.pages)
export function updateArgs(p: ThemedPage, theme: { id: string; title: string; tokens: ThemeTokens }): { target: string; args: Record<string, unknown> } | undefined {
  const look = (p.look === 'document' ? { accent: p.theme } : (p.theme ?? {})) as PageLook
  const next = updateOf(look, p.from, theme.tokens, p.look)
  if (!next) return undefined
  const set = { [p.field]: p.look === 'document' ? next.accent : next, themeFrom: { id: theme.id, title: theme.title, theme: lookOf(theme.tokens, p.look) } }
  return { target: p.id, args: p.command === 'record.update' ? { entity: p.entity, set } : set }
}
