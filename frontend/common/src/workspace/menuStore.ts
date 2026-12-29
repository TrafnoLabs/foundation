// How the main menu is shown in the workspace this tab shows (forge 89a):
// collapsed or not, and which sections are open, kept by the workspace
// (workspace.menu) so a switch, another browser and Duplicate bring it
// along. A window told Don't save this window keeps its own and neither
// saves nor follows, as with its layout. The view open in the menu's place
// is this browser's alone, and a switch closes it.

import { useEffect, useRef, useState } from 'react'
import { live } from '../live/index.ts'
import { log } from '../logging/Logger.ts'
import { changed, isOpen, releaseOf, type MenuState } from './menuModel.ts'
import { useWorkspaceWindows } from './windows.ts'
import { useWorkspace } from './workspaceStore.ts'

const menuLog = log.In('workspace').Tags('menu')
const storageKey = 'workbench.menu'

// The version of Axiom this page runs: what is open is kept for it alone
const release = releaseOf(document)

// A side view shown in the menu's place, at a place inside it
export interface OpenView {
  id: string
  at?: string
  title?: string // a favorite's, for a place inside the view
}

// What this browser keeps: the menu as it last was, to draw it right before
// the workspaces arrive, and the open view
interface Kept {
  workspace?: string
  menu: MenuState
  view?: OpenView
}

function readKept(): Kept {
  try {
    const v = JSON.parse(localStorage.getItem(storageKey) ?? 'null') as Partial<Kept> | null
    return v && typeof v === 'object' && v.menu && typeof v.menu === 'object' ? (v as Kept) : { menu: {} }
  } catch {
    return { menu: {} }
  }
}

export function useMenuState() {
  const { current } = useWorkspace()
  const { mode } = useWorkspaceWindows()
  const [kept, setKept] = useState(readKept)
  const sending = useRef(0) // changes not answered yet: what the list has is behind this window
  const id = current?.id
  const saved = current?.menu as MenuState | undefined

  useEffect(() => {
    if (!id) return
    setKept((k) => {
      if (k.workspace !== id) return { workspace: id, menu: saved ?? {} }
      return saved && mode !== 'unsaved' && sending.current === 0 ? { ...k, menu: saved } : k
    })
  }, [id, saved, mode])

  useEffect(() => {
    try {
      localStorage.setItem(storageKey, JSON.stringify(kept))
    } catch {
      // only the first drawing after a load misses it
    }
  }, [kept])

  // Shown at once; only what is named changes
  const change = (patch: Pick<MenuState, 'collapsed' | 'open'>) => {
    setKept((k) => ({ ...k, menu: changed(k.menu, release, patch) }))
    if (!id || mode === 'unsaved') return
    sending.current++
    live
      .command('workspace.menu', id, { ...patch, ...(release ? { release } : {}) })
      .catch((err) => menuLog.fromError(err).With('workspace', id).warn('cannot save how the menu is shown'))
      .finally(() => {
        sending.current--
      })
  }
  const setView = (view: OpenView | undefined) => setKept((k) => ({ ...k, view }))
  return { collapsed: !!kept.menu.collapsed, open: (section: string) => isOpen(kept.menu, release, section), view: kept.view, ready: !!id && kept.workspace === id, change, setView }
}
