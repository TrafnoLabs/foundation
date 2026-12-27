// What a browser answers a room that asks for its document (forge 81e-1).
// The room cannot read Yjs updates, so it takes whatever comes for an edit
// by whoever sent it: one that has nothing the room lacks says so with an
// empty update, and somebody who only reads is not counted as writing.

import * as Y from 'yjs'

/** A Yjs update with nothing in it. */
const nothing = new Uint8Array([0, 0])

/**
 * The update that gives a room what doc has. known is every update that went
 * through the room since this browser joined it, both ways; vector is the
 * room's state vector.
 */
export function answerFor(doc: Y.Doc, vector: Uint8Array, known: Uint8Array[]): Uint8Array {
  const room = new Y.Doc()
  for (const update of known) Y.applyUpdate(room, update)
  const same = Y.equalSnapshots(Y.snapshot(room), Y.snapshot(doc))
  room.destroy()
  return same ? nothing : Y.encodeStateAsUpdate(doc, vector)
}
