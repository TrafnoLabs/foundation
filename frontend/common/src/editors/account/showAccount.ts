// Asks the Account editor for one of its tabs, from a link such as
// workbench:account/ai. The request waits until the editor is there, even
// when its tab is new.

let pending: string | undefined
const listeners = new Set<(tab: string) => void>()

export function showAccount(tab: string) {
  if (listeners.size === 0) pending = tab
  for (const listener of listeners) listener(tab)
}

export function onShowAccount(listener: (tab: string) => void): () => void {
  listeners.add(listener)
  if (pending !== undefined) listener(pending)
  pending = undefined
  return () => listeners.delete(listener)
}
