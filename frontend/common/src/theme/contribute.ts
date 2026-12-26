import { extensions } from '../workbench/extensions/index.ts'
import { flowVars, layoutVars } from './derive.ts'
import { appThemes, flowThemes, layoutThemes, type AppTheme } from './points.ts'

// Contributes a theme to all three points: the layouts' and flows' variables
// are worked out from its tokens, with layout and flow over them. Returns a
// function that takes it out again.
export function contributeTheme(theme: AppTheme, own: { layout?: Record<string, string>; flow?: Record<string, string> } = {}): () => void {
  const { id, source, order, title, owner, tokens } = theme
  const surface = { id, source, order, title, owner, mode: tokens.mode }
  const undo = [
    extensions.contribute(appThemes, theme),
    extensions.contribute(layoutThemes, { ...surface, vars: { ...layoutVars(tokens), ...own.layout } }),
    extensions.contribute(flowThemes, { ...surface, vars: { ...flowVars(tokens), ...own.flow } }),
  ]
  return () => undo.forEach((u) => u())
}
