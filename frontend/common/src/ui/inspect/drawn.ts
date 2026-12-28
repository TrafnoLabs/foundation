// Which node drew an element, while its page is inspected (forge 97c-1).
// Each node's fragment has a ref, and React names on every element the
// fragments it is a first child of (reactFragments), so nothing is put
// around a node to find it again: that would draw the page anew, and lose
// what was typed and how far it was scrolled.

import type { FragmentInstance } from 'react'
import type { UiSession } from '../UiSession.ts'

export interface Drawn {
  session: UiSession
  path: string[]
  fragment: FragmentInstance
}

const drawn = new WeakMap<object, Drawn>()

// drawnBy is the ref of the node's fragment
export function drawnBy(session: UiSession, path: string[]) {
  return (fragment: FragmentInstance | null) => {
    if (!fragment) return
    drawn.set(fragment, { session, path, fragment })
    return () => {
      drawn.delete(fragment)
    }
  }
}

// The innermost node of the session among those an element is drawn by itself
function own(el: Element, session: UiSession): Drawn | undefined {
  let best: Drawn | undefined
  for (const f of (el as Element & { reactFragments?: Set<object> }).reactFragments ?? []) {
    const d = drawn.get(f)
    if (d?.session === session && (!best || d.path.length > best.path.length)) best = d
  }
  return best
}

// nodeAt is the innermost node of the session an element is part of
export function nodeAt(session: UiSession, el: Element): Drawn | undefined {
  for (let at: Element | null = el; at; at = at.parentElement) {
    const d = own(at, session)
    if (d) return d
  }
  return undefined
}

// Whether an element is of a layer over the page (a dialog, a menu) that
// holds something the session drew, though not where the element is: its
// backdrop
export function overlayOf(session: UiSession, el: Element): boolean {
  const layer = el.closest('body > *')
  if (!layer || layer.id === 'root') return false
  return [layer, ...layer.querySelectorAll('*')].some((e) => own(e, session))
}
