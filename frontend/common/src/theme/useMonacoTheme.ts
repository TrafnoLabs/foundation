// Monaco's theme from ours. Every Monaco editor on the page shares one, and it
// takes plain colours, not variables, so it is defined again per theme. Import
// this only where Monaco is already loaded.

import * as monaco from 'monaco-editor'
import { useTheme } from '@mui/material'
import { complete } from './derive.ts'
import { mix } from './color.ts'
import type { Look } from './look.ts'
import { monacoRules } from './monacoRules.ts'

const defined = new Map<string, string>() // the name → what it was defined from

function define({ id, tokens, syntax }: Look): string {
  const name = `look-${id.replace(/[^a-zA-Z0-9]+/g, '-')}`
  const from = JSON.stringify([tokens, syntax])
  if (defined.get(name) === from) return name
  const t = complete(tokens)
  const pairs = [syntax.keyword, syntax.variable, syntax.name]
  monaco.editor.defineTheme(name, {
    base: t.mode === 'dark' ? 'vs-dark' : 'vs',
    inherit: false, // its own rules colour strings red, in every theme
    rules: monacoRules(syntax, t.text, t.quiet),
    colors: {
      'editor.background': t.surface,
      'editor.foreground': t.text,
      'editorCursor.foreground': t.accent,
      'editor.selectionBackground': mix(t.surface, t.accent, 0.3),
      'editor.inactiveSelectionBackground': mix(t.surface, t.accent, 0.16),
      'editor.lineHighlightBackground': mix(t.surface, t.text, 0.04),
      'editorLineNumber.foreground': mix(t.surface, t.text, 0.5),
      'editorLineNumber.activeForeground': t.text,
      'editorGutter.background': t.surface,
      'editorWidget.background': t.bar,
      'editorWidget.border': t.line,
      'editorSuggestWidget.background': t.surface,
      'editorSuggestWidget.selectedBackground': mix(t.surface, t.accent, 0.2),
      'input.background': t.surface,
      'input.border': t.line,
      focusBorder: t.accent,
      'editorIndentGuide.background1': mix(t.surface, t.text, 0.12),
      'editorIndentGuide.activeBackground1': mix(t.surface, t.text, 0.3),
      // A comparison: what came and what went, in the theme's own two colours
      'diffEditor.insertedLineBackground': `${t.success}1f`,
      'diffEditor.insertedTextBackground': `${t.success}33`,
      'diffEditor.removedLineBackground': `${t.danger}1a`,
      'diffEditor.removedTextBackground': `${t.danger}2e`,
      'editorBracketMatch.background': mix(t.surface, t.accent, 0.2),
      'editorBracketMatch.border': t.accent,
      // Pairs of brackets by how deep they are, and one without its other half
      ...Object.fromEntries([...pairs, ...pairs].map((c, i) => [`editorBracketHighlight.foreground${i + 1}`, c])),
      'editorBracketHighlight.unexpectedBracket.foreground': t.warning,
    },
  })
  defined.set(name, from)
  return name
}

export function useMonacoTheme(): string {
  const theme = useTheme()
  const look = theme.look
  if (!look) return theme.palette.mode === 'dark' ? 'vs-dark' : 'vs'
  return define(look)
}
