// The notification centre (forge 26e-2): a bell in the main menu with the
// caller's unread count (notifications.count), a panel of their latest
// notifications (notifications.mine), a toast for each new one while the
// tab is shown and, once allowed, a browser notification while it is
// hidden. Opening one follows its workbench: link and marks it read.
// While the person is on Do not disturb or away (forge 26l-3c) new ones
// are held: the panel says until when, Resume ends it, and what was held
// is given once, as one toast, when the quiet time ends. A notification
// with an action (forge 49c-2) shows its one button, which sends the
// sending app's command as the person and marks it read.

import { useEffect, useRef, useState } from 'react'
import {
  Badge, Box, Button, List, ListItemButton, ListItemText, Popover, Snackbar, Stack, Tooltip, Typography,
} from '@mui/material'
import NotificationsIcon from '@mui/icons-material/Notifications'
import NotificationsNoneIcon from '@mui/icons-material/NotificationsNone'
import NotificationsPausedIcon from '@mui/icons-material/NotificationsPaused'
import { live } from '../live/LiveConnection.ts'
import { useQuery } from '../live/useQuery.ts'
import { log } from '../logging/Logger.ts'
import { openWorkbenchLink } from '../workbench/links.ts'
import { MenuButton } from '../workbench/MenuButton.tsx'
import type { EditorRegistry } from '../pages/workbench/EditorRegistry.ts'
import { markRead } from './markRead.ts'
import { ago, countOf, deliver, fresh, quiet, released, type Notification } from './notificationText.ts'
import { useStatusOf } from '../people/availabilityStore.ts'
import { sendPeople, useMe } from '../people/usePeople.ts'
import { TimeStamp } from '../time/TimeStamp.tsx'

const bellLog = log.In('notifications').Tags('bell')

function browserAllows(): boolean {
  return typeof window !== 'undefined' && 'Notification' in window && window.Notification.permission === 'granted'
}

function NotificationBell({ registry, collapsed }: { registry: EditorRegistry; collapsed?: boolean }) {
  const count = countOf(useQuery<unknown>('notifications.count', {}).data)
  const mine = useQuery<{ records?: Notification[] }>('notifications.mine', { limit: 30 })
  const list = mine.data?.records ?? []
  const [anchor, setAnchor] = useState<HTMLElement | null>(null)
  const [toast, setToast] = useState<Notification>()
  const [allowed, setAllowed] = useState(browserAllows)
  const seen = useRef<Set<string>>(undefined)
  const me = useMe()
  const mineNow = useStatusOf(me || undefined)
  // Resume while away holds nothing more until that time away changes
  const [resumed, setResumed] = useState('')
  const quietKey = mineNow ? `${mineNow.state}:${mineNow.until}` : ''
  const paused = quiet(mineNow?.state) && resumed !== quietKey
  const held = useRef<Notification[]>([])
  const [pressed, setPressed] = useState<Record<string, 'sending' | 'done' | string>>({})
  const wasPaused = useRef(false)

  // New ones: a toast while the tab shows, a browser notification while hidden
  useEffect(() => {
    if (mine.loading) return
    const next = fresh(list, seen.current)
    seen.current = next.seen
    const d = deliver(next.fresh, paused, held.current)
    held.current = d.held
    for (const n of d.show) {
      if (typeof document !== 'undefined' && document.hidden && browserAllows()) {
        try {
          const shown = new window.Notification(n.title ?? 'Notification', { body: n.body ?? '', tag: n._id })
          shown.onclick = () => {
            window.focus()
            void open(n)
          }
        } catch (err) {
          bellLog.fromError(err).warn('cannot show a browser notification')
        }
      } else {
        setToast(n)
      }
    }
    // open is stable enough: it reads the registry, which does not change
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [mine.data, mine.loading])

  // The quiet time ended: what it held, once
  useEffect(() => {
    if (wasPaused.current && !paused) {
      const n = released(held.current, list)
      held.current = []
      if (n) setToast(n)
    }
    wasPaused.current = paused
    // list is read when paused changes, not followed
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [paused])

  const resume = () => {
    if (mineNow?.state === 'dnd' && mineNow.status?.kind) {
      sendPeople('people.status.clear', me, {}).catch((err) => bellLog.fromError(err).warn('cannot end do not disturb'))
    } else {
      setResumed(quietKey)
    }
  }

  const open = async (n: Notification) => {
    if (n._id.startsWith('held-')) {
      setToast(undefined)
      setAnchor(document.querySelector<HTMLElement>('[aria-label="Notifications"]'))
      return
    }
    if (!n.read) markRead(n._id)
    setAnchor(null)
    setToast(undefined)
    if (n.link && !(await openWorkbenchLink(registry, n.link))) bellLog.With('link', n.link).info('nothing opens %s', n.link)
  }

  const act = (n: Notification) => {
    const a = n.action
    if (!a?.command) return
    setPressed((p) => ({ ...p, [n._id]: 'sending' }))
    live.command(a.command, a.target ?? '', a.args ?? {})
      .then(() => {
        setPressed((p) => ({ ...p, [n._id]: 'done' }))
        if (!n.read) markRead(n._id)
      })
      .catch((err) => {
        bellLog.fromError(err).With('command', a.command).warn('the notification\'s action was refused')
        setPressed((p) => ({ ...p, [n._id]: err instanceof Error ? err.message : 'Refused' }))
      })
  }

  const readAll = () => {
    live.call('notifications.readAll', {}, () => {}).catch((err) => bellLog.fromError(err).warn('cannot mark notifications read'))
  }

  const allow = async () => {
    if (!('Notification' in window)) return
    setAllowed((await window.Notification.requestPermission()) === 'granted')
  }

  return (
    <>
      <MenuButton
        guide="notifications"
        name="Notifications"
        label="Notifications"
        tooltip={(paused ? 'Notifications paused. ' : '') + (count > 0 ? `${count} unread notification${count === 1 ? '' : 's'}` : 'Notifications')}
        popup="dialog"
        collapsed={collapsed}
        color={count > 0 ? 'text.primary' : 'text.secondary'}
        onClick={(e) => setAnchor(e.currentTarget)}
      >
        <Badge badgeContent={count} color={paused ? 'default' : 'primary'} max={99}>
          {paused ? <NotificationsPausedIcon /> : count > 0 ? <NotificationsIcon /> : <NotificationsNoneIcon />}
        </Badge>
      </MenuButton>
      <Popover open={!!anchor} anchorEl={anchor} onClose={() => setAnchor(null)} anchorOrigin={{ vertical: 'center', horizontal: 'right' }} transformOrigin={{ vertical: 'center', horizontal: 'left' }}>
        <Box sx={{ width: 360, maxHeight: 520, display: 'flex', flexDirection: 'column' }} role="region" aria-label="Notifications">
          <Stack direction="row" sx={{ alignItems: 'center', px: 2, py: 1, borderBottom: 1, borderColor: 'divider' }}>
            <Typography variant="subtitle1" sx={{ flex: 1 }}>Notifications</Typography>
            <Button size="small" onClick={readAll} disabled={count === 0}>Mark all read</Button>
          </Stack>
          {paused && (
            <Stack direction="row" spacing={1} sx={{ alignItems: 'center', px: 2, py: 1, bgcolor: 'action.hover', borderBottom: 1, borderColor: 'divider' }}>
              <NotificationsPausedIcon fontSize="small" color="warning" />
              <Typography variant="body2" sx={{ flex: 1 }}>
                Notifications paused{mineNow?.until ? <> until <TimeStamp value={mineNow.until} format="auto" variant="body2" color="text.primary" /></> : ''}
              </Typography>
              <Button size="small" onClick={resume}>Resume</Button>
            </Stack>
          )}
          <Box sx={{ overflow: 'auto', flex: 1 }}>
            {list.length === 0 && (
              <Typography variant="body2" color="text.secondary" sx={{ p: 2 }}>{mine.loading ? 'Loading…' : 'Nothing yet. Mentions and reviews waiting for you show here.'}</Typography>
            )}
            <List dense disablePadding>
              {list.map((n) => (
                <ListItemButton key={n._id} onClick={() => void open(n)} sx={{ alignItems: 'flex-start', gap: 1 }}>
                  <Box sx={{ width: 8, height: 8, mt: 1, borderRadius: '50%', flexShrink: 0, bgcolor: n.read ? 'transparent' : 'primary.main' }} aria-label={n.read ? undefined : 'Unread'} />
                  <ListItemText
                    primary={n.title}
                    secondary={n.body}
                    slotProps={{ primary: { sx: { fontWeight: n.read ? 400 : 600 } }, secondary: { sx: { overflow: 'hidden', textOverflow: 'ellipsis', display: '-webkit-box', WebkitLineClamp: 2, WebkitBoxOrient: 'vertical' } } }}
                  />
                  <Stack spacing={0.5} sx={{ flexShrink: 0, mt: 0.5, alignItems: 'flex-end' }}>
                    <Typography variant="caption" color="text.secondary">{ago(n.created)}</Typography>
                    {n.action?.command && (
                      <Tooltip title={pressed[n._id] && !['sending', 'done'].includes(pressed[n._id]) ? pressed[n._id] : ''}>
                        <span>
                          <Button
                            size="small"
                            variant="outlined"
                            color={pressed[n._id] && !['sending', 'done'].includes(pressed[n._id]) ? 'error' : 'primary'}
                            disabled={pressed[n._id] === 'sending' || pressed[n._id] === 'done'}
                            onClick={(e) => { e.stopPropagation(); act(n) }}
                          >
                            {pressed[n._id] === 'done' ? 'Sent' : n.action.title || 'Do it'}
                          </Button>
                        </span>
                      </Tooltip>
                    )}
                  </Stack>
                </ListItemButton>
              ))}
            </List>
          </Box>
          {!allowed && typeof window !== 'undefined' && 'Notification' in window && window.Notification.permission !== 'denied' && (
            <Box sx={{ px: 2, py: 1, borderTop: 1, borderColor: 'divider' }}>
              <Button size="small" onClick={() => void allow()}>Notify me while this tab is hidden</Button>
            </Box>
          )}
        </Box>
      </Popover>
      <Snackbar
        open={!!toast}
        autoHideDuration={6000}
        onClose={(_, reason) => reason !== 'clickaway' && setToast(undefined)}
        anchorOrigin={{ vertical: 'bottom', horizontal: 'left' }}
        message={toast ? [toast.title, toast.body].filter(Boolean).join(' · ') : ''}
        action={toast?.link ? <Button size="small" onClick={() => toast && void open(toast)}>Open</Button> : undefined}
      />
    </>
  )
}

export default NotificationBell
