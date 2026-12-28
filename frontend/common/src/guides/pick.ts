// Pick (forge 170k-6): the Lesson editor's way to fill a step's anchor by
// clicking the place in the workbench. While picking, the anchored element
// under the pointer is outlined; the next click is taken (not passed on)
// and gives its anchor, a tab button gives tab:<kind>, Escape gives none.

import { TabNode } from 'flexlayout-react'
import { layoutModel } from './layouts.ts'
import { startPointing } from './pointer.ts'

// anchorAt names the anchor of an element: its data-guide, else the main
// layout's tab whose button it is
export function anchorAt(el: Element | null): { anchor: string; element: Element } | undefined {
  if (!el) return undefined
  const marked = el.closest('[data-guide]')
  if (marked) return { anchor: marked.getAttribute('data-guide')!, element: marked }
  const button = el.closest('[data-layout-path]')
  const path = button?.getAttribute('data-layout-path')
  const model = layoutModel()
  if (!button || !path || !model) return undefined
  const content = path.replace(/\/tb(\d+)$/, '/t$1')
  let hit: TabNode | undefined
  model.visitNodes((n) => {
    if (!hit && n instanceof TabNode && n.getPath() === content) hit = n
  })
  return hit ? { anchor: `tab:${hit.getComponent() ?? hit.getId()}`, element: button } : undefined
}

let cancelCurrent: (() => void) | undefined

// pickAnchor waits for the author to click an anchored place
export function pickAnchor(): Promise<string | undefined> {
  cancelCurrent?.()
  return new Promise((resolve) => {
    const finish = (v: string | undefined) => {
      stop()
      cancelCurrent = undefined
      resolve(v)
    }
    const stop = startPointing<string>({
      at: (el) => {
        const a = anchorAt(el)
        return a && { value: a.anchor, label: a.anchor, rects: () => [a.element.getBoundingClientRect()] }
      },
      takes: (el) => !el.closest('[data-guide-recorder="ignore"]'),
      pressed: (place) => finish(place?.value),
      cancelled: () => finish(undefined),
    })
    cancelCurrent = () => finish(undefined)
  })
}
