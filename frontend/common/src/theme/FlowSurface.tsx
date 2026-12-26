// Around a canvas: its nodes, toolbars and menus are drawn in the flow
// theme, which may be another than the page's. A flow theme shares its id
// with an app theme; one that does not is drawn over Light or Dark.

import { useMemo, type ReactNode } from 'react'
import { Box, ThemeProvider } from '@mui/material'
import { useContributions } from '../workbench/extensions/index.ts'
import { useDrawnThemes } from './context.ts'
import { buildTheme } from './look.ts'
import { appThemes } from './points.ts'

export function FlowSurface({ children }: { children: ReactNode }) {
  const drawn = useDrawnThemes()
  const themes = useContributions(appThemes)
  const flow = drawn?.flow
  const own = flow && flow.id !== drawn.app.id ? (themes.find((t) => t.id === flow.id) ?? themes.find((t) => t.id === flow.mode)) : undefined
  const theme = useMemo(() => own && buildTheme(own, false), [own])
  // One element in one place either way, so changing theme keeps the canvas
  return (
    <ThemeProvider theme={(page) => theme ?? page}>
      <Box sx={{ width: '100%', height: '100%', ...(theme && { bgcolor: 'background.default', color: 'text.primary', fontFamily: 'fontFamily' }) }} style={theme && { colorScheme: theme.palette.mode }}>
        {children}
      </Box>
    </ThemeProvider>
  )
}
