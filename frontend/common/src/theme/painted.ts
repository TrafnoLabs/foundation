// The theme the page is drawn in, for what is outside React (mermaid)

import type { Look } from './look.ts'

const listeners = new Set<() => void>()
let now: Look | undefined

export const paintedLook = () => now

export function painted(look: Look) {
  if (now?.id === look.id && now.tokens === look.tokens) return
  now = look
  for (const l of listeners) l()
}

export function onPainted(l: () => void) {
  listeners.add(l)
}
