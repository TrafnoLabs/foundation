// What the tab hosting a UI session offers its renderers: everyone present
// in the tab's object, and this window's presence state there (merged), so
// a graph can show who has selected what.

import { createContext, useContext } from 'react'
import type { PresentUser } from '../live/usePresence.ts'
import type { EditorRegistry } from '../pages/workbench/EditorRegistry.ts'

// AppPreviewOf is a branch of an app to look at
export interface AppPreviewOf {
  app: string
  branch: string
  route?: string
}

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
  // and, when they can be listed, Your changes (forge 97c-2)
  changing?: { on: boolean; set(on: boolean): void; list?(): void }
  // Copies what the tab shows into another tenant of the person's (forge
  // 79c-3), where it is something that can be and they have another
  copy?(): void
  // Shows a branch of the app beside it, as app.preview asks (forge 97c-2);
  // undefined ends it. A tab that cannot has none.
  preview?(shown: AppPreviewOf | undefined): void
  // The page only shows how an app will be (forge 97c-2): what acts by
  // itself, without a handler of the page, does nothing in it
  dry?: boolean
}

export const UiHostContext = createContext<UiHost>({ others: [], setPresence: () => {} })

export function useUiHost(): UiHost {
  return useContext(UiHostContext)
}
