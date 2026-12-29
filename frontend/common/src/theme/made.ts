// Themes people make (forge 82g-1, features/ui/themes): their shape, the
// file one travels in, and the point an app's theme editor fills.

import { isHex } from './color.ts'
import { themeFonts } from './fonts.ts'
import { colorTokens, maxCharts, maxRadius, optionalColors, type ThemeTokens } from './tokens.ts'

export interface MadeTheme {
  id: string
  title: string
  tokens: ThemeTokens
  owner: string // the user who made it
  shared?: boolean // with the team
  rev: number
  updatedAt: string
}

export const madePrefix = 'custom:'
export const choiceIdOf = (id: string) => madePrefix + id // as the ui.theme setting names it
export const madeIdOf = (choice: string) => (choice.startsWith(madePrefix) ? choice.slice(madePrefix.length) : undefined)

export const themeFormat = 'foundation.theme/1'

export function themeFile(title: string, tokens: ThemeTokens): string {
  return JSON.stringify({ format: themeFormat, title, tokens }, null, 2) + '\n'
}

// Reads a theme somebody sent. Only what a theme may hold is taken, so a
// file that is anything else is refused here as the server refuses it.
export function readThemeFile(text: string): { title: string; tokens: ThemeTokens } {
  let f: { format?: unknown; title?: unknown; tokens?: unknown }
  try {
    f = JSON.parse(text)
  } catch {
    throw new Error('This is not a theme file')
  }
  if (!f || typeof f !== 'object' || f.format !== themeFormat || typeof f.title !== 'string' || !f.title.trim() || !f.tokens || typeof f.tokens !== 'object') throw new Error('This is not a theme file')
  const t = f.tokens as Record<string, unknown>
  const wrong = (what: string): never => {
    throw new Error(`This theme cannot be used: ${what}`)
  }
  const known = new Set<string>([...colorTokens, 'mode', 'chart', 'radius', 'density', 'bodyFont', 'headingFont'])
  for (const k of Object.keys(t)) if (!known.has(k)) wrong(`it holds ${k}, which themes do not have`)
  for (const c of colorTokens) if (!(t[c] === undefined && optionalColors.has(c)) && !isHex(t[c])) wrong(`${c} is not a colour`)
  if (t.chart !== undefined && !(Array.isArray(t.chart) && t.chart.length <= maxCharts && t.chart.every(isHex))) wrong('its chart colours are not colours')
  if (t.mode !== 'light' && t.mode !== 'dark') wrong('it is neither light nor dark')
  if (t.density !== 'comfortable' && t.density !== 'compact') wrong('its density is not known')
  if (!Number.isInteger(t.radius) || (t.radius as number) < 0 || (t.radius as number) > maxRadius) wrong('its corners are not a size')
  for (const k of ['bodyFont', 'headingFont']) if (!themeFonts.some((x) => x.id === t[k] && !(x.headingsOnly && k === 'bodyFont'))) wrong('its fonts are not here')
  return { title: f.title.trim().slice(0, 60), tokens: t as unknown as ThemeTokens }
}
