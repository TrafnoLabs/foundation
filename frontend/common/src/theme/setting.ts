// Saving a choice of themes: for the workspace this tab shows
// (workspace.theme, forge 82j), or in the ui.theme section
// (features/ui/settings), which workspaces without their own follow

import { Config, type Scope } from '../services/Config.ts'
import { live } from '../live/index.ts'
import { configStore } from '../settings/configStore.ts'
import { saveSetting } from '../settings/save.ts'
import { workspaces } from '../workspace/workspaceStore.ts'
import type { ThemeChoice } from './resolve.ts'

export const themeSection = 'ui.theme'

export type ThemePlace = Scope | 'workspace'

// Saved at once: seeing it is the confirmation, and the last one is a click away
export async function chooseThemes(patch: Partial<ThemeChoice>, place: ThemePlace = 'workspace'): Promise<void> {
  const here = workspaces.get().current?.id
  if (place === 'workspace' && here) await live.command('workspace.theme', here, { ...patch })
  else await saveSetting(themeSection, { ...patch }, place === 'workspace' ? 'user' : place)
}

// Back to what is seen without a choice there
export async function resetThemes(scope: ThemePlace): Promise<void> {
  if (scope === 'workspace') {
    const here = workspaces.get().current?.id
    if (here) await live.command('workspace.theme', here, { app: '', layout: '', flow: '' })
    return
  }
  configStore.put(await Config.reset({ section: themeSection, scope }))
  if (scope !== 'user') await configStore.refresh(themeSection, 'user')
}
