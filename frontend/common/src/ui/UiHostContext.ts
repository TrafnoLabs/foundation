// What the tab hosting a UI session offers its renderers: everyone present
// in the tab's object, and this window's presence state there (merged), so
// a graph can show who has selected what.

import { createContext, useContext } from 'react'
import type { PresentUser } from '../live/usePresence.ts'
import type { EditorRegistry } from '../pages/workbench/EditorRegistry.ts'

export interface UiHost {
  others: PresentUser[]
  setPresence(state: Record<string, unknown>): void
  // The workbench's editors, for a renderer that opens one (chat.sources, forge 15b)
  registry?: EditorRegistry
  // The tenant the page runs in when not the user's own (forge 68f-2), for
  // a renderer that opens a document there
  tenant?: string
  // The tab's lower right corner, over what scrolls, where mui.corner draws
  // what it holds (forge 74g-3); null until the tab is drawn
  corner?: HTMLElement | null
  // Change this app (forge 97c-1), where its viewer may: what app.menu shows
  changing?: { on: boolean; set(on: boolean): void }
}

export const UiHostContext = createContext<UiHost>({ others: [], setPresence: () => {} })

export function useUiHost(): UiHost {
  return useContext(UiHostContext)
}
