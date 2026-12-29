// The three things a theme can draw, chosen separately (forge 82,
// documentation/Themes.md): the app (MUI and the editors that follow it),
// the layouts (flexlayout: tabs and borders) and the flows (React Flow
// canvases). A theme is plain data; an app contributes its own.

import type { ThemeOptions } from '@mui/material'
import { defineExtensionPoint, type Contribution } from '../workbench/extensions/index.ts'
import type { EditorRegistry } from '../pages/workbench/EditorRegistry.ts'
import type { SyntaxColors } from './syntax.ts'
import type { Mode, ThemeTokens } from './tokens.ts'

export interface AppTheme extends Contribution {
  title: string
  description?: string
  tokens: ThemeTokens
  syntax?: SyntaxColors // the colours of code; worked out from the tokens when left out
  options?: ThemeOptions // MUI's, in place of those worked out from the tokens
  tweak?: ThemeOptions // merged over them
  fonts?: readonly string[] // font ids the tweak uses, loaded with the tokens' own
  owner?: 'mine' | 'team' // a theme somebody made (features/ui/themes)
}

// flexlayout's --flexlayout-* variables, or React Flow's --xy-* ones
export interface SurfaceTheme extends Contribution {
  title: string
  mode: Mode
  vars: Record<string, string>
  owner?: 'mine' | 'team'
}

export const appThemes = defineExtensionPoint<AppTheme>('theme.app', 'Themes for pages, editors and dialogs')
export const layoutThemes = defineExtensionPoint<SurfaceTheme>('theme.layout', 'Themes for tabs and borders, in every nested layout')
export const flowThemes = defineExtensionPoint<SurfaceTheme>('theme.flow', 'Themes for blueprint and diagram canvases')

// The app's editor of themes people make (Forge's), offered by the picker.
export interface ThemeEditorContribution extends Contribution {
  // A made theme by its id, or a new one from another's tokens
  open: (registry: EditorRegistry, what: { id: string } | { from: { title: string; tokens: ThemeTokens } } | undefined) => void
}

export const themeEditors = defineExtensionPoint<ThemeEditorContribution>('theme.editor', 'The editor of themes people make')
