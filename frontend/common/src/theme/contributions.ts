import { lazy } from 'react'
import { configuration } from '../settings/points.ts'
import { extensions } from '../workbench/extensions/index.ts'
import { builtin } from './builtin.ts'
import { appThemes, flowThemes, layoutThemes } from './points.ts'
import { themeSection } from './setting.ts'

// The server declares the section (features/ui/settings/Theme.go) and replaces
// all of this but the editor
extensions.contribute(configuration, {
  id: themeSection, source: 'theme', order: 5, title: 'Theme', category: ['Appearance', 'Theme'], scopes: ['tenant', 'user'],
  schema: { type: 'object', properties: {} }, defaults: {}, version: 1, savesItself: true,
  Editor: lazy(() => import('./ThemeSettings.tsx')),
})

for (const [i, id] of (['light', 'dark'] as const).entries()) {
  const b = builtin[id]
  const at = { id, source: 'theme', order: 10 + i, title: id === 'light' ? 'Light' : 'Dark' }
  extensions.contribute(appThemes, { ...at, tokens: b.tokens, syntax: b.syntax, options: b.options })
  extensions.contribute(layoutThemes, { ...at, mode: id, vars: b.layout })
  extensions.contribute(flowThemes, { ...at, mode: id, vars: b.flow })
}
