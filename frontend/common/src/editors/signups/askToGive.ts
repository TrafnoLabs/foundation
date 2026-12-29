import { useSyncExternalStore } from 'react'
import type { EditorRegistry } from '../../pages/workbench/EditorRegistry.ts'
import { SignUpsObject } from './SignUpsObject.ts'

// Whom to give a place, asked for from elsewhere in Axiom, such as the list
// of people waiting for a trial (forge 88k-2)
export interface GiveAsk {
  email: string
  name: string
  bundle?: string
  onGiven?: () => void | Promise<void>
}

let ask: GiveAsk | undefined
const listeners = new Set<() => void>()

function set(next: GiveAsk | undefined) {
  ask = next
  for (const l of listeners) l()
}

/**
 * Opens Sign-ups with its Give a place dialog filled in. Nothing is given or
 * sent until the person presses the button there.
 */
export function askToGive(registry: Pick<EditorRegistry, 'edit'>, who: GiveAsk) {
  set(who)
  registry.edit(new SignUpsObject())
}

// The Sign-ups editor's: what was asked, until it is answered or put away
export const giveAsk = {
  use: () =>
    useSyncExternalStore(
      (l) => {
        listeners.add(l)
        return () => listeners.delete(l)
      },
      () => ask,
    ),
  done: () => set(undefined),
}
