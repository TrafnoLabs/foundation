// Draws a part of the sheet again only when what it shows is something else,
// and not at every key: a toolbar takes longer to draw than a key may.

import { useRef, useSyncExternalStore } from 'react'
import type { SheetController } from '../../sheets/controller.ts'

export function useShown(c: SheetController, shown: () => unknown) {
  // worked out once for each change, though React asks several times
  const last = useRef<{ c: SheetController; at: unknown; key: string }>(undefined)
  useSyncExternalStore(c.subscribe, () => {
    const at = c.snapshot()
    if (last.current?.c !== c || last.current.at !== at) last.current = { c, at, key: JSON.stringify(shown()) ?? '' }
    return last.current.key
  })
}
