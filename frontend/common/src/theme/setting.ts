// Saving a choice of themes (the ui.theme section, features/ui/settings)

import { Config, type Scope } from '../services/Config.ts'
import { configStore } from '../settings/configStore.ts'
import { saveSetting } from '../settings/save.ts'
import type { ThemeChoice } from './resolve.ts'

export const themeSection = 'ui.theme'

// Saved at once: seeing it is the confirmation, and the last one is a click away
export function chooseThemes(patch: Partial<ThemeChoice>, scope: Scope = 'user'): Promise<void> {
  return saveSetting(themeSection, { ...patch }, scope)
}

// Back to what the team chose
export async function resetThemes(scope: Scope): Promise<void> {
  configStore.put(await Config.reset({ section: themeSection, scope }))
  if (scope !== 'user') await configStore.refresh(themeSection, 'user')
}
