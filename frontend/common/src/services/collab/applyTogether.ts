// Many Yjs updates as one change, so that an editor draws what they come to
// once, not every step of it (forge 099-175).

import * as Y from 'yjs'

/**
 * Applies updates to doc in one transaction of origin. One that cannot be
 * read is left out, and told to unreadable.
 */
export function applyTogether(doc: Y.Doc, updates: Uint8Array[], origin: unknown, unreadable: (err: unknown) => void) {
  if (updates.length === 0) return
  Y.transact(
    doc,
    () => {
      for (const update of updates) {
        try {
          Y.applyUpdate(doc, update, origin)
        } catch (err) {
          unreadable(err)
        }
      }
    },
    origin,
    false, // not this person's change
  )
}
