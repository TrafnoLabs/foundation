// Where each person is in a workbook, told through the room's awareness:
// the sheet, what they have selected, and what they are typing.

import { useEffect, useState } from 'react'
import type { Awareness } from 'y-protocols/awareness'
import type { SheetController } from '../../sheets/controller.ts'
import type { LocalUser } from '../markdown/collab/localUser.ts'
import type { PeerPlace } from './paint.ts'

interface Told {
  sheet: string
  how: 'cells' | 'rows' | 'cols'
  active: [string, string] // column, row, by id: they stay right as rows come and go
  anchor: [string, string]
  focus: [string, string]
  typing?: string
}

export function told(c: SheetController): Told {
  const { how, active, anchor, focus } = c.selection
  const e = c.editing
  if (e) return { sheet: e.at.sheet, how: 'cells', active: [e.at.col, e.at.row], anchor: [e.at.col, e.at.row], focus: [e.at.col, e.at.row], typing: e.text.slice(0, 200) }
  return { sheet: c.sheet, how, active: [active.col, active.row], anchor: [anchor.col, anchor.row], focus: [focus.col, focus.row] }
}

// Somebody's place on this screen; none when what they told is not here (yet)
export function placeOf(c: SheetController, t: unknown, user: LocalUser): PeerPlace | undefined {
  const x = t as Partial<Told> | undefined
  const l = typeof x?.sheet === 'string' ? c.w.layout(x.sheet) : undefined
  if (!l || !x) return undefined
  const spot = (p: unknown) => {
    if (!Array.isArray(p)) return undefined
    const [at, row] = [l.colAt.get(String(p[0])), l.rowAt.get(String(p[1]))]
    return at === undefined || row === undefined ? undefined : { c: at, r: row }
  }
  const active = spot(x.active)
  if (!active) return undefined
  const [a, b] = [spot(x.anchor) ?? active, spot(x.focus) ?? active]
  return {
    name: user.name, colour: user.color, active,
    range: {
      sheet: x.sheet!,
      col0: x.how === 'rows' ? 0 : Math.min(a.c, b.c), col1: x.how === 'rows' ? l.cols.length - 1 : Math.max(a.c, b.c),
      row0: x.how === 'cols' ? 0 : Math.min(a.r, b.r), row1: x.how === 'cols' ? l.rows.length - 1 : Math.max(a.r, b.r),
    },
    ...(typeof x.typing === 'string' ? { text: x.typing.slice(0, 200).replaceAll('\n', ' ') } : {}),
  }
}

export function useOthers(c: SheetController, awareness: Awareness, loaded: boolean): PeerPlace[] {
  const [peers, setPeers] = useState<PeerPlace[]>([])
  useEffect(() => {
    if (!loaded) return
    let before = ''
    let timer: ReturnType<typeof setTimeout> | undefined
    // At most twenty times a second, the last always told
    const tell = () => {
      timer ??= setTimeout(() => {
        timer = undefined
        const now = told(c)
        const key = JSON.stringify(now)
        if (key === before || !awareness.getLocalState()) return
        before = key
        awareness.setLocalStateField('sheet', now)
      }, 50)
    }
    const read = () => {
      const all: PeerPlace[] = []
      awareness.getStates().forEach((state, id) => {
        const user = state.user as LocalUser | undefined
        const place = id !== awareness.clientID && user ? placeOf(c, state.sheet, user) : undefined
        if (place) all.push(place)
      })
      setPeers((old) => (JSON.stringify(old) === JSON.stringify(all) ? old : all))
    }
    tell()
    read()
    const off = c.subscribe(tell)
    const offBook = c.w.onChange((x) => (x.layout.size || x.sheets) && read())
    const changed = () => {
      // after a lost connection one's own place is told again
      if (awareness.getLocalState() && !awareness.getLocalState()!.sheet) {
        before = ''
        tell()
      }
      read()
    }
    awareness.on('change', changed)
    return () => {
      off()
      offBook()
      awareness.off('change', changed)
      clearTimeout(timer)
    }
  }, [c, awareness, loaded])
  return peers
}
