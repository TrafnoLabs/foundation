// The colours of code: what a word is, not the theme's, so code reads the same
// in every theme of a mode. JSON's are the same words.

import type { Mode } from './tokens.ts'

export interface SyntaxColors {
  keyword: string
  string: string
  number: string
  type: string
  name: string
}

export const syntaxColors: Record<Mode, SyntaxColors> = {
  light: { keyword: '#7c4dff', string: '#2e7d32', number: '#c43c0f', type: '#b35000', name: '#1565c0' },
  dark: { keyword: '#c792ea', string: '#c3e88d', number: '#f78c6c', type: '#ffcb6b', name: '#82aaff' },
}
