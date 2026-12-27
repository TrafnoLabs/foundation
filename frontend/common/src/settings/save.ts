// Saves a setting at once, for a control outside Settings (a theme, a
// switch): the merge patch goes onto the section as it is now, again when
// somebody changed it meanwhile.

import { Config, type Scope } from '../services/Config.ts'
import { configStore } from './configStore.ts'

export async function saveSetting(section: string, patch: Record<string, unknown>, scope: Scope = 'user'): Promise<void> {
  for (let attempt = 0; ; attempt++) {
    const view = await Config.get({ section, scope })
    try {
      const saved = await Config.set({ section, scope, patch, revision: view.revision })
      if (saved.errors?.length) throw new Error(saved.errors[0].message)
      configStore.put(saved)
      if (scope !== 'user') await configStore.refresh(section, 'user')
      return
    } catch (err) {
      if (attempt > 1 || (err as { status?: number }).status !== 409) throw err
    }
  }
}
