// Change this app (forge 97c-1): while it is on, what is under the pointer
// in the app is outlined, and pressing it opens what it is for beside the
// app, in place of doing what it does.

import { useEffect, useEffectEvent, type ReactNode } from 'react'
import { Box, Button, Drawer, Stack, Typography } from '@mui/material'
import TouchAppIcon from '@mui/icons-material/TouchApp'
import { startPointing } from '../../guides/pointer.ts'
import type { PointedThing } from '../points.ts'
import type { UiSession } from '../UiSession.ts'
import { nodeAt, overlayOf, type Drawn } from './drawn.ts'
import { placesAt } from './places.ts'

// What is marked so is not the app: pressing it does what it says
const OUTSIDE = '[data-inspect="outside"]'

const words = (s: string) => {
  const v = s.replace(/\s+/g, ' ').trim()
  return v.length > 80 ? `${v.slice(0, 79)}…` : v
}

// usePointing points at things in the page a session drew inside area
export function usePointing(session: UiSession, on: boolean, area: HTMLElement | null, onPointed: (thing: Omit<PointedThing, 'n'>) => void, onLeave: () => void) {
  const pressed = useEffectEvent(onPointed)
  const leave = useEffectEvent(onLeave)
  useEffect(() => {
    if (!on || !area) return
    return startPointing<Drawn & { element: Element }>({
      at: (element) => {
        const node = nodeAt(session, element)
        return node && { value: { ...node, element }, rects: () => node.fragment.getClientRects() }
      },
      takes: (el) => !el.closest(OUTSIDE) && (area.contains(el) || !!nodeAt(session, el) || overlayOf(session, el)),
      pressed: (place) => {
        const tree = session.getState().tree
        if (!place || !tree) return
        const places = placesAt(tree, place.value.path)
        if (places.length) pressed({ places, label: words(place.value.element.textContent ?? '') })
      },
      cancelled: () => leave(),
      // Not of a tab behind another, nor when it is typed beside the app
      escapes: (target) => area.offsetParent !== null && !target?.closest(OUTSIDE),
    })
  }, [session, on, area])
}

// What says the mode is on, and leaves it
export function PointingBar({ onDone }: { onDone(): void }) {
  return (
    <Stack data-inspect="outside" direction="row" spacing={1} role="status" sx={{ alignItems: 'center', px: 1.5, py: 0.5, bgcolor: 'action.selected', borderBottom: 1, borderColor: 'divider' }}>
      <TouchAppIcon fontSize="small" color="primary" />
      <Typography variant="body2" sx={{ flex: 1, minWidth: 0 }}>
        Press anything in the app to see what it is for.
      </Typography>
      <Button size="small" onClick={onDone}>
        Done
      </Button>
    </Stack>
  )
}

// Beside the app, or a sheet over it on a phone
export function Beside({ compact, narrow, onClose, children }: { compact: boolean; narrow?: boolean; onClose(): void; children: ReactNode }) {
  if (compact) {
    return (
      <Drawer anchor="bottom" open onClose={onClose} data-inspect="outside" slotProps={{ paper: { sx: { height: '80%' } } }}>
        {children}
      </Drawer>
    )
  }
  return (
    <Box data-inspect="outside" sx={{ width: narrow ? 'clamp(280px, 26%, 420px)' : 'clamp(320px, 40%, 560px)', flexShrink: 0, borderLeft: 1, borderColor: 'divider', overflow: 'auto', bgcolor: 'background.default' }}>
      {children}
    </Box>
  )
}
