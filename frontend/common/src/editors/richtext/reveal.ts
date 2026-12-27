// Asks a page's document to show a passage (forge 81c-1): a citation opens
// the app that holds the page, then the words are looked for in its document
// once it is there, even when its tab is new. One waits per page, the last.

const pending = new Map<string, string>() // the passage's first words, by page
const listeners = new Set<() => void>()

export function revealPassage(page: string, words: string) {
  if (!page || !words.trim()) return
  pending.set(page, words)
  for (const listener of listeners) listener()
}

// The words waited for in the page, which are then forgotten
export function takePassage(page: string): string | undefined {
  const words = pending.get(page)
  pending.delete(page)
  for (const listener of listeners) listener()
  return words
}

export function hasPassage(page: string | undefined): boolean {
  return !!page && pending.has(page)
}

export function subscribePassages(listener: () => void): () => void {
  listeners.add(listener)
  return () => listeners.delete(listener)
}
