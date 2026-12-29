// Copy to… (forge 79c-3): which thing the person asked to copy. Whatever
// offers it calls copyTo; CopyToDialog, over the workbench, does the rest.

import { useSyncExternalStore } from 'react'
import type { CopyKind } from '../services/CopyTo.ts'
import { useSession } from '../session/session.ts'
import { thingOf, type Wanted } from './thing.ts'

let wanted: Wanted | undefined
const listeners = new Set<() => void>()

function set(to: Wanted | undefined) {
  wanted = to
  listeners.forEach((l) => l())
}

export const copyTo = (kind: CopyKind, id: string) => set({ kind, id })
export const copyToDone = () => set(undefined)

const subscribe = (l: () => void) => {
  listeners.add(l)
  return () => void listeners.delete(l)
}
export const useWanted = () => useSyncExternalStore(subscribe, () => wanted)

// Whether the person has another tenant to copy to at all
export const useMayCopy = () => (useSession().account?.tenants.length ?? 0) > 1

// What copies the record a page shows, when it is of a kind that is copied
export function useCopyOf(object: string | undefined): (() => void) | undefined {
  const may = useMayCopy()
  const thing = may ? thingOf(object) : undefined
  return thing && (() => copyTo(thing.kind, thing.id))
}
