// Pointing at a place on the page (forge 170k-6, 97c-1): while it lasts,
// the place under the pointer is outlined, and a press on it is taken, so
// it never does what it does otherwise, and handed to whoever asked.
// Escape ends it. The Lesson editor picks a step's anchor with it and
// Change this app a thing on an app's page.

export interface Pointed<T> {
  value: T
  rects(): DOMRect[] // where it is now
  label?: string // shown over its outline
}

export interface Pointing<T> {
  // The place an element is part of; undefined for none
  at(el: Element): Pointed<T> | undefined
  // Whether a press there is taken; one that is not does what it always does
  takes(el: Element): boolean
  pressed(place: Pointed<T> | undefined): void
  cancelled(): void
  // Whether the Escape key is meant for it; always when left out
  escapes?(target: Element | null): boolean
  colour?: string
}

const presses = ['pointerup', 'mousedown', 'mouseup', 'dblclick', 'auxclick', 'contextmenu', 'dragstart'] as const

// startPointing begins it and returns what ends it
export function startPointing<T>(p: Pointing<T>): () => void {
  const colour = p.colour ?? '#f9a825'
  const box = document.createElement('div')
  Object.assign(box.style, { position: 'fixed', pointerEvents: 'none', border: `2px solid ${colour}`, borderRadius: '4px', zIndex: '2147483646', display: 'none' })
  const label = document.createElement('div')
  Object.assign(label.style, { position: 'fixed', pointerEvents: 'none', background: colour, color: '#000', font: '12px monospace', padding: '1px 4px', zIndex: '2147483647', display: 'none' })
  box.dataset.pointed = ''
  document.body.append(box, label)

  const outline = (place: Pointed<T> | undefined) => {
    const rects = (place?.rects() ?? []).filter((r) => r.width > 0 && r.height > 0)
    if (!place || !rects.length) {
      box.style.display = label.style.display = 'none'
      return
    }
    const left = Math.min(...rects.map((r) => r.left))
    const top = Math.min(...rects.map((r) => r.top))
    const right = Math.max(...rects.map((r) => r.right))
    const bottom = Math.max(...rects.map((r) => r.bottom))
    Object.assign(box.style, { display: 'block', left: `${left - 2}px`, top: `${top - 2}px`, width: `${right - left}px`, height: `${bottom - top}px` })
    Object.assign(label.style, { display: place.label ? 'block' : 'none', left: `${left}px`, top: `${Math.max(0, top - 18)}px` })
    label.textContent = place.label ?? ''
  }
  const taken = (e: Event): Element | undefined => {
    const el = e.target instanceof Element ? e.target : undefined
    return el && p.takes(el) ? el : undefined
  }
  const swallow = (e: Event) => {
    e.preventDefault()
    e.stopPropagation()
  }
  const move = (e: PointerEvent) => {
    const el = taken(e)
    document.documentElement.style.cursor = el ? 'crosshair' : ''
    outline(el && p.at(el))
  }
  // A finger does not hover: its press outlines what it is on
  const down = (e: PointerEvent) => {
    const el = taken(e)
    if (!el) return
    outline(p.at(el))
    // A finger may be about to scroll the page, which it still can
    if (e.pointerType === 'touch') e.stopPropagation()
    else swallow(e)
  }
  const press = (e: Event) => {
    if (taken(e)) swallow(e)
  }
  const click = (e: MouseEvent) => {
    const el = taken(e)
    if (!el) return
    swallow(e)
    p.pressed(p.at(el))
  }
  const key = (e: KeyboardEvent) => {
    if (e.key !== 'Escape' || (p.escapes && !p.escapes(e.target instanceof Element ? e.target : null))) return
    e.preventDefault()
    e.stopPropagation()
    p.cancelled()
  }
  const gone = () => outline(undefined)
  const style = document.createElement('style')
  style.textContent = '[style*="crosshair"] * { cursor: crosshair !important; }'
  document.head.append(style)
  document.addEventListener('pointermove', move, true)
  document.addEventListener('pointerdown', down, true)
  document.addEventListener('click', click, true)
  document.addEventListener('keydown', key, true)
  document.addEventListener('scroll', gone, true)
  for (const t of presses) document.addEventListener(t, press, true)
  return () => {
    document.removeEventListener('pointermove', move, true)
    document.removeEventListener('pointerdown', down, true)
    document.removeEventListener('click', click, true)
    document.removeEventListener('keydown', key, true)
    document.removeEventListener('scroll', gone, true)
    for (const t of presses) document.removeEventListener(t, press, true)
    document.documentElement.style.cursor = ''
    box.remove()
    label.remove()
    style.remove()
  }
}
