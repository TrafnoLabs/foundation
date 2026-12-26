// Rows a person drags into another order (forge 26m-4): the one drag of
// lists such as mui.list and the space tree. A line shows where the row will
// land, Escape drops it nowhere, and it stays where it was put until the
// server's order has it. On a focused row Alt+Up and Alt+Down do the same.
// Touch has a long press for the row's menu, which offers moving up and down
// instead (moveBy).

import { useEffect, useState, type DragEvent, type HTMLAttributes, type KeyboardEvent } from 'react'
import { arrange, dropMove, holds, orderKey, ROW_HOLD_MS, stepMove, type OrderedRow, type RowHold, type RowMove } from './rowOrder.ts'

type RowHandlers = Omit<HTMLAttributes<HTMLElement>, 'color'> & { 'data-drop'?: 'above' | 'below' }

// move sends a move; a promise it gives puts the row back when it fails
export function useRowOrder<T extends OrderedRow>(rows: readonly T[], move: (m: RowMove) => unknown) {
  const [hold, setHold] = useState<RowHold>()
  const [dragged, setDragged] = useState<string>()
  const [over, setOver] = useState<{ id: string; below: boolean }>()
  useEffect(() => {
    if (!hold) return
    const t = setTimeout(() => setHold((h) => (h === hold ? undefined : h)), ROW_HOLD_MS)
    return () => clearTimeout(t)
  }, [hold])
  const held = hold && holds(rows, hold, hold.at) ? hold : undefined // the timer above ends it in time
  const shown = arrange(rows, held)

  const send = (m: RowMove | undefined) => {
    if (!m) return
    const group = rows.find((r) => r.id === m.id)?.group ?? ''
    const next: RowHold = { ...m, group, was: orderKey(rows, group), at: Date.now() }
    setHold(next)
    Promise.resolve(move(m)).catch(() => setHold((h) => (h === next ? undefined : h)))
  }
  const moveBy = (id: string, by: -1 | 1) => send(stepMove(shown, id, by))
  const below = (e: DragEvent<HTMLElement>) => {
    const box = e.currentTarget.getBoundingClientRect()
    return e.clientY > box.top + box.height / 2
  }
  const end = () => {
    setDragged(undefined)
    setOver(undefined)
  }
  // The handlers and look of a row; nothing for one that is not moved
  const on = (row: OrderedRow): RowHandlers => {
    if (!row.group) return {}
    const target = over?.id === row.id && dragged !== undefined && dropMove(shown, dragged, row.id, over.below) ? over : undefined
    return {
      // a finger's long press is the menu's: a drag of the browser's own would take it
      draggable: !matchMedia('(hover: none)').matches,
      'aria-keyshortcuts': 'Alt+ArrowUp Alt+ArrowDown',
      'data-drop': target && (target.below ? 'below' : 'above'),
      style: {
        ...(dragged === row.id ? { opacity: 0.5 } : {}),
        ...(target ? { boxShadow: `inset 0 ${target.below ? '-2px' : '2px'} 0 0 currentColor` } : {}),
      },
      onDragStart: (e) => {
        e.stopPropagation()
        e.dataTransfer.effectAllowed = 'move'
        e.dataTransfer.setData('application/x-axiom-row', row.id)
        setDragged(row.id)
      },
      onDragOver: (e) => {
        if (dragged === undefined || shown.find((r) => r.id === dragged)?.group !== row.group) return
        e.preventDefault()
        e.stopPropagation()
        e.dataTransfer.dropEffect = 'move'
        const b = below(e)
        if (over?.id !== row.id || over.below !== b) setOver({ id: row.id, below: b })
      },
      onDrop: (e) => {
        if (dragged === undefined) return
        e.preventDefault()
        e.stopPropagation()
        send(dropMove(shown, dragged, row.id, below(e)))
        end()
      },
      onDragEnd: end,
      onKeyDown: (e: KeyboardEvent) => {
        if (!e.altKey || (e.key !== 'ArrowUp' && e.key !== 'ArrowDown')) return
        e.preventDefault()
        e.stopPropagation()
        moveBy(row.id, e.key === 'ArrowUp' ? -1 : 1)
      },
    }
  }
  return { rows: shown, on, moveBy }
}
