// Asks Account to show one of its tabs, for a link that leads there. The
// request waits until the editor is there, even when its tab is new.
export type AccountTab = 'profile' | 'time' | 'security' | 'tenants' | 'ai'

const tabs: AccountTab[] = ['profile', 'time', 'security', 'tenants', 'ai']
let pending: AccountTab | undefined
const listeners = new Set<(tab: AccountTab) => void>()

export function showAccountTab(name: string) {
  const tab = tabs.find((t) => t === name)
  if (!tab) return
  if (listeners.size === 0) pending = tab
  for (const listener of listeners) listener(tab)
}

export function onShowAccountTab(listener: (tab: AccountTab) => void): () => void {
  listeners.add(listener)
  if (pending !== undefined) listener(pending)
  pending = undefined
  return () => listeners.delete(listener)
}
