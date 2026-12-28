// What a spreadsheet's editor is to show once it has the workbook: the lines
// a citation names, or what did not come through of the file it was made
// from. It waits here until the editor asks, even when the tab is new.

import type { Left } from '../../sheets/book.ts'

export interface Arrival {
  lines?: [number, number] // of the workbook's text, from 1
  left?: Left[]
}

const waiting = new Map<string, Arrival>() // by collaboration room
const listeners = new Set<() => void>()

export function arrive(fileId: string, what: Arrival) {
  waiting.set(fileId, { ...waiting.get(fileId), ...what })
  for (const f of listeners) f()
}

export function takeArrival(fileId: string): Arrival | undefined {
  const a = waiting.get(fileId)
  waiting.delete(fileId)
  return a
}

export function onArrival(f: () => void): () => void {
  listeners.add(f)
  return () => listeners.delete(f)
}
