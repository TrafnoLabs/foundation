// The theme the page is drawn in, for what is outside React (mermaid)

import type { Look } from './look.ts'

const listeners = new Set<() => void>()
type Drawn = Pick<Look, 'id' | 'tokens'>

let now: Drawn | undefined

export const paintedLook = () => now

export function painted(look: Drawn) {
  if (now?.id === look.id && now.tokens === look.tokens) return
  now = look
  for (const l of listeners) l()
}

export function onPainted(l: () => void) {
  listeners.add(l)
}
