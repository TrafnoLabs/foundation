// Draws its children in one theme while the page around keeps its own: the
// picker's samples and the theme editor's preview.

import { useMemo, type CSSProperties, type ReactNode } from 'react'
import { Box, ThemeProvider } from '@mui/material'
import { ThemesContext, type DrawnThemes } from './context.ts'
import { appVars, complete } from './derive.ts'
import { buildTheme } from './look.ts'

export default function ThemePreview({ themes, children, style }: { themes: DrawnThemes; children: ReactNode; style?: CSSProperties }) {
  const { app, layout, flow } = themes
  const mui = useMemo(() => buildTheme(app, false), [app])
  const t = complete(app.tokens)
  const vars = { ...appVars(app.tokens), ...layout.vars, ...flow.vars, '--text-h': t.text, '--code-bg': t.bar } as CSSProperties
  return (
    <ThemesContext value={themes}>
      <ThemeProvider theme={mui}>
        <Box data-theme-preview={app.id} style={{ ...vars, colorScheme: app.tokens.mode, ...style }} sx={{ bgcolor: 'background.default', color: 'text.primary', fontFamily: 'fontFamily' }}>
          {children}
        </Box>
      </ThemeProvider>
    </ThemesContext>
  )
}
