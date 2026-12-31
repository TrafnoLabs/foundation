// This window's tag, the end of its UI sessions' ids (forge 099-071): the
// workspace keeps a tab's id, which every window showing the workspace has,
// so without it two windows would run one session. It lives in
// sessionStorage, so a reload keeps it. Kept free of the DOM's globals but
// the storage it is given, so `node --test` runs its tests.

type Store = Pick<Storage, 'getItem' | 'setItem'>

const key = 'axiom.ui.window'

const random = () => Math.random().toString(36).slice(2, 10)

export class WindowTag {
  private tag?: string
  private readonly store: () => Store

  constructor(store: () => Store = () => sessionStorage) {
    this.store = store
  }

  get(): string {
    if (this.tag) return this.tag
    try {
      this.tag = this.store().getItem(key) ?? undefined
    } catch {
      // storage is off: the tag lasts until a reload
    }
    return this.tag || this.set(random())
  }

  // A new tag in place of taken, which another window has too (a duplicated
  // browser tab starts with a copy of sessionStorage); every session of
  // this window that had it gets the same new one
  renew(taken: string): string {
    return this.get() === taken ? this.set(random()) : this.get()
  }

  private set(tag: string): string {
    this.tag = tag
    try {
      this.store().setItem(key, tag)
    } catch {
      // as above
    }
    return tag
  }
}

// This window's, shared by whatever must tell this window from the person's
// others: its UI sessions, and the sound of a phone call (forge 63c-3)
export const windowTag = new WindowTag()
