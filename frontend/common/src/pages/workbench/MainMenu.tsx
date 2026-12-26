// The workbench's main menu (forge 89a): the workspace's favorites, then the
// sections of commands and side views, and at the foot what is running, the
// notifications, the workspace and the account. A side view opens in the
// menu's place with a back arrow. Collapsed, it is an icon per section,
// whose entries open beside it. wide fills the width it is given and never
// collapses (a phone's drawer, forge 87a-3).

import { Suspense, useCallback, useEffect, useMemo, useRef, useState, type MouseEvent, type ReactNode } from 'react'
import { Box, CircularProgress, Collapse, Divider, IconButton, List, ListItemButton, ListItemIcon, ListItemText, Popover, Stack, Tooltip, Typography } from '@mui/material'
import ArrowBackIcon from '@mui/icons-material/ArrowBack'
import ChevronLeftIcon from '@mui/icons-material/ChevronLeft'
import ChevronRightIcon from '@mui/icons-material/ChevronRight'
import EditIcon from '@mui/icons-material/Edit'
import ExpandLess from '@mui/icons-material/ExpandLess'
import ExpandMore from '@mui/icons-material/ExpandMore'
import StarIcon from '@mui/icons-material/Star'
import EditFavoritesDialog from '../../favorites/EditFavoritesDialog.tsx'
import { useFavoriteMenu } from '../../favorites/FavoriteMenu.tsx'
import { viewLink, type Favorite } from '../../favorites/favorites.ts'
import { useFavorites } from '../../favorites/useFavorites.ts'
import { log } from '../../logging/index.ts'
import NotificationBell from '../../notifications/NotificationBell.tsx'
import AccountMenu from '../../session/AccountMenu.tsx'
import { useContributions } from '../../workbench/extensions/index.ts'
import { openSubject, parseWorkbenchLink } from '../../workbench/links.ts'
import { sideBarItems } from '../../workbench/points.ts'
import { onOpenSideView } from '../../workbench/sideView.ts'
import { useMenuState, type OpenView } from '../../workspace/menuStore.ts'
import { readRecent, splitRecent } from '../../workspace/recentApps.ts'
import { recordUse } from '../../workspace/recentAppsStore.ts'
import WorkspaceMenu from '../../workspace/WorkspaceMenu.tsx'
import type { EditorRegistry } from './EditorRegistry.ts'
import { appsId, showFavorite, useMenuSections, type MenuEntry, type MenuIcon, type ShownFavorite } from './menuEntries.ts'

const menuLog = log.In('workbench').Tags('menu')
const favoritesId = 'Favorites'

// An entry's anchor (forge 170k-1): editors:<command> or sideview:<view>
const guideOf = (e: MenuEntry) => (e.view ? `sideview:${e.view.id}` : e.command ? `editors:${e.command.id}` : undefined)

function Entry({ title, icon: Icon, view, wide, guide, onClick, onContextMenu }: { title: string; icon?: MenuIcon; view?: boolean; wide?: boolean; guide?: string; onClick: () => void; onContextMenu: (e: MouseEvent) => void }) {
  return (
    <ListItemButton dense data-guide={guide} onClick={onClick} onContextMenu={onContextMenu} sx={{ pl: 3, py: 0.25, minHeight: wide ? 44 : 32 }}>
      <ListItemIcon sx={{ minWidth: 32 }}>{Icon ? <Icon fontSize="small" /> : title.slice(0, 1)}</ListItemIcon>
      <ListItemText primary={title} slotProps={{ primary: { noWrap: true } }} />
      {view && <ChevronRightIcon fontSize="small" sx={{ color: 'text.secondary' }} />}
    </ListItemButton>
  )
}

// asked is the view to open at, for a menu made to show one
function MainMenu({ registry, wide, asked }: { registry: EditorRegistry; wide?: boolean; asked?: OpenView }) {
  const sections = useMenuSections()
  const items = useContributions(sideBarItems)
  const favorites = useFavorites()
  const context = useFavoriteMenu()
  const { menu, view: shownView, ready, change, setView } = useMenuState()
  const [editing, setEditing] = useState(false)
  // Collapsed: the section whose entries are open beside the menu
  const [fly, setFly] = useState<string>()
  const [flyView, setFlyView] = useState<OpenView>()
  const nav = useRef<HTMLElement>(null)
  const collapsed = !wide && !!menu.collapsed

  const closeFly = useCallback(() => setFly(undefined), [])
  // What a view beside the collapsed menu opens closes it
  const flyRegistry = useMemo(() => {
    const r = Object.create(registry) as EditorRegistry
    r.edit = (o) => {
      closeFly()
      registry.edit(o)
    }
    return r
  }, [registry, closeFly])

  const sectionOf = (view: string) => sections.find((s) => s.entries.some((e) => e.view?.id === view))?.id
  const showView = (view: OpenView, from?: string) => {
    if (sectionOf(view.id) === appsId) recordUse(viewLink(view.id))
    if (!collapsed) {
      setView(view)
      return
    }
    setFlyView(view)
    setFly(from ?? sectionOf(view.id))
  }
  // Another part asks for a view (openSideView)
  const show = useRef(showView)
  useEffect(() => {
    show.current = showView
  })
  useEffect(() => onOpenSideView((id, at) => show.current({ id, at })), [])
  useEffect(() => {
    if (asked) show.current(asked)
  }, [asked])

  const run = (e: MenuEntry, from?: string) => {
    if (e.view) {
      showView({ id: e.view.id }, from)
      return
    }
    closeFly()
    if (e.section === appsId) recordUse(e.link)
    e.command?.run({ registry })
  }
  const runFavorite = (s: ShownFavorite) => {
    if (s.entry) run(s.entry, favoritesId)
    else if (s.view) showView({ id: s.view.view.id, at: s.view.at, title: s.title }, favoritesId)
    else {
      closeFly()
      const link = parseWorkbenchLink(s.favorite.link)
      if (!link) return
      // name: what to call the tab until its page knows
      openSubject(registry, { ...link, at: { ...link.at, name: s.title } })
        .then((opened) => {
          if (!opened) menuLog.With('link', s.favorite.link).warn('nothing opens %s', s.favorite.link)
        })
        .catch((err) => menuLog.fromError(err).With('link', s.favorite.link).warn('cannot open a favorite'))
    }
  }

  const shown = favorites.list.map((f) => showFavorite(f, sections)).filter((s) => s !== undefined)
  const favoriteEntries = (
    <List disablePadding aria-label={favoritesId}>
      {shown.map((s) => (
        <Entry key={s.favorite.link} title={s.title} icon={s.icon} view={!!s.view} wide={wide} guide={s.entry ? guideOf(s.entry) : undefined} onClick={() => runFavorite(s)} onContextMenu={(e) => context.open(e, s.favorite)} />
      ))}
      {shown.length === 0 && (
        <Typography variant="body2" color="text.secondary" sx={{ pl: 3, pr: 2, pb: 1 }}>Right-click anything in this menu to add it here.</Typography>
      )}
    </List>
  )
  const entriesOf = (id: string) => {
    if (id === favoritesId) return favoriteEntries
    const draw = (e: MenuEntry) => {
      const favorite: Favorite = { link: e.link, title: e.title }
      return <Entry key={e.link} title={e.title} icon={e.icon} view={!!e.view} wide={wide} guide={guideOf(e)} onClick={() => run(e, id)} onContextMenu={(ev) => context.open(ev, favorite)} />
    }
    const entries = sections.find((s) => s.id === id)?.entries ?? []
    const { recent, rest } = id === appsId ? splitRecent(entries, readRecent(favorites.workspace?.recent), new Set(favorites.list.map((f) => f.link))) : { recent: [], rest: entries }
    return (
      <List disablePadding aria-label={id}>
        {recent.map(draw)}
        {recent.length > 0 && rest.length > 0 && <Divider component="li" sx={{ my: 0.5, ml: 3, mr: 1.5 }} />}
        {rest.map(draw)}
      </List>
    )
  }
  const pen = (
    <Tooltip title="Edit favorites">
      <IconButton size="small" aria-label="Edit favorites" onClick={() => { closeFly(); setEditing(true) }}>
        <EditIcon sx={{ fontSize: 16 }} />
      </IconButton>
    </Tooltip>
  )

  const all = [{ id: favoritesId, icon: StarIcon as MenuIcon, closed: false }, ...sections]
  const viewOf = (v?: OpenView) => (v ? sections.flatMap((s) => s.entries).find((e) => e.view?.id === v.id)?.view : undefined)
  const openView = collapsed ? undefined : viewOf(shownView)

  const header = (title: string, back: () => void): ReactNode => (
    <>
      <IconButton aria-label="Back to the menu" onClick={back} sx={{ ml: 0.5 }}>
        <ArrowBackIcon fontSize="small" />
      </IconButton>
      <Typography variant="subtitle1" component="h2" noWrap sx={{ flex: 1 }}>{title}</Typography>
    </>
  )
  const body = (View: NonNullable<ReturnType<typeof viewOf>>['component'], at: string | undefined, reg: EditorRegistry) => (
    <Suspense fallback={<CircularProgress size={16} sx={{ m: 2 }} />}>
      <View registry={reg} at={at} />
    </Suspense>
  )
  const flown = viewOf(flyView)

  return (
    <Stack component="nav" ref={nav} aria-label="Axiom" aria-busy={!ready} sx={{ width: wide ? undefined : collapsed ? 52 : 260, flex: wide ? 1 : undefined, minWidth: 0, minHeight: 0, flexShrink: wide ? undefined : 0, borderRight: 1, borderColor: 'divider', bgcolor: 'var(--theme-bar)' }}>
      <Stack direction="row" sx={{ alignItems: 'center', justifyContent: collapsed ? 'center' : undefined, height: 44, flexShrink: 0 }}>
        {openView ? header(shownView?.title ?? openView.title, () => setView(undefined)) : !collapsed && (
          <Typography variant="subtitle1" component="h2" sx={{ flex: 1, pl: 2 }}>Axiom</Typography>
        )}
        {!wide && (
          <Tooltip title={collapsed ? 'Expand the menu' : 'Collapse the menu'} placement="right">
            <IconButton aria-label="Main menu" aria-expanded={!collapsed} onClick={() => { closeFly(); change({ collapsed: !collapsed }) }}>
              {collapsed ? <ChevronRightIcon fontSize="small" /> : <ChevronLeftIcon fontSize="small" />}
            </IconButton>
          </Tooltip>
        )}
      </Stack>

      <Box sx={{ flex: 1, minHeight: 0, overflowY: 'auto', overflowX: 'hidden' }}>
        {openView
          ? body(openView.component, shownView?.at, registry)
          : all.map(({ id, icon: Icon, closed }) => {
              if (collapsed) {
                return (
                  <Tooltip key={id} title={id} placement="right">
                    <ListItemButton aria-label={id} aria-haspopup="dialog" aria-expanded={fly === id} selected={fly === id} data-section={id} data-guide={`section:${id}`} onClick={() => { setFlyView(undefined); setFly(id) }} sx={{ justifyContent: 'center', px: 0, minHeight: 44, color: 'text.secondary' }}>
                      <Icon />
                    </ListItemButton>
                  </Tooltip>
                )
              }
              const open = menu.open?.[id] ?? !closed
              return (
                <Box key={id}>
                  <Box sx={{ position: 'relative' }}>
                    <ListItemButton dense data-guide={`section:${id}`} aria-expanded={open} onClick={() => change({ open: { [id]: !open } })} sx={{ pl: 1.5, pr: 1.5, minHeight: wide ? 44 : 36, py: 0, color: 'text.secondary' }}>
                      <ListItemIcon sx={{ minWidth: 32, color: 'inherit' }}><Icon fontSize="small" /></ListItemIcon>
                      <ListItemText primary={id} slotProps={{ primary: { variant: 'body2' } }} />
                      {open ? <ExpandLess fontSize="small" /> : <ExpandMore fontSize="small" />}
                    </ListItemButton>
                    {id === favoritesId && <Box sx={{ position: 'absolute', right: 36, top: 0, bottom: 0, display: 'flex', alignItems: 'center' }}>{pen}</Box>}
                  </Box>
                  <Collapse in={open} unmountOnExit>{entriesOf(id)}</Collapse>
                </Box>
              )
            })}
      </Box>

      <Divider />
      <Stack sx={{ py: 0.5, flexShrink: 0 }}>
        {items.map((it) => (
          <Box key={it.id} data-guide={`sidebar:${it.id}`} sx={{ display: 'contents' }}>
            <Suspense fallback={null}>
              <it.component registry={registry} collapsed={collapsed} />
            </Suspense>
          </Box>
        ))}
        <NotificationBell registry={registry} collapsed={collapsed} />
        <WorkspaceMenu collapsed={collapsed} />
        <AccountMenu registry={registry} collapsed={collapsed} />
      </Stack>

      <Popover
        open={collapsed && !!fly}
        anchorEl={() => nav.current?.querySelector(`[data-section="${CSS.escape(fly ?? favoritesId)}"]`) ?? nav.current!}
        onClose={closeFly}
        anchorOrigin={{ vertical: 'top', horizontal: 'right' }}
        slotProps={{ paper: { role: 'dialog', 'aria-label': flown?.title ?? fly, sx: { width: 280, maxHeight: 'min(640px, 90vh)', display: 'flex', flexDirection: 'column' } } }}
      >
        <Stack direction="row" sx={{ alignItems: 'center', height: 44, flexShrink: 0, pr: 1 }}>
          {flown ? header(flyView?.title ?? flown.title, () => setFlyView(undefined)) : (
            <>
              <Typography variant="body2" color="text.secondary" sx={{ flex: 1, pl: 2 }}>{fly}</Typography>
              {fly === favoritesId && pen}
            </>
          )}
        </Stack>
        <Box sx={{ overflowY: 'auto', overflowX: 'hidden', pb: 1 }}>
          {flown ? body(flown.component, flyView?.at, flyRegistry) : fly && entriesOf(fly)}
        </Box>
      </Popover>
      {context.menu}
      {editing && <EditFavoritesDialog sections={sections} onClose={() => setEditing(false)} />}
    </Stack>
  )
}

export default MainMenu
