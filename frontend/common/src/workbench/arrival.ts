// What a tab opens once it has switched to another tenant (forge 79c-1): a
// switch loads the page again, so the link waits in this tab's own storage,
// with the tenant it is of, and is taken once. It is never in the page's
// address, which a browser keeps and people copy.

export interface Arrival {
  tenant: string
  link?: string // a workbench: link
  read?: string // a notification, read by opening it
}

const key = 'workbench.arrival'

export function leaveArrival(storage: Pick<Storage, 'setItem'>, a: Arrival) {
  try {
    storage.setItem(key, JSON.stringify(a))
  } catch {
    // storage unavailable: the tenant opens, and the link does not
  }
}

// What was left for this tenant; anything left for another is dropped
export function takeArrival(storage: Pick<Storage, 'getItem' | 'removeItem'>, tenant: string | undefined): Arrival | undefined {
  try {
    const raw = storage.getItem(key)
    if (!raw) return undefined
    storage.removeItem(key)
    const a = JSON.parse(raw) as Arrival
    return a.tenant === tenant ? a : undefined
  } catch {
    return undefined
  }
}
