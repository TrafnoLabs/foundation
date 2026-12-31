// A person's card (forge 26l-3b): their picture with the status dot, name,
// pronouns and title, their local time and how far it is from the viewer's,
// their availability with its custom status, an away period's dates,
// message and cover, Active now, and the actions installed apps contribute
// (people.cardAction: Message, Find a time) and the parts they add
// (people.cardSection: who they report to). An agent's card shows its
// record's name and description, its maker and an Agent badge. Every
// place that names a person opens it through PeopleName.

import { useState } from 'react'
import { Alert, Avatar, Box, Button, Chip, Divider, Stack, Typography } from '@mui/material'
import SmartToyOutlined from '@mui/icons-material/SmartToyOutlined'
import { useLiveTenant, useQuery } from '../live/useQuery.ts'
import { fileUrl } from '../services/Records.ts'
import { useViewerZone, useMinute } from '../time/zone.ts'
import { useContributions } from '../workbench/extensions/index.ts'
import { currentRegistry } from '../workbench/currentRegistry.ts'
import { useInstalledApps } from '../ui/editorKinds.ts'
import type { EditorRegistry } from '../pages/workbench/EditorRegistry.ts'
import { log } from '../logging/Logger.ts'
import { cardActions, cardSections, type CardContext } from './points.ts'
import { awayRange, behind, localLine } from './status.ts'
import { StatusDot, WithStatus } from './StatusDot.tsx'
import { EntityProfile, useAvailability, useMe, useMembers, useOnline, type Profile } from './usePeople.ts'

const cardLog = log.In('people').Tags('card')

export function initials(name: string): string {
  const parts = name.trim().split(/\s+/)
  return ((parts[0]?.[0] ?? '') + (parts.length > 1 ? (parts[parts.length - 1][0] ?? '') : '')).toUpperCase() || '?'
}

export interface PeopleCardProps {
  // The person's user id; empty for an agent
  user?: string
  // Their name as the caller knows it; the members list's when left out
  name?: string
  // An agent's record id, and its entity type (nexusAgent when left out)
  agent?: string
  agentEntity?: string
  registry?: EditorRegistry
  // Called once an action has run, to close the popover
  onDone?: () => void
}

export function PeopleCard(p: PeopleCardProps) {
  if (p.agent) return <AgentCard {...p} agent={p.agent} />
  if (!p.user) return null
  return <PersonCard {...p} user={p.user} />
}

function PersonCard({ user, name, registry, onDone }: PeopleCardProps & { user: string }) {
  const me = useMe()
  const now = useMinute()
  const viewer = useViewerZone()
  const members = useMembers()
  const nameOf = (id: string) => members.find((m) => m.id === id)?.displayName ?? ''
  const shown = name || nameOf(user) || 'Someone'
  // In a page of another tenant (a guest's channel) the card is the name
  // alone: a guest may read nobody's profile (forge 099-043)
  const tenant = useLiveTenant()
  const elsewhere = !!tenant
  const [refused, setRefused] = useState('')
  const profile = useQuery<Profile | null>(elsewhere ? undefined : 'records.get', { entity: EntityProfile, id: user })
  const prof = profile.error ? null : profile.data
  const avail = useAvailability([user])[user]
  const online = useOnline().has(user)
  const apps = useInstalledApps().apps.map((a) => a.id)
  const ctx: CardContext = { user, name: shown, me, apps, tenant }
  const actions = useContributions(cardActions, ctx)
  const sections = useContributions(cardSections, ctx)
  const picture = prof?.avatar?.id ? fileUrl(EntityProfile, user, 'avatar', prof.avatar.id) : undefined
  const zone = avail?.zoneSet ? avail.zone : prof?.zone
  const away = avail?.away
  const status = avail?.status
  const coverName = away?.cover ? nameOf(away.cover) : ''
  const run = async (a: (typeof actions)[number]) => {
    setRefused('')
    try {
      await a.run({ ...ctx, registry: registry ?? currentRegistry() })
      onDone?.()
    } catch (err) {
      setRefused(err instanceof Error ? err.message : String(err))
      cardLog.fromError(err).error('the card action %s failed', a.id)
    }
  }
  return (
    <Box sx={{ width: 320, p: 2 }} data-people-card={user}>
      <Stack direction="row" spacing={1.5} sx={{ alignItems: 'center' }}>
        <WithStatus state={avail?.state} label={avail?.label}>
          <Avatar src={picture} sx={{ width: 56, height: 56 }}>{initials(shown)}</Avatar>
        </WithStatus>
        <Box sx={{ minWidth: 0 }}>
          <Typography variant="subtitle1" sx={{ fontWeight: 600, lineHeight: 1.3 }} noWrap>
            {shown}
            {prof?.pronouns && (
              <Typography component="span" variant="body2" color="text.secondary" sx={{ ml: 0.75 }}>
                {prof.pronouns}
              </Typography>
            )}
          </Typography>
          {prof?.title && (
            <Typography variant="body2" color="text.secondary" noWrap>
              {prof.title}
            </Typography>
          )}
          {online && (
            <Typography variant="caption" color="success.main">
              Active now
            </Typography>
          )}
        </Box>
      </Stack>
      <Stack spacing={0.75} sx={{ mt: 1.5 }}>
        {avail && (
          <Stack direction="row" spacing={1} sx={{ alignItems: 'center' }}>
            <StatusDot state={avail.state} />
            <Typography variant="body2">{avail.label}</Typography>
          </Stack>
        )}
        {status?.text && status.kind !== 'dnd' && (
          <Typography variant="body2">
            {status.emoji ? `${status.emoji} ` : ''}
            {status.text}
          </Typography>
        )}
        {zone && (
          <Typography variant="body2" color="text.secondary">
            {localLine(zone, now)}
            {user !== me ? ` · ${behind(zone, viewer, now)}` : ''}
          </Typography>
        )}
        {away && (
          <Box sx={{ borderLeft: 3, borderColor: 'warning.main', pl: 1 }}>
            <Typography variant="body2">Away {awayRange(away, zone ?? viewer, viewer)}</Typography>
            {away.message && (
              <Typography variant="body2" color="text.secondary" sx={{ fontStyle: 'italic' }}>
                “{away.message}”
              </Typography>
            )}
            {coverName && (
              <Typography variant="body2" color="text.secondary">
                Ask {coverName} meanwhile
              </Typography>
            )}
          </Box>
        )}
      </Stack>
      {!elsewhere &&
        sections.map((s) => {
          const Section = s.component
          return <Section key={s.id} ctx={ctx} registry={registry ?? currentRegistry()} onDone={onDone} />
        })}
      {user !== me && actions.length > 0 && (
        <>
          <Divider sx={{ my: 1.5 }} />
          <Stack direction="row" spacing={1} sx={{ flexWrap: 'wrap' }}>
            {actions.map((a) => {
              const Icon = a.icon
              return (
                <Button key={a.id} size="small" variant="outlined" startIcon={Icon ? <Icon fontSize="small" /> : undefined} onClick={() => void run(a)}>
                  {a.title}
                </Button>
              )
            })}
          </Stack>
          {refused && (
            <Alert severity="error" sx={{ mt: 1.5 }}>
              {refused}
            </Alert>
          )}
        </>
      )}
    </Box>
  )
}

interface AgentRecord {
  name?: string
  description?: string
  _createdBy?: string | number
}

function AgentCard({ agent, agentEntity, name }: PeopleCardProps & { agent: string }) {
  const q = useQuery<AgentRecord | null>('records.get', { entity: agentEntity || 'nexusAgent', id: agent })
  const rec = q.error ? null : q.data
  const members = useMembers()
  const maker = rec?._createdBy != null ? members.find((m) => m.id === String(rec._createdBy))?.displayName : undefined
  const shown = rec?.name || name || 'Agent'
  return (
    <Box sx={{ width: 300, p: 2 }} data-people-card={`agent:${agent}`}>
      <Stack direction="row" spacing={1.5} sx={{ alignItems: 'center' }}>
        <Avatar sx={{ width: 48, height: 48, bgcolor: 'background.paper', color: 'secondary.main', border: 1, borderColor: 'secondary.main' }}>
          <SmartToyOutlined />
        </Avatar>
        <Box sx={{ minWidth: 0 }}>
          <Typography variant="subtitle1" sx={{ fontWeight: 600 }} noWrap>
            {shown}
          </Typography>
          <Chip size="small" label="Agent" color="secondary" variant="outlined" />
        </Box>
      </Stack>
      {rec?.description && (
        <Typography variant="body2" sx={{ mt: 1.5 }}>
          {rec.description}
        </Typography>
      )}
      {maker && (
        <Typography variant="body2" color="text.secondary" sx={{ mt: 1 }}>
          Made by {maker}
        </Typography>
      )}
    </Box>
  )
}

export default PeopleCard
