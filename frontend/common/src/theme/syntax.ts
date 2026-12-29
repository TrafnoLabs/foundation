// The colours of code, in every theme its own (forge 099-114): Monaco, fenced
// code in documents and messages, JSON. A shipped theme names them; one that
// somebody made has them worked out from its tokens. Never red: that is what
// an error looks like. Pure.

import { fromHsl, mix, readable, toHsl } from './color.ts'
import { complete } from './derive.ts'
import type { ThemeTokens } from './tokens.ts'

export interface SyntaxColors {
  comment: string
  keyword: string
  string: string
  number: string
  type: string
  name: string // of a function
  variable: string
}

// Within 20° of red and strong enough to look it
export function looksRed(color: string): boolean {
  const [h, s] = toHsl(color)
  return s > 0.35 && (h < 20 || h > 340)
}

// What code is drawn on: an editor, a page, and a block of code in a message
export const codeGrounds = (tokens: ThemeTokens): string[] => {
  const t = complete(tokens)
  return [t.surface, t.background, mix(t.surface, t.text, 0.08), mix(t.background, t.text, 0.08)]
}

export function syntaxOf(tokens: ThemeTokens, own?: SyntaxColors): SyntaxColors {
  if (own) return own
  const t = complete(tokens)
  const grounds = codeGrounds(tokens)
  // A red one is turned to the other side of the accent, or to violet beside a red accent
  const [accentHue] = toHsl(t.accent)
  const calm = (color: string, turn: number) => {
    if (!looksRed(color)) return color
    const [, s, l] = toHsl(color)
    const hue = looksRed(t.accent) ? 280 - turn / 2 : accentHue + turn
    const c = fromHsl(hue, Math.min(s, 0.5), l)
    return looksRed(c) ? fromHsl(280, Math.min(s, 0.5), l) : c
  }
  const shade = (color: string) => readable(color, grounds, 4.5) ?? t.text
  // Too near the accent to tell apart, it is turned away from it
  const [hue, s, l] = toHsl(t.second)
  const apart = Math.abs(((hue - accentHue + 540) % 360) - 180) >= 40
  const second = calm(apart ? t.second : fromHsl(hue + 50, s, l), 60)
  return {
    comment: shade(t.quiet),
    keyword: shade(calm(t.accent, 0)),
    string: shade(calm(t.success, 120)),
    number: shade(calm(t.warning, 180)),
    type: shade(calm(mix(second, t.text, 0.35), 90)),
    name: shade(second),
    variable: shade(calm(mix(t.accent, t.text, 0.4), 30)),
  }
}
