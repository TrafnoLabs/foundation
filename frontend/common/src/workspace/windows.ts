// The other windows showing this window's workspace (forge 16b question 9).
// Each window is present in ws_<userId>.<workspaceId> (presence the server
// keeps private to that person), so a window opening a workspace another
// window already shows asks the person what this one does:
//   - Live follow: it saves its changes and takes the others' as they come,
//     so both windows show the same layout;
//   - Don't save this window: it neither saves nor follows; the other
//     window keeps the workspace.
// A window alone on its workspace saves and follows. The choice lasts for
// the tab (sessionStorage), per workspace. windowsModel.ts decides; this
// joins it to the live connection and the session.
import { useSyncExternalStore } from 'react'
import { live } from '../live/index.ts'
import type { PresentUser } from '../live/usePresence.ts'
import { session } from '../session/session.ts'
import { log } from '../logging/Logger.ts'
import { WorkspaceWindows, type WindowChoice, type WindowsState } from './windowsModel.ts'

const winLog = log.In('workspace').Tags('windows')

function who(): string | undefined {
  const account = session.get().account
  return account ? `${account.tenantId}.${account.user.id}` : undefined
}
const choiceKey = (ws: string) => `workspace.window.${who() ?? 'local'}.${ws}`

function storedChoice(ws: string): WindowChoice | undefined {
  try {
    const v = sessionStorage.getItem(choiceKey(ws))
    return v === 'follow' || v === 'unsaved' ? v : undefined
  } catch {
    return undefined
  }
}

function storeChoice(ws: string, choice: WindowChoice | undefined) {
  try {
    if (choice) sessionStorage.setItem(choiceKey(ws), choice)
    else sessionStorage.removeItem(choiceKey(ws))
  } catch {
    // the choice is asked again after a reload
  }
}

// The presence object of one of the signed-in person's workspaces
export function windowsObject(ws: string): string | undefined {
  const account = session.get().account
  return account ? `ws_${account.user.id}.${ws}` : undefined
}

export const workspaceWindows = new WorkspaceWindows({
  object: windowsObject,
  join: (object, seen, failed) => {
    const held = live.holdPresence(object, {})
    const unsubscribe = live.subscribe('live.presence', { object }, {
      onSnapshot: (data) => seen((data as PresentUser[]) ?? []),
      onChange: (delta) => seen((delta as { value?: PresentUser[] }).value ?? []),
      onError: (err) => {
        winLog.fromError(err).warn('cannot follow the windows on this workspace')
        failed(err)
      },
    })
    return () => {
      unsubscribe()
      held.release()
    }
  },
  isMine: (connection) => live.isMine(connection),
  storedChoice,
  storeChoice,
})

export function useWorkspaceWindows(): WindowsState {
  return useSyncExternalStore(workspaceWindows.subscribe, workspaceWindows.get)
}
