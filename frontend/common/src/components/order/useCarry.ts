// The handlers of rows carried onto an item of another list (forge 7s-5):
// carryOf for the row picked up, useCatch for the items that may take it.

import { useState, type DragEvent, type HTMLAttributes } from 'react'
import { carriedLabel, pickUp, putDown, takes, type Carried } from './carry.ts'

const TYPE = 'application/x-axiom-carry'

type Handlers = Omit<HTMLAttributes<HTMLElement>, 'color'>

// A finger scrolls and long presses: what it wants is in the row's menu
const byMouse = () => !matchMedia('(hover: none)').matches

// what gives what the row carries when it is picked up
export function carryOf(what: () => Carried, noun?: { one?: string; many?: string }): Pick<Handlers, 'draggable' | 'onDragStart'> {
  return {
    draggable: byMouse(),
    onDragStart: (e) => {
      // a link, a picture or marked text in the row is dragged as ever
      if (e.target !== e.currentTarget) return
      const c = what()
      pickUp(c)
      e.dataTransfer.effectAllowed = 'move'
      e.dataTransfer.setData(TYPE, c.as)
      const label = document.createElement('div')
      label.textContent = carriedLabel(c.ids.length, noun)
      const look = getComputedStyle(document.body)
      Object.assign(label.style, {
        position: 'fixed', top: '-100px', left: '0', padding: '6px 12px', borderRadius: '16px', border: '1px solid currentColor',
        font: look.font, color: look.color, background: look.backgroundColor, whiteSpace: 'nowrap',
      })
      document.body.append(label)
      e.dataTransfer.setDragImage(label, -12, -4)
      // the browser takes its picture of it as this event ends
      setTimeout(() => label.remove())
      // on the row itself: it may have left the list before it is put down
      e.currentTarget.addEventListener('dragend', putDown, { once: true })
    },
  }
}

export function useCatch(drop: (id: string, c: Carried) => void) {
  const [over, setOver] = useState('')
  // The handlers and look of an item: those it has already are asked when
  // what is dragged is not for it
  const on = (id: string, accepts: string | undefined, had: Handlers = {}): Handlers & { 'data-catch'?: true } => {
    if (!accepts) return had
    return {
      ...had,
      'data-catch': over === id ? true : undefined,
      style: { ...had.style, ...(over === id ? { outline: '2px solid currentColor', outlineOffset: -2 } : {}) },
      onDragOver: (e: DragEvent<HTMLElement>) => {
        if (!takes(accepts)) return had.onDragOver?.(e)
        e.preventDefault()
        e.stopPropagation()
        e.dataTransfer.dropEffect = 'move'
        if (over !== id) setOver(id)
      },
      onDragLeave: (e) => {
        if (!e.currentTarget.contains(e.relatedTarget as Node | null)) setOver((o) => (o === id ? '' : o))
        had.onDragLeave?.(e)
      },
      onDrop: (e) => {
        const c = takes(accepts)
        setOver('')
        if (!c) return had.onDrop?.(e)
        e.preventDefault()
        e.stopPropagation()
        putDown()
        drop(id, c)
        c.taken?.()
      },
    }
  }
  return on
}
