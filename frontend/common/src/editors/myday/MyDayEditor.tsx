// One screen for a person's day, over all of their tenants (forge 79c-1):
// today's and tomorrow's events, the tasks due, what other applications add
// (099-120) and what is not read yet. With several tenants each thing is in
// its tenant's colour with its name; with one, neither is said. The server joins the answers for this
// connection alone and nothing here is kept, reported or logged: it calls no
// useWorkbenchSubject, whose words a chat would be told. A press goes to the
// thing's own tenant.

import { Alert, Box, Button, ButtonBase, Chip, LinearProgress, Paper, Stack, Typography } from '@mui/material'
import type { ReactNode } from 'react'
import { useState } from 'react'
import { useQuery } from '../../live/useQuery.ts'
import { markRead } from '../../notifications/markRead.ts'
import { ago } from '../../notifications/notificationText.ts'
import type { EditorProps } from '../../workbench/points.ts'
import { PersonalMark } from '../../session/PersonalMark.tsx'
import { useSession } from '../../session/session.ts'
import { useMinute, useViewerZone } from '../../time/zone.ts'
import { useFormFactor } from '../../ui/formFactor.ts'
import { openWorkbenchLink } from '../../workbench/links.ts'
import { workspaces } from '../../workspace/workspaceStore.ts'
import {
  colorsOf, dateIn, dateText, dueOf, eventsOn, groupsOn, noticesOf, shortDate, shownOf, tasksOn, trouble, waiting, whenOf, type Color, type MyDay, type TenantDay,
} from './day.ts'
import type { MyDayObject } from './MyDayObject.ts'

export default function MyDayEditor({ registry }: EditorProps<MyDayObject>) {
  const zone = useViewerZone()
  const minute = useMinute()
  const today = dateIn(new Date(minute), zone)
  const { account } = useSession()
  const { data: day, error } = useQuery<MyDay>('myday.mine', { today, zone })
  const phone = useFormFactor() === 'phone' // its bar already says what is open
  const [failed, setFailed] = useState<string>()
  const [all, setAll] = useState<ReadonlySet<string>>(new Set()) // the groups shown whole

  // Opens something in its own tenant: here when this tab is in it, else
  // after switching, which asks about unsaved work first
  const open = (tenant: TenantDay, link?: string, notice?: string) => {
    setFailed(undefined)
    if (tenant.id === account?.tenantId) {
      if (notice) markRead(notice)
      if (link) void openWorkbenchLink(registry, link).then((opened) => opened || setFailed('Nothing here opens that.'))
      return
    }
    workspaces
      .switchTenant({ tenant: { id: tenant.id, name: tenant.name }, open: { link, read: notice } })
      .catch((err: Error) => setFailed(`${tenant.name} could not be opened: ${err.message}`))
  }

  if (error) return <Alert severity="error" sx={{ m: 2 }}>{error.message}</Alert>
  if (!day) return <LinearProgress aria-label="Loading" />
  const colors = colorsOf(day.tenants)
  const color = (t: TenantDay) => colors.get(t.id) ?? 'primary'
  const notices = noticesOf(day)
  const several = day.tenants.length > 1
  const loading = several ? 'Waiting for your tenants to answer…' : 'Loading…'
  return (
    <Box sx={{ height: '100%', overflow: 'auto', containerType: 'inline-size' }}>
      <Box sx={{ height: 4 }}>{waiting(day) && <LinearProgress aria-label="Waiting for a tenant" />}</Box>
      <Box sx={{ p: 2, maxWidth: 1200, mx: 'auto' }}>
        {!phone && <Typography variant="h5" component="h1">My day</Typography>}
        {several || day.tenants.some(trouble) ? (
          <Stack direction="row" useFlexGap sx={{ flexWrap: 'wrap', gap: 1, mt: 1, mb: 2 }} aria-label="Your tenants" role="list">
            {day.tenants.map((t) => <Legend key={t.id} tenant={t} color={color(t)} onOpen={() => open(t)} />)}
          </Stack>
        ) : <Box sx={{ mb: 2 }} />}
        {failed && <Alert severity="warning" onClose={() => setFailed(undefined)} sx={{ mb: 2 }}>{failed}</Alert>}
        <Box sx={{ display: 'grid', gap: 2, alignItems: 'start', gridTemplateColumns: 'minmax(0, 1fr)', '@container (min-width: 760px)': { gridTemplateColumns: 'minmax(0, 1fr) minmax(0, 1fr)' }, '@container (min-width: 1100px)': { gridTemplateColumns: 'repeat(3, minmax(0, 1fr))' } }}>
          {([['Today', day.today], ['Tomorrow', day.tomorrow]] as const).map(([title, date]) => {
            const events = eventsOn(day, date)
            const tasks = tasksOn(day, date)
            const groups = groupsOn(day, date)
            return (
              <Section key={title} title={title} note={dateText(date)}>
                {events.map((e) => (
                  <Row key={e.key} tenant={e.tenant} color={color(e.tenant)} several={several} title={e.title || 'Busy'} lines={[[whenOf(e, date, zone), e.location, e.calendar]]} onOpen={e.link ? () => open(e.tenant, e.link) : undefined} />
                ))}
                {tasks.length > 0 && <Heading first={events.length === 0}>Tasks due</Heading>}
                {tasks.map((x) => (
                  <Row
                    key={x.key} tenant={x.tenant} color={color(x.tenant)} several={several} title={x.title}
                    lines={[[x.due < day.today && `Overdue since ${shortDate(x.due)}`, x.priority && `${x.priority[0].toUpperCase()}${x.priority.slice(1)} priority`]]}
                    late={x.due < day.today} onOpen={() => open(x.tenant, x.link)}
                  />
                ))}
                {groups.map((g, i) => {
                  const { shown, hidden } = shownOf(g.items, all.has(`${date}/${g.key}`))
                  return (
                    <Box key={g.key}>
                      <Heading first={i + events.length + tasks.length === 0}>{g.title}</Heading>
                      {shown.map((x) => (
                        <Row key={x.key} tenant={x.tenant} color={color(x.tenant)} several={several} title={x.title} lines={[[dueOf(x, zone), x.detail]]} late={x.late} onOpen={x.link ? () => open(x.tenant, x.link) : undefined} />
                      ))}
                      {hidden > 0 && (
                        <Button size="small" aria-label={`Show ${hidden} more of ${g.title}`} onClick={() => setAll(new Set(all).add(`${date}/${g.key}`))} sx={{ minHeight: 44 }}>
                          {`Show ${hidden} more`}
                        </Button>
                      )}
                      {hidden === 0 && g.more > 0 && <Empty>{`And ${g.more} more.`}</Empty>}
                    </Box>
                  )
                })}
                {events.length + tasks.length + groups.length === 0 && <Empty>{waiting(day) ? loading : 'Nothing planned.'}</Empty>}
              </Section>
            )
          })}
          <Section title="Notifications" note={notices.length ? `${notices.length} not read` : undefined}>
            {notices.map((n) => (
              <Row key={n.key} tenant={n.tenant} color={color(n.tenant)} several={several} title={n.title} lines={[[n.body], [ago(n.created, minute)]]} onOpen={() => open(n.tenant, n.link, n.id)} />
            ))}
            {notices.length === 0 && <Empty>{waiting(day) ? loading : 'You have read everything.'}</Empty>}
          </Section>
        </Box>
      </Box>
    </Box>
  )
}

function Heading({ first, children }: { first: boolean; children: ReactNode }) {
  return <Typography variant="overline" component="h3" color="text.secondary" sx={{ px: 1, mt: first ? 0 : 1 }}>{children}</Typography>
}

function Empty({ children }: { children: ReactNode }) {
  return <Typography variant="body2" color="text.secondary" sx={{ px: 1, py: 1 }}>{children}</Typography>
}

function Section({ title, note, children }: { title: string; note?: string; children: ReactNode }) {
  return (
    <Paper variant="outlined" component="section" aria-label={title} sx={{ p: 1 }}>
      <Stack direction="row" spacing={1} sx={{ alignItems: 'baseline', px: 1, py: 0.5 }}>
        <Typography variant="h6" component="h2">{title}</Typography>
        <Typography variant="body2" color="text.secondary">{note}</Typography>
      </Stack>
      {children}
    </Paper>
  )
}

// One tenant with its colour, and what is wrong when it does not answer
function Legend({ tenant, color, onOpen }: { tenant: TenantDay; color: Color; onOpen: () => void }) {
  const wrong = trouble(tenant)
  return (
    <Stack direction="row" spacing={0.75} role="listitem" sx={{ alignItems: 'center', maxWidth: '100%' }}>
      <Chip
        variant="outlined"
        icon={<Box component="span" sx={{ width: 12, height: 12, borderRadius: '50%', bgcolor: `${color}.main`, flexShrink: 0 }} />}
        label={tenant.name}
        onClick={tenant.current ? undefined : onOpen}
        title={tenant.current ? 'You are here' : `Switch to ${tenant.name}`}
        sx={{ '& .MuiChip-icon': { ml: 1 } }}
      />
      {tenant.personal && <PersonalMark />}
      {wrong && <Typography variant="body2" color="warning.main" role="status">{wrong}</Typography>}
    </Stack>
  )
}

function Row({ tenant, color, several, title, lines, late, onOpen }: { tenant: TenantDay; color: Color; several: boolean; title: string; lines: (string | undefined | false)[][]; late?: boolean; onOpen?: () => void }) {
  const text = lines.map((l) => l.filter(Boolean).join(' · ')).filter(Boolean)
  const inside = (
    <>
      <Box aria-hidden sx={{ width: 4, alignSelf: 'stretch', borderRadius: 1, bgcolor: `${color}.main`, flexShrink: 0 }} />
      <Box sx={{ minWidth: 0, flexGrow: 1 }}>
        <Typography variant="body2" sx={{ fontWeight: 600, overflowWrap: 'anywhere' }}>{title}</Typography>
        {text.map((l, i) => (
          <Typography key={i} variant="body2" color={late && i === 0 ? 'error' : 'text.secondary'} sx={{ overflow: 'hidden', overflowWrap: 'anywhere', display: '-webkit-box', WebkitLineClamp: 2, WebkitBoxOrient: 'vertical' }}>{l}</Typography>
        ))}
      </Box>
      {several && <Typography variant="caption" color="text.secondary" noWrap sx={{ maxWidth: '35%', flexShrink: 0 }}>{tenant.name}</Typography>}
    </>
  )
  const sx = { display: 'flex', width: '100%', gap: 1.25, alignItems: 'flex-start', textAlign: 'left', px: 1, py: 0.75, minHeight: 44, borderRadius: 1 } as const
  if (!onOpen) return <Box sx={sx}>{inside}</Box>
  return <ButtonBase onClick={onOpen} sx={{ ...sx, '&:hover, &:focus-visible': { bgcolor: 'action.hover' } }}>{inside}</ButtonBase>
}
