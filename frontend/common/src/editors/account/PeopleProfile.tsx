// The Account editor's People sections (forge 26l-3a): where and when the
// person works (zone, working hours), what others see on their card
// (pronouns, title, phone, picture) and their planned time away. Saved
// with the people app's commands, each for the person themselves.

import { useEffect, useMemo, useState, type ReactNode } from 'react'
import { Alert, Autocomplete, Avatar, Box, Button, IconButton, List, ListItem, ListItemText, Stack, TextField, Tooltip, Typography } from '@mui/material'
import AddIcon from '@mui/icons-material/Add'
import ArrowDownwardIcon from '@mui/icons-material/ArrowDownward'
import ArrowUpwardIcon from '@mui/icons-material/ArrowUpward'
import DeleteIcon from '@mui/icons-material/Delete'
import { days, dayNames, neighbour, withDay, type Day, type Span, type WorkingHours } from '../../people/status.ts'
import { EntityProfile, sendPeople, useHolidays, useMe, useMyAways, useMyProfile } from '../../people/usePeople.ts'
import { dayText } from '../../people/holidays.ts'
import { AwayDialog } from '../../people/StatusMenu.tsx'
import { browserTimeZone, useViewerZone } from '../../time/zone.ts'
import { stampText } from '../../time/format.ts'
import { behind } from '../../people/status.ts'
import { Records, fileUrl } from '../../services/Records.ts'

const zones: string[] = (() => {
  try {
    return (Intl as unknown as { supportedValuesOf(k: string): string[] }).supportedValuesOf('timeZone')
  } catch {
    return [browserTimeZone(), 'UTC']
  }
})()

type Notice = { severity: 'success' | 'error'; text: string } | undefined

const fields = ['zone', 'workingHours', 'pronouns', 'title', 'phone'] as const

// WorkingTime edits the person's profile: zone, working hours, pronouns,
// title, phone and picture
export function WorkingTime() {
  const me = useMe()
  const { profile, missing } = useMyProfile()
  const [zone, setZone] = useState('')
  const [hours, setHours] = useState<WorkingHours>({})
  const [pronouns, setPronouns] = useState('')
  const [title, setTitle] = useState('')
  const [phone, setPhone] = useState('')
  const [notice, setNotice] = useState<Notice>()
  // the form follows the profile until the person edits it
  const [loadedFrom, setLoadedFrom] = useState<string>()
  const stamp = JSON.stringify(profile ?? null)
  useEffect(() => {
    if (profile === undefined || stamp === loadedFrom) return
    setLoadedFrom(stamp)
    setZone(profile?.zone ?? '')
    setHours(profile?.workingHours ?? {})
    setPronouns(profile?.pronouns ?? '')
    setTitle(profile?.title ?? '')
    setPhone(profile?.phone ?? '')
  }, [profile, stamp, loadedFrom])

  const values = { zone, workingHours: hours, pronouns, title, phone }
  const changes = useMemo(() => {
    const set: Record<string, unknown> = {}
    for (const f of fields) {
      const was = profile?.[f] ?? (f === 'workingHours' ? {} : '')
      if (JSON.stringify(was) !== JSON.stringify(values[f])) set[f] = f === 'workingHours' && Object.keys(hours).length === 0 ? null : values[f]
    }
    return set
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [profile, zone, hours, pronouns, title, phone])

  if (missing) return null // no People app here
  const save = async () => {
    try {
      await sendPeople('people.profile.update', me, { set: changes })
      setNotice({ severity: 'success', text: 'Saved' })
    } catch (err) {
      setNotice({ severity: 'error', text: (err as Error).message })
    }
  }
  const setDay = (d: Day, spans: Span[]) => setHours(withDay(hours, d, spans))
  const upload = async (file: File) => {
    try {
      const r = await Records.upload(EntityProfile, file)
      if (r.file) await sendPeople('people.profile.update', me, { set: { avatar: r.file } })
    } catch (err) {
      setNotice({ severity: 'error', text: (err as Error).message })
    }
  }
  const picture = profile?.avatar?.id ? fileUrl(EntityProfile, me, 'avatar', profile.avatar.id) : undefined

  return (
    <Stack spacing={2} sx={{ maxWidth: 600 }}>
      <Typography variant="h6" component="h2">Where and when you work</Typography>
      <Typography variant="body2" color="text.secondary">
        Others see your local time and whether you are working on your card, and meetings are proposed inside your hours.
      </Typography>
      <Stack direction="row" spacing={1} sx={{ alignItems: 'center' }}>
        <Autocomplete
          options={zones}
          value={zone || null}
          onChange={(_, v) => setZone(v ?? '')}
          renderInput={(p) => <TextField {...p} label="Time zone" helperText={zone ? `Now ${stampText(new Date(), 'time', { zone })}` : 'Not set: times show in this computer\'s zone'} />}
          sx={{ flex: 1 }}
        />
        {zone !== browserTimeZone() && <Button onClick={() => setZone(browserTimeZone())}>Use this computer's</Button>}
      </Stack>
      <Box>
        <Typography variant="subtitle2" sx={{ mb: 1 }}>Working hours</Typography>
        <Stack spacing={1}>
          {days.map((d) => (
            <DayHours key={d} day={d} spans={hours[d] ?? []} onChange={(s) => setDay(d, s)} onCopy={(to) => setDay(to, hours[d] ?? [])} />
          ))}
        </Stack>
        {Object.keys(hours).length === 0 && (
          <Typography variant="caption" color="text.secondary">No hours set: the tenant's default working hours apply.</Typography>
        )}
      </Box>
      <Stack direction="row" spacing={1}>
        <TextField label="Pronouns" value={pronouns} onChange={(e) => setPronouns(e.target.value)} placeholder="she/her" sx={{ width: 140 }} />
        <TextField label="Title" value={title} onChange={(e) => setTitle(e.target.value)} fullWidth />
      </Stack>
      <TextField label="Phone" value={phone} onChange={(e) => setPhone(e.target.value)} sx={{ maxWidth: 260 }} />
      <Stack direction="row" spacing={2} sx={{ alignItems: 'center' }}>
        <Avatar src={picture} sx={{ width: 48, height: 48 }} />
        <Button component="label">
          {picture ? 'Change picture' : 'Add a picture'}
          <input hidden type="file" accept="image/png,image/jpeg,image/webp" onChange={(e) => { const f = e.target.files?.[0]; if (f) void upload(f) }} />
        </Button>
        {picture && <Button color="inherit" onClick={() => void sendPeople('people.profile.update', me, { set: { avatar: null } })}>Remove</Button>}
      </Stack>
      {notice && <Alert severity={notice.severity}>{notice.text}</Alert>}
      <Box>
        <Button variant="contained" disabled={Object.keys(changes).length === 0} onClick={() => void save()}>Save</Button>
      </Box>
    </Stack>
  )
}

// a day's buttons are large enough for a finger on a phone
const touch = { width: { xs: 44, sm: 30 }, height: { xs: 44, sm: 30 } }

// DayHours is one weekday's working spans, any number, with buttons that copy
// them over the day above or below. On a phone the hours are under the day's
// name and buttons.
function DayHours({ day, spans, onChange, onCopy }: { day: Day; spans: Span[]; onChange: (s: Span[]) => void; onCopy: (to: Day) => void }) {
  const set = (i: number, part: keyof Span, v: string) => onChange(spans.map((s, j) => (j === i ? { ...s, [part]: v } : s)))
  return (
    <Box sx={{ display: 'flex', flexWrap: { xs: 'wrap', sm: 'nowrap' }, gap: 1, alignItems: 'center', minHeight: 40 }}>
      <Typography variant="body2" sx={{ width: 96, flexShrink: 0 }}>{dayNames[day]}</Typography>
      {spans.length === 0 && <Typography variant="body2" color="text.secondary" sx={{ width: { sm: 90 } }}>Off</Typography>}
      <Stack spacing={1} sx={{ order: { xs: 1, sm: 0 }, width: { xs: '100%', sm: 'auto' }, display: spans.length ? 'flex' : 'none' }}>
        {spans.map((s, i) => (
          <Stack key={i} direction="row" spacing={1} sx={{ alignItems: 'center' }}>
            <TextField size="small" type="time" value={s.start} onChange={(e) => set(i, 'start', e.target.value)} slotProps={{ htmlInput: { 'aria-label': `${dayNames[day]} from` } }} />
            <Typography variant="body2">to</Typography>
            <TextField size="small" type="time" value={s.end === '24:00' ? '23:59' : s.end} onChange={(e) => set(i, 'end', e.target.value === '23:59' ? '24:00' : e.target.value)} slotProps={{ htmlInput: { 'aria-label': `${dayNames[day]} until` } }} />
            <Tooltip title="Remove these hours">
              <IconButton size="small" aria-label={`Remove ${dayNames[day]} ${s.start} to ${s.end}`} onClick={() => onChange(spans.filter((_, j) => j !== i))}><DeleteIcon fontSize="small" /></IconButton>
            </Tooltip>
          </Stack>
        ))}
      </Stack>
      <Tooltip title={`Add hours on ${dayNames[day]}`}>
        <IconButton size="small" sx={{ ...touch, ml: { xs: 'auto', sm: 0 } }} aria-label={`Add hours on ${dayNames[day]}`} onClick={() => onChange([...spans, spans.length ? { start: '13:00', end: '17:00' } : { start: '09:00', end: '17:00' }])}><AddIcon fontSize="small" /></IconButton>
      </Tooltip>
      <Stack direction="row" sx={{ ml: { sm: 'auto' } }}>
        <CopyDay day={day} to={neighbour(day, -1)} icon={<ArrowUpwardIcon fontSize="small" />} onCopy={onCopy} />
        <CopyDay day={day} to={neighbour(day, 1)} icon={<ArrowDownwardIcon fontSize="small" />} onCopy={onCopy} />
      </Stack>
    </Box>
  )
}

// CopyDay copies a day's hours over the day beside it; at the week's ends it
// keeps its place empty, so the buttons stay in line
function CopyDay({ day, to, icon, onCopy }: { day: Day; to?: Day; icon: ReactNode; onCopy: (to: Day) => void }) {
  if (!to) return <Box sx={{ width: { xs: 44, sm: 30 } }} />
  const label = `Copy ${dayNames[day]} to ${dayNames[to]}`
  return (
    <Tooltip title={label}>
      <IconButton size="small" sx={touch} aria-label={label} onClick={() => onCopy(to)}>{icon}</IconButton>
    </Tooltip>
  )
}

// TimeAway lists the person's planned away periods, with Plan time away
export function TimeAway() {
  const me = useMe()
  const { profile, missing } = useMyProfile()
  const aways = useMyAways()
  const viewer = useViewerZone()
  const zone = profile?.zone || viewer
  const [adding, setAdding] = useState(false)
  const [error, setError] = useState('')
  if (missing || !me) return null
  const when = (a: { start: string; end: string; allDay?: boolean }) =>
    a.allDay
      ? `${stampText(a.start, 'date', { zone })} – ${stampText(new Date(Date.parse(a.end) - 1), 'date', { zone })}`
      : `${stampText(a.start, 'dateTime', { zone })} – ${stampText(a.end, 'dateTime', { zone })}`
  return (
    <Stack spacing={1} sx={{ maxWidth: 560 }}>
      <Typography variant="h6" component="h2">Time away</Typography>
      {aways.length === 0 && <Typography variant="body2" color="text.secondary">Nothing planned.</Typography>}
      <List dense disablePadding>
        {aways.map((a) => (
          <ListItem
            key={a._id}
            disableGutters
            secondaryAction={
              a.source !== 'hr' && (
                <IconButton aria-label={`Remove time away ${when(a)}`} onClick={() => sendPeople('people.away.remove', a._id, {}).catch((err: Error) => setError(err.message))}>
                  <DeleteIcon fontSize="small" />
                </IconButton>
              )
            }
          >
            <ListItemText primary={when(a)} secondary={a.message || (a.source === 'hr' ? 'Approved time off' : undefined)} />
          </ListItem>
        ))}
      </List>
      {error && <Alert severity="error">{error}</Alert>}
      <Box>
        <Button startIcon={<AddIcon />} onClick={() => setAdding(true)}>Plan time away</Button>
      </Box>
      {adding && <AwayDialog zone={zone} onClose={() => setAdding(false)} />}
      <Typography variant="caption" color="text.secondary">Times are in {zone}{zone !== viewer ? ` (${behind(zone, viewer, Date.now())})` : ''}.</Typography>
    </Stack>
  )
}

// NextHolidays are the tenant's next days off, which its working hours leave
// out already; nothing while there are none
export function NextHolidays() {
  const { days } = useHolidays()
  if (days.length === 0) return null
  return (
    <Stack spacing={1} sx={{ maxWidth: 560 }}>
      <Typography variant="h6" component="h2">Holidays</Typography>
      <Typography variant="body2" color="text.secondary">Days off for everybody here. You need not plan time away for them.</Typography>
      <List dense disablePadding aria-label="Next holidays">
        {days.slice(0, 5).map((d) => (
          <ListItem key={`${d.holiday}-${d.date}`} disableGutters>
            <ListItemText primary={d.name} secondary={dayText(d.date)} />
          </ListItem>
        ))}
      </List>
    </Stack>
  )
}
