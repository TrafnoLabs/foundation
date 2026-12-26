// The menu a right-click (or the keyboard's menu key) opens on anything
// that can be a favorite (forge 89b): Add to favorites, or Remove.

import { useState, type MouseEvent, type ReactNode } from 'react'
import { Alert, ListItemIcon, ListItemText, Menu, MenuItem, Snackbar, type MenuItemProps } from '@mui/material'
import StarIcon from '@mui/icons-material/Star'
import StarBorderIcon from '@mui/icons-material/StarBorder'
import { log } from '../logging/index.ts'
import type { Favorite } from './favorites.ts'
import { useFavorites } from './useFavorites.ts'

const favoritesLog = log.In('favorites')

// Add to favorites, or Remove, as an entry of any menu (forge 26m-4). It
// reads the favorites itself, so a menu needs none until it is open; the
// props a Menu gives its items (focus) go on to it.
export function FavoriteEntry({ favorite, onChange, ...props }: { favorite: Favorite; onChange: (change: Promise<void>) => void } & Omit<MenuItemProps, 'onChange'>) {
  const favorites = useFavorites()
  const marked = favorites.has(favorite)
  return (
    <MenuItem {...props} data-action="favorite" onClick={() => onChange(marked ? favorites.remove(favorite) : favorites.add(favorite))}>
      <ListItemIcon>{marked ? <StarIcon fontSize="small" /> : <StarBorderIcon fontSize="small" />}</ListItemIcon>
      <ListItemText>{marked ? 'Remove from favorites' : 'Add to favorites'}</ListItemText>
    </MenuItem>
  )
}

// Tells of a change that failed, after its menu has closed
export function useFavoriteError(): { watch: (change: Promise<void>) => void; failed: ReactNode } {
  const [error, setError] = useState<string>()
  const watch = (change: Promise<void>) => {
    change.catch((err) => {
      favoritesLog.fromError(err).warn('cannot change the favorites')
      setError(err instanceof Error ? err.message : String(err))
    })
  }
  const failed = (
    <Snackbar open={!!error} autoHideDuration={6000} onClose={() => setError(undefined)}>
      <Alert severity="error" onClose={() => setError(undefined)}>The favorites were not changed: {error}</Alert>
    </Snackbar>
  )
  return { watch, failed }
}

// Gives the onContextMenu handler for a favorite, and the menu to draw once
export function useFavoriteMenu(): { open: (e: MouseEvent, f: Favorite) => void; menu: ReactNode } {
  const [at, setAt] = useState<{ left: number; top: number; favorite: Favorite }>()
  const [shown, setShown] = useState(false)
  const { watch, failed } = useFavoriteError()
  const open = (e: MouseEvent, favorite: Favorite) => {
    e.preventDefault()
    e.stopPropagation()
    // the keyboard's menu key gives no place: under the entry instead
    const box = e.currentTarget.getBoundingClientRect()
    const placed = e.clientX !== 0 || e.clientY !== 0
    setAt({ left: placed ? e.clientX : box.left + 24, top: placed ? e.clientY : box.bottom, favorite })
    setShown(true)
  }
  const menu = (
    <>
      <Menu
        open={shown}
        onClose={() => setShown(false)}
        anchorReference="anchorPosition"
        anchorPosition={at}
        slotProps={{ list: { dense: true, 'aria-label': at?.favorite.title }, root: { onContextMenu: (e: MouseEvent) => { e.preventDefault(); setShown(false) } } }}
      >
        {at && <FavoriteEntry favorite={at.favorite} onChange={(change) => { setShown(false); watch(change) }} />}
      </Menu>
      {failed}
    </>
  )
  return { open, menu }
}
