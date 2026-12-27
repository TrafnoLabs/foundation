// The live connections this window has had (forge 099-061). A connection
// that ended may stay in presence for a moment, or for 30 seconds when its
// server was stopped, and is this window's own rather than another one. The
// page leaves the ids in sessionStorage as it goes, for the page a reload or
// a new sign-in puts in its place, which takes them out at once: so a
// duplicated browser tab, which starts with a copy of sessionStorage while
// the first one lives, gets none of them and counts as another window.
// Kept free of the DOM's globals but the storage it is given, so
// `node --test` runs its tests.

type Store = Pick<Storage, 'getItem' | 'setItem' | 'removeItem'>

const key = 'axiom.live.left'
const kept = 20 // reloads and reconnects within the time an entry may last

export class OwnConnections {
  private ids: string[] = []
  private readonly store: () => Store

  constructor(store: () => Store = () => sessionStorage) {
    this.store = store
    this.take()
  }

  has(connection: string | undefined): boolean {
    return !!connection && this.ids.includes(connection)
  }

  add(connection: string) {
    if (!this.has(connection)) this.ids = [...this.ids, connection].slice(-kept)
  }

  // The page is going away
  leave() {
    try {
      this.store().setItem(key, JSON.stringify(this.ids))
    } catch {
      // storage is off: a leftover counts as another window until it is gone
    }
  }

  // Takes what the page before this one left; also when a page the browser
  // had put aside is shown again
  take() {
    try {
      const left: unknown = JSON.parse(this.store().getItem(key) ?? '[]')
      this.store().removeItem(key)
      if (Array.isArray(left)) for (const id of left) if (typeof id === 'string') this.add(id)
    } catch {
      // as above
    }
  }
}
