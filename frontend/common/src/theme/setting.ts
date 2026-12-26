// Saving a choice of themes (the ui.theme section, features/ui/settings)

import { Config, type Scope } from '../services/Config.ts'
import { configStore } from '../settings/configStore.ts'
import type { ThemeChoice } from './resolve.ts'

export const themeSection = 'ui.theme'

// Saved at once: seeing it is the confirmation, and the last one is a click away
export async function chooseThemes(patch: Partial<ThemeChoice>, scope: Scope = 'user'): Promise<void> {
  for (let attempt = 0; ; attempt++) {
    const view = await Config.get({ section: themeSection, scope })
    try {
      const saved = await Config.set({ section: themeSection, scope, patch, revision: view.revision })
      if (saved.errors?.length) throw new Error(saved.errors[0].message)
      configStore.put(saved)
      if (scope !== 'user') await configStore.refresh(themeSection, 'user')
      return
    } catch (err) {
      if (attempt > 1 || (err as { status?: number }).status !== 409) throw err
    }
  }
}

// Back to what the team chose
export async function resetThemes(scope: Scope): Promise<void> {
  configStore.put(await Config.reset({ section: themeSection, scope }))
  if (scope !== 'user') await configStore.refresh(themeSection, 'user')
}
