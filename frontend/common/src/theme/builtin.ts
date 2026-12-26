// Light and Dark, as Axiom looked before it had themes: MUI's own schemes and
// the two libraries' own colours, but for the few that were too faint to read
// (contrast.test.ts). Pure data.

import type { ThemeOptions } from '@mui/material'
import type { Vars } from './derive.ts'
import type { Mode, ThemeTokens } from './tokens.ts'

interface Builtin {
  tokens: ThemeTokens
  options: ThemeOptions
  layout: Vars
  flow: Vars
}

const shared = { radius: 4, density: 'comfortable', bodyFont: 'standard', headingFont: 'standard' } as const

export const builtin: Record<Mode, Builtin> = {
  light: {
    tokens: {
      mode: 'light', background: '#ffffff', surface: '#ffffff', bar: '#ffffff', text: '#212121', quiet: '#666666', accent: '#1976d2', accentText: '#ffffff', second: '#9c27b0',
      line: '#e0e0e0', success: '#2e7d32', warning: '#ed6c02', danger: '#d32f2f', ...shared,
    },
    options: { palette: { mode: 'light' } },
    layout: {
      '--flexlayout-color-text': '#000000',
      '--flexlayout-color-background': '#ffffff',
      '--flexlayout-color-4': '#e0e0e0',
      '--flexlayout-color-tabset-background': '#ffffff',
      '--flexlayout-color-tab-selected': '#000000',
      '--flexlayout-color-tab-selected-background': '#e0e0e0',
      '--flexlayout-color-tab-unselected': '#666666',
      '--flexlayout-color-border-tab-unselected': '#666666',
      '--flexlayout-underline': 'transparent',
      '--flexlayout-tab-radius': '3px',
    },
    flow: {
      '--xy-background-color': '#ffffff',
      '--xy-node-background-color': '#ffffff',
      '--xy-node-color': '#212121',
      '--xy-edge-stroke': '#8a8a93',
    },
  },
  dark: {
    tokens: {
      mode: 'dark', background: '#000000', surface: '#121212', bar: '#121212', text: '#ffffff', quiet: '#b8b8b8', accent: '#90caf9', accentText: '#1b1b1b', second: '#ce93d8',
      line: '#2f2f2f', success: '#66bb6a', warning: '#ffa726', danger: '#f44336', ...shared,
    },
    options: { palette: { mode: 'dark' } },
    // flexlayout's dark.css, over the light.css every layout loads
    layout: {
      '--flexlayout-color-text': '#eeeeee',
      '--flexlayout-color-background': '#000000',
      '--flexlayout-color-base': '#000000',
      '--flexlayout-color-1': '#121212',
      '--flexlayout-color-2': '#1a1a1a',
      '--flexlayout-color-3': '#262626',
      '--flexlayout-color-4': '#333333',
      '--flexlayout-color-5': '#404040',
      '--flexlayout-color-6': '#4d4d4d',
      '--flexlayout-color-drag1': '#cfe8ff',
      '--flexlayout-color-drag2': '#b7d1b5',
      '--flexlayout-color-drag1-background': 'rgba(128, 128, 128, 0.15)',
      '--flexlayout-color-drag2-background': 'rgba(128, 128, 128, 0.15)',
      '--flexlayout-color-focus': '#93c5fd',
      '--flexlayout-color-tabset-background': '#121212',
      '--flexlayout-color-border-background': '#121212',
      '--flexlayout-color-tab-selected': '#eeeeee',
      '--flexlayout-color-tab-selected-background': '#333333',
      '--flexlayout-color-tab-unselected': '#909090',
      '--flexlayout-color-border-tab-unselected': '#909090',
      '--flexlayout-color-splitter': '#1a1a1a',
      '--flexlayout-color-splitter-drag': '#404040',
      '--flexlayout-color-drag-rect-border': '#333333',
      '--flexlayout-color-drag-rect-background': '#121212',
      '--flexlayout-color-popup-selected-background': '#333333',
      '--flexlayout-color-edge-marker': '#808080',
      '--flexlayout-color-edge-icon': '#eeeeee',
      '--flexlayout-color-toolbar-button-hover': '#333333',
      '--flexlayout-underline': 'transparent',
      '--flexlayout-tab-radius': '3px',
    },
    flow: {
      '--xy-background-color': '#141414',
      '--xy-node-background-color': '#1e1e1e',
      '--xy-node-color': '#f8f8f8',
      '--xy-edge-stroke': '#6e6e6e',
    },
  },
}
