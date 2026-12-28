// The last theme this browser drew, for the pages before there is a session
// (sign-in, setup) and for the moment before a page has loaded, so it does not
// open in another theme first. A convenience: without storage the default is
// drawn. A tab reads its own first, since another may show a workspace with
// another theme (forge 82j). boot.ts reads the same keys.

import { isHex } from './color.ts'
import { choiceOf, type ThemeChoice } from './resolve.ts'
import type { Mode, ThemeTokens } from './tokens.ts'

export const rememberedKey = 'foundation.theme'

export interface Remembered {
  choice: ThemeChoice
  mode: Mode
  background: string
  text: string
  made?: { id: string; title: string; tokens: ThemeTokens } // a theme somebody made, which sign-in cannot ask for
}

export function readRemembered(): Remembered | undefined {
  try {
    const r = JSON.parse(sessionStorage.getItem(rememberedKey) ?? localStorage.getItem(rememberedKey) ?? 'null') as Remembered | null
    if (!r || !isHex(r.background)) return undefined
    return { ...r, choice: choiceOf(r.choice) }
  } catch {
    return undefined
  }
}

export function remember(r: Remembered) {
  try {
    sessionStorage.setItem(rememberedKey, JSON.stringify(r))
    localStorage.setItem(rememberedKey, JSON.stringify(r))
  } catch {
    // private browsing, a full disk: nothing to remember with
  }
}
