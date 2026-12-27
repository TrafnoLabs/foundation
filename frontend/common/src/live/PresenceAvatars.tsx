// The avatars of everyone else in an object, for an editor's toolbar: one
// per user, in their colour, their windows' count in the tooltip. A user's
// chat working as the Builder (forge 06g) is an avatar of its own: a robot
// badged with the user's initials.

import { lazy, useState, type MouseEvent } from 'react'
import { Avatar, AvatarGroup, Badge, Tooltip } from '@mui/material'
import SmartToyOutlined from '@mui/icons-material/SmartToyOutlined'
import { CardPopover } from '../people/PeopleName.tsx'
import type { PresentUser } from './usePresence.ts'
import { textOn } from '../theme/color.ts'

const PeopleCard = lazy(() => import('../people/PeopleCard.tsx'))

export interface PresenceAvatarsProps {
  users: PresentUser[]
  max?: number
}

export function initials(name: string): string {
  const parts = name.trim().split(/\s+/)
  return ((parts[0]?.[0] ?? '?') + (parts.length > 1 ? (parts[parts.length - 1][0] ?? '') : '')).toUpperCase()
}

const actorNames: Record<string, string> = { builder: 'Builder' }

// How a present connection is named: the user, or their actor for them
export function presentName(u: Pick<PresentUser, 'name' | 'actor' | 'agentName'>): string {
  if (!u.actor) return u.name
  if (u.agentName) return `${u.agentName}, for ${u.name}`
  return `${actorNames[u.actor] ?? u.actor}, for ${u.name}`
}

// A click on an avatar opens the person's card (forge 26l-3b)
export function PresenceAvatars({ users, max = 5 }: PresenceAvatarsProps) {
  const [open, setOpen] = useState<{ anchor: HTMLElement; user: PresentUser } | null>(null)
  const byUser = new Map<string, { user: PresentUser; windows: number }>()
  for (const u of users) {
    const key = `${u.userId}/${u.actor ?? ''}`
    const e = byUser.get(key)
    if (e) e.windows++
    else byUser.set(key, { user: u, windows: 1 })
  }
  if (byUser.size === 0) return null
  const click = (user: PresentUser) => (e: MouseEvent<HTMLElement>) => setOpen({ anchor: e.currentTarget, user })
  return (
    <>
    <AvatarGroup max={max} sx={{ '& .MuiAvatar-root': { width: 24, height: 24, fontSize: 11 } }}>
      {[...byUser.entries()].map(([key, { user, windows }]) => {
        const name = presentName(user)
        return (
          <Tooltip key={key} title={windows > 1 ? `${name} (${windows} windows)` : name}>
            {user.actor ? (
              <Badge
                overlap="circular"
                anchorOrigin={{ vertical: 'bottom', horizontal: 'right' }}
                badgeContent={initials(user.name)}
                data-actor={user.actor}
                onClick={click(user)}
                sx={{ cursor: 'pointer', '& .MuiBadge-badge': { fontSize: 7, height: 12, minWidth: 12, px: 0.25, bgcolor: user.color, color: textOn(user.color) } }}
              >
                <Avatar alt={name} sx={{ bgcolor: 'background.paper', color: user.agentColor ?? user.color, border: `1px solid ${user.agentColor ?? user.color}` }}>
                  <SmartToyOutlined sx={{ fontSize: 15 }} />
                </Avatar>
              </Badge>
            ) : (
              <Avatar alt={name} onClick={click(user)} sx={{ bgcolor: user.color, color: textOn(user.color), cursor: 'pointer' }}>
                {initials(user.name)}
              </Avatar>
            )}
          </Tooltip>
        )
      })}
    </AvatarGroup>
    <CardPopover anchor={open?.anchor ?? null} onClose={() => setOpen(null)}>
      {open && <PeopleCard user={String(open.user.userId)} name={open.user.name} onDone={() => setOpen(null)} />}
    </CardPopover>
    </>
  )
}

export default PresenceAvatars
