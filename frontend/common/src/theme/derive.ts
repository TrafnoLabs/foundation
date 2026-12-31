// The three surfaces worked out from a theme's tokens (forge 82g-1): MUI's
// options, flexlayout's variables and React Flow's. Pure: type imports only.

import type { ThemeOptions } from '@mui/material'
import { alphaOf, contrastRatio, mix, readable } from './color.ts'
import { fontFamily, headingRoom, headingSpacing, headingWords } from './fonts.ts'
import type { ThemeTokens } from './tokens.ts'

// MUI's own line heights of h1 to h6, in em
const headingLines = [1.167, 1.2, 1.167, 1.235, 1.334, 1.6]

export type Vars = Record<string, string>

export interface FullTokens extends Required<Omit<ThemeTokens, 'chart'>> {
  chart?: string[]
}

export function complete(t: ThemeTokens): FullTokens {
  return {
    ...t,
    second: t.second ?? mix(t.accent, t.text, 0.3),
    bar: t.bar ?? mix(t.background, t.text, 0.05),
    button: t.button ?? t.accent,
    buttonText: t.buttonText ?? (t.button ? t.text : t.accentText),
  }
}

export function muiOptions(tokens: ThemeTokens): ThemeOptions {
  const t = complete(tokens)
  const on = (fill: string) => (contrastRatio(t.surface, fill) >= contrastRatio(t.text, fill) ? t.surface : t.text)
  const body = fontFamily(t.bodyFont)
  const heading = fontFamily(t.headingFont)
  const compact = t.density === 'compact'
  // Named even for the body's own font: MUI spaces only its standard one, and a page's h1 and h2 are drawn tighter (index.css)
  const headings = t.headingFont === 'standard' && t.bodyFont === 'standard' ? {} : Object.fromEntries(headingLines.map((line, i) => [`h${i + 1}`, { fontFamily: heading, letterSpacing: headingSpacing(t.headingFont, i < 4), wordSpacing: headingWords(t.headingFont), ...headingRoom(t.headingFont, line) }]))
  return {
    palette: {
      mode: t.mode,
      primary: { main: t.accent, contrastText: t.accentText },
      secondary: { main: t.second, contrastText: on(t.second) },
      success: { main: t.success, contrastText: on(t.success) },
      warning: { main: t.warning, contrastText: on(t.warning) },
      error: { main: t.danger, contrastText: on(t.danger) },
      info: { main: t.accent, contrastText: t.accentText },
      background: { default: t.background, paper: t.surface },
      text: { primary: t.text, secondary: t.quiet, disabled: alphaOf(t.text, 0.42) },
      divider: t.line,
      action: {
        active: alphaOf(t.text, 0.7),
        hover: alphaOf(t.text, 0.06),
        selected: alphaOf(t.accent, 0.16),
        focus: alphaOf(t.accent, 0.16),
        disabled: alphaOf(t.text, 0.3),
        disabledBackground: alphaOf(t.text, 0.12),
      },
    },
    shape: { borderRadius: t.radius },
    typography: { fontFamily: body, ...(compact && { fontSize: 13 }), ...headings },
    ...(compact && { spacing: 7 }),
    components: {
      // Dark surfaces are the token's own colour, not MUI's lightened by elevation
      MuiPaper: { styleOverrides: { root: { backgroundImage: 'none' } } },
      ...(t.button !== t.accent && {
        MuiButton: {
          styleOverrides: {
            root: {
              variants: [{
                props: { variant: 'contained', color: 'primary' },
                style: { backgroundColor: t.button, color: t.buttonText, '&:hover': { backgroundColor: mix(t.button, t.text, 0.1) } },
              }],
            },
          },
        },
      }),
    },
  }
}

// The variables of the app itself, beside MUI's
export function appVars(tokens: ThemeTokens): Vars {
  return { '--theme-bar': complete(tokens).bar, '--theme-page': tokens.background, '--theme-text': tokens.text }
}

export function layoutVars(tokens: ThemeTokens): Vars {
  const t = complete(tokens)
  const step = (n: number) => mix(t.bar, t.text, n)
  const quietOnBar = readable(t.quiet, [t.bar], 4.5) ?? t.text
  return named('--flexlayout-', {
    'color-text': t.text,
    'color-background': t.background,
    'color-base': t.background,
    'color-1': t.bar,
    'color-2': step(0.04),
    'color-3': step(0.08),
    'color-4': t.line,
    'color-5': step(0.14),
    'color-6': step(0.18),
    'color-drag1': t.accent,
    'color-drag2': t.success,
    'color-drag1-background': alphaOf(t.accent, 0.12),
    'color-drag2-background': alphaOf(t.success, 0.12),
    'color-overflow': quietOnBar,
    'color-icon': quietOnBar,
    'color-focus': t.accent,
    'color-tabset-background': t.bar,
    'color-border-background': t.bar,
    'color-tab-content': t.background,
    'color-border-tab-content': t.background,
    'color-tab-selected': t.text,
    'color-tab-selected-background': t.surface,
    'color-tab-unselected': quietOnBar,
    'color-border-tab-selected': t.text,
    'color-border-tab-selected-background': t.surface,
    'color-border-tab-unselected': quietOnBar,
    'color-border-tab-unselected-background': 'transparent',
    'color-splitter': t.bar,
    'color-splitter-hover': t.line,
    'color-splitter-drag': t.accent,
    'color-drag-rect-border': t.line,
    'color-drag-rect-background': t.surface,
    'color-drag-rect': t.text,
    'color-popup-border': t.line,
    'color-popup-unselected': t.text,
    'color-popup-unselected-background': t.surface,
    'color-popup-selected': t.text,
    'color-popup-selected-background': step(0.08),
    'color-edge-marker': t.accent,
    'color-edge-icon': t.accentText,
    'color-toolbar-button-hover': step(0.08),
    'font-family': fontFamily(t.bodyFont),
    underline: t.accent,
    'tab-radius': `${Math.min(t.radius, 12)}px`,
  })
}

export function flowVars(tokens: ThemeTokens): Vars {
  const t = complete(tokens)
  // Lines a person follows with their eyes: 3:1 on the canvas
  const edge = readable(mix(t.background, t.text, 0.45), [t.background], 3) ?? t.text
  const chosen = readable(t.accent, [t.background], 3) ?? t.text
  return named('--xy-', {
    'background-color': t.background,
    'background-pattern-color': mix(t.background, t.text, 0.18),
    'node-background-color': t.surface,
    'node-color': t.text,
    'node-border': `1px solid ${t.line}`,
    'node-border-radius': `${Math.min(t.radius, 12)}px`,
    'node-boxshadow-selected': `0 0 0 1px ${chosen}`,
    'node-group-background-color': alphaOf(t.text, 0.05),
    'edge-stroke': edge,
    'edge-stroke-selected': chosen,
    'connectionline-stroke': chosen,
    'edge-label-background-color': t.background,
    'edge-label-color': t.text,
    'handle-background-color': edge,
    'handle-border-color': t.surface,
    'selection-background-color': alphaOf(t.accent, 0.1),
    'selection-border': `1px dotted ${chosen}`,
    'minimap-background-color': t.surface,
    'minimap-mask-background-color': alphaOf(t.background, 0.6),
    'minimap-node-background-color': mix(t.surface, t.text, 0.2),
    'controls-button-background-color': t.surface,
    'controls-button-background-color-hover': mix(t.surface, t.text, 0.08),
    'controls-button-color': t.text,
    'controls-button-color-hover': t.text,
    'controls-button-border-color': t.line,
    'resize-background-color': chosen,
    'attribution-background-color': alphaOf(t.surface, 0.5),
  })
}

const named = (prefix: string, vars: Vars): Vars => Object.fromEntries(Object.entries(vars).map(([k, v]) => [prefix + k, v]))
