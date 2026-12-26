import { createContext, useContext } from 'react'
import { useTheme } from '@mui/material'
import type { AppTheme, SurfaceTheme } from './points.ts'

export interface DrawnThemes {
  app: AppTheme
  layout: SurfaceTheme
  flow: SurfaceTheme
}

export const ThemesContext = createContext<DrawnThemes | undefined>(undefined)

// The themes drawn here; undefined in an app without a ThemeHost (the guest
// client), which follows the system's light or dark
export const useDrawnThemes = () => useContext(ThemesContext)

// Spread on every React Flow canvas. Its colours are the page's variables;
// colorMode picks the library's own for the few a theme leaves alone.
export function useFlowTheme(): { colorMode: 'light' | 'dark' } {
  const mode = useTheme().palette.mode
  const drawn = useDrawnThemes()
  return { colorMode: drawn?.flow.mode ?? mode }
}
