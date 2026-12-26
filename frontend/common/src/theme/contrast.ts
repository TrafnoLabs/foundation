// Whether a theme can be read (forge 82): every pair of colours that meet on
// a page, against WCAG AA. 4.5:1 for text, 3:1 for what is large, an icon or
// a line to follow. features/ui/themes checks the same pairs of tokens.

import { contrastRatio, isHex } from './color.ts'
import { complete, type Vars } from './derive.ts'
import type { ColorToken, ThemeTokens } from './tokens.ts'

export interface Pair {
  token: ColorToken // the one to change
  on: ColorToken
  needs: number
}

export const tokenPairs: readonly Pair[] = [
  { token: 'text', on: 'background', needs: 4.5 },
  { token: 'text', on: 'surface', needs: 4.5 },
  { token: 'text', on: 'bar', needs: 4.5 },
  { token: 'quiet', on: 'background', needs: 4.5 },
  { token: 'quiet', on: 'surface', needs: 4.5 },
  { token: 'quiet', on: 'bar', needs: 4.5 },
  { token: 'accent', on: 'background', needs: 4.5 },
  { token: 'accent', on: 'surface', needs: 4.5 },
  { token: 'accentText', on: 'accent', needs: 4.5 },
  { token: 'buttonText', on: 'button', needs: 4.5 },
  { token: 'success', on: 'surface', needs: 3 },
  { token: 'warning', on: 'surface', needs: 3 },
  { token: 'danger', on: 'surface', needs: 3 },
]

export interface Failure {
  pair: string // e.g. 'quiet on surface'
  token?: ColorToken
  on?: ColorToken
  ratio: number
  needs: number
}

export function checkTokens(tokens: ThemeTokens): Failure[] {
  const t = complete(tokens)
  const found: Failure[] = []
  for (const { token, on, needs } of tokenPairs) {
    const ratio = contrastRatio(t[token], t[on])
    if (ratio < needs) found.push({ pair: `${token} on ${on}`, token, on, ratio, needs })
  }
  for (const [i, c] of (t.chart ?? []).entries()) {
    const ratio = contrastRatio(c, t.surface)
    if (ratio < 3) found.push({ pair: `chart ${i + 1} on surface`, ratio, needs: 3 })
  }
  return found
}

function checkVars(vars: Vars, pairs: [string, string, number][]): Failure[] {
  return pairs.flatMap(([a, b, needs]) => {
    const [x, y] = [vars[a], vars[b]]
    if (!isHex(x) || !isHex(y)) return [{ pair: `${a} on ${b} (not a plain colour)`, ratio: 0, needs }]
    const ratio = contrastRatio(x, y)
    return ratio < needs ? [{ pair: `${a} on ${b}`, ratio, needs }] : []
  })
}

export const checkLayout = (vars: Vars) => checkVars(vars, [
  ['--flexlayout-color-tab-unselected', '--flexlayout-color-tabset-background', 4.5],
  ['--flexlayout-color-tab-selected', '--flexlayout-color-tab-selected-background', 4.5],
])

export const checkFlow = (vars: Vars) => checkVars(vars, [
  ['--xy-node-color', '--xy-node-background-color', 4.5],
  ['--xy-edge-stroke', '--xy-background-color', 3],
])
