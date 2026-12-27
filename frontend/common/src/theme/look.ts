// MUI's theme for one of ours, and what ours adds to it: theme.look, the
// tokens, for what draws outside MUI (Monaco, charts, mermaid, mail).

import { createTheme, type Theme } from '@mui/material'
import { textOn } from './color.ts'
import { searchComponents } from '../search/searchComponents.ts'
import { muiOptions } from './derive.ts'
import type { AppTheme } from './points.ts'
import { textColors } from './textColors.ts'
import type { ThemeTokens } from './tokens.ts'

export interface Look {
  id: string
  tokens: ThemeTokens
}

declare module '@mui/material/styles' {
  interface Theme {
    look?: Look
  }
  interface ThemeOptions {
    look?: Look
  }
}

// vars: whether MUI writes its CSS variables, which only the page's own theme
// may; one drawn inside it (ThemePreview) uses its colours directly
export function buildTheme(theme: AppTheme, vars = true): Theme {
  const { quiet } = theme.tokens
  // MUI's own grey behind initials is too pale to read them on
  const avatar = { MuiAvatar: { styleOverrides: { colorDefault: { backgroundColor: quiet, color: textOn(quiet) } } } }
  return createTheme(
    { ...(theme.options ?? muiOptions(theme.tokens)), cssVariables: vars },
    { components: { ...searchComponents, ...textColors, ...avatar } },
    theme.tweak ?? {},
    { look: { id: theme.id, tokens: theme.tokens } },
  )
}
