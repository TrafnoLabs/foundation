// What a list's items offer beside being chosen (forge 099-066): a menu on a
// right-click, the keyboard's menu key or a long press (or, forge 26m-4, the
// ⋮ on the item under the pointer), and one button after the item's name. An
// item that can be a favorite has that and Copy link in its menu too.

import { useEffect, useRef, useState, type HTMLAttributes, type MouseEvent, type ReactNode, type SyntheticEvent } from 'react'
import { Divider, IconButton, ListItemIcon, ListItemText, Menu, MenuItem, Tooltip } from '@mui/material'
import { linkAddress, type Favorite } from '../../../favorites/favorites.ts'
import { FavoriteEntry, useFavoriteError } from '../../../favorites/FavoriteMenu.tsx'
import { TOUCH } from '../../compact.ts'
import { NamedIcon } from './icons.tsx'

export interface ListAction {
  id: string
  label: string
  icon?: string
  divider?: boolean // a line above it
}

type ItemHandlers = Omit<HTMLAttributes<HTMLElement>, 'color'>

export interface MenuTarget {
  id: string
  primary?: string
  menu?: ListAction[]
  // what the item is as a favorite: adds Add to favorites, and Copy link when
  // its link is a workbench: one, after the menu's first group
  favorite?: Favorite
  // what Copy link copies, for an item whose place has an address of its own
  address?: string
}

// How long a finger rests on an item before its menu opens, for the phones
// that send no contextmenu event of their own (iOS), and how far it may move
const PRESS = 550
const DRIFT = 10

// Gives the handlers that open an item's menu, and the menu to draw once.
// pressed tells whether the click that ends a long press is still to come,
// so it does not choose the item too.
export function useItemMenu(run: (id: string, action: string) => void): {
  on: (i: MenuTarget) => ItemHandlers
  open: (i: MenuTarget, left: number, top: number) => void
  close: () => void
  shownFor?: string // the id of the item whose menu is open
  pressed: () => boolean
  more: (i: MenuTarget) => ReactNode
  menu: ReactNode
} {
  const [at, setAt] = useState<{ left: number; top: number; item: MenuTarget }>()
  const [shown, setShown] = useState(false)
  const favorites = useFavoriteError()
  const timer = useRef<ReturnType<typeof setTimeout>>(undefined)
  const start = useRef({ x: 0, y: 0 })
  const held = useRef(false)
  const from = useRef<Element | null>(null) // what had the focus before the menu
  useEffect(() => () => clearTimeout(timer.current), [])

  const open = (item: MenuTarget, left: number, top: number) => {
    clearTimeout(timer.current)
    if (!shown) from.current = document.activeElement
    setAt({ left, top, item })
    setShown(true)
  }
  const on = (item: MenuTarget): ItemHandlers => {
    if (!has(item)) return {}
    return {
      'aria-haspopup': 'menu',
      onContextMenu: (e: MouseEvent<HTMLElement>) => {
        e.preventDefault()
        e.stopPropagation()
        // the keyboard's menu key gives no place: under the item instead
        const box = e.currentTarget.getBoundingClientRect()
        const placed = e.clientX !== 0 || e.clientY !== 0
        open(item, placed ? e.clientX : box.left + 24, placed ? e.clientY : box.bottom)
      },
      onTouchStart: (e) => {
        const t = e.touches[0]
        held.current = false
        start.current = { x: t.clientX, y: t.clientY }
        clearTimeout(timer.current)
        timer.current = setTimeout(() => {
          held.current = true
          open(item, t.clientX, t.clientY)
        }, PRESS)
      },
      onTouchMove: (e) => {
        const t = e.touches[0]
        if (Math.hypot(t.clientX - start.current.x, t.clientY - start.current.y) > DRIFT) clearTimeout(timer.current)
      },
      onTouchEnd: () => clearTimeout(timer.current),
      onTouchCancel: () => clearTimeout(timer.current),
    }
  }
  const pressed = () => {
    const was = held.current
    held.current = false
    return was
  }
  const item = at?.item
  const entries = item?.menu ?? []
  // the first group ends where the next one's line is
  const cut = entries.findIndex((a, i) => i > 0 && a.divider)
  const first = cut < 0 ? entries : entries.slice(0, cut)
  const rest = cut < 0 ? [] : entries.slice(cut)
  const address = item?.address ?? (item?.favorite && linkAddress(item.favorite))
  const entry = (a: ListAction) => (
    <MenuItem key={a.id} data-action={a.id} onClick={() => { setShown(false); if (item) run(item.id, a.id) }}>
      <EntryText icon={a.icon} label={a.label} />
    </MenuItem>
  )
  const menu = (
    <>
      <Menu
        open={shown}
        onClose={() => {
          // the finger that opened it lifts over the backdrop: not a dismissal
          if (!pressed()) setShown(false)
        }}
        // The focus goes back once the menu is gone, unless what was chosen
        // has opened a dialog meanwhile, whose first field has it
        disableRestoreFocus
        anchorReference="anchorPosition"
        anchorPosition={at}
        slotProps={{
          transition: {
            onExited: () => {
              const now = document.activeElement
              if ((!now || now === document.body) && from.current instanceof HTMLElement) from.current.focus({ preventScroll: true })
            },
          },
          list: { dense: true, 'aria-label': item?.primary ?? item?.id },
          root: { onContextMenu: (e: MouseEvent) => { e.preventDefault(); setShown(false) } },
        }}
      >
        {first.map(entry)}
        {item?.favorite && <FavoriteEntry favorite={item.favorite} onChange={(change) => { setShown(false); favorites.watch(change) }} />}
        {address && (
          <MenuItem key="copyLink" data-action="copyLink" onClick={() => { setShown(false); void navigator.clipboard?.writeText(address) }}>
            <EntryText icon="link" label="Copy link" />
          </MenuItem>
        )}
        {rest.flatMap((a) => (a.divider ? [<Divider key={`${a.id}-line`} />, entry(a)] : [entry(a)]))}
      </Menu>
      {favorites.failed}
    </>
  )
  // The ⋮ that shows on the item under the pointer or in focus, so that the
  // menu can be found; its item needs the class moreOn. The keyboard has the
  // menu key instead.
  const more = (i: MenuTarget) =>
    has(i) && (
      <IconButton
        className="item-more"
        size="small"
        tabIndex={-1}
        aria-label={`More for ${i.primary ?? i.id}`}
        aria-haspopup="menu"
        sx={{ p: 0.25, flexShrink: 0 }}
        onMouseDown={(e) => e.stopPropagation()}
        onDoubleClick={(e) => e.stopPropagation()}
        onClick={(e) => {
          e.stopPropagation()
          const box = e.currentTarget.getBoundingClientRect()
          open(i, box.left, box.bottom)
        }}
      >
        <NamedIcon name="more_vert" sx={{ fontSize: 18 }} />
      </IconButton>
    )
  return { on, open, close: () => setShown(false), shownFor: shown ? item?.id : undefined, pressed, more, menu }
}

// The styles of an item with a ⋮: shown under the pointer and in focus, and
// never where there is no pointer to hover with, which has the long press
export const moreOn = {
  '& .item-more': { opacity: 0, ml: 0.5, my: -0.5 },
  '&:hover .item-more, &:focus-visible .item-more, & .item-more:focus-visible': { opacity: 1 },
  '@media (hover: none)': { '& .item-more': { display: 'none' } },
} as const

function has(i: MenuTarget): boolean {
  return !!i.menu?.length || !!i.favorite
}

function EntryText({ icon, label }: { icon?: string; label: string }) {
  return (
    <>
      {icon && (
        <ListItemIcon>
          <NamedIcon name={icon} fontSize="small" />
        </ListItemIcon>
      )}
      <ListItemText>{label}</ListItemText>
    </>
  )
}

// The button after an item's name; what follows it goes to the item's end
export function ItemAction({ action, compact, run }: { action: ListAction; compact: boolean; run: (id: string) => void }) {
  const only = (e: SyntheticEvent) => e.stopPropagation() // the item is not chosen, nor does it ripple
  return (
    <Tooltip title={action.label}>
      <IconButton
        size="small"
        aria-label={action.label}
        data-action={action.id}
        sx={{ ml: 0.5, mr: 'auto', flexShrink: 0, ...(compact ? { width: TOUCH, height: TOUCH } : { p: 0.25 }) }}
        onMouseDown={only}
        onTouchStart={only}
        onKeyDown={only}
        onKeyUp={only}
        onDoubleClick={only}
        onClick={(e) => {
          e.stopPropagation()
          run(action.id)
        }}
      >
        <NamedIcon name={action.icon || 'more_vert'} sx={{ fontSize: compact ? 22 : 18 }} />
      </IconButton>
    </Tooltip>
  )
}
