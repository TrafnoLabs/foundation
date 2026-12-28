// The Holidays page (forge 26l-5, documentation/People.md): the days off
// everybody in the tenant has, live, by their next day off. Changed with the
// people app's commands by those who may (its People manager role, the
// tenant's Owner and Administrators); everyone else reads them.

import { useState } from 'react'
import {
  Alert,
  Box,
  Button,
  Checkbox,
  Dialog,
  DialogActions,
  DialogContent,
  DialogTitle,
  FormControlLabel,
  IconButton,
  List,
  ListItem,
  ListItemText,
  MenuItem,
  Stack,
  TextField,
  Tooltip,
  Typography,
} from '@mui/material'
import AddIcon from '@mui/icons-material/Add'
import DeleteIcon from '@mui/icons-material/Delete'
import EditIcon from '@mui/icons-material/Edit'
import PlaylistAddIcon from '@mui/icons-material/PlaylistAdd'
import { dayText, isDate, lastDay, listed, observedText, repeatChoices, repeatText, usFederal, type Holiday, type Listed, type Observed, type Repeats } from '../../people/holidays.ts'
import { holidayResource, sendPeople, useHolidays } from '../../people/usePeople.ts'
import { live } from '../../live/LiveConnection.ts'
import ListSearchBox from '../../search/ListSearchBox.tsx'
import { useListSearch } from '../../search/useListSearch.ts'
import { newRecordId } from '../../services/Records.ts'
import { useCan } from '../../session/permissions.ts'
import { useSession } from '../../session/session.ts'

type Open = { dialog: 'edit'; holiday?: Holiday } | { dialog: 'remove'; holiday: Holiday } | { dialog: 'us' } | undefined

function HolidaysEditor() {
  const { account } = useSession()
  const can = useCan()
  const { holidays, days, loading, failed } = useHolidays()
  const [open, setOpen] = useState<Open>()
  const mayEdit = can('record.create', holidayResource(account?.tenantId ?? '1'))
  const rows = listed(holidays, days)
  const { shown, box, needed } = useListSearch(rows, (h) => ({ id: h.id, title: h.name, text: repeatText(h.repeats, h.date) }))
  const close = () => setOpen(undefined)

  return (
    <Box sx={{ height: '100%', overflow: 'auto', p: 2 }}>
      <Stack spacing={2} sx={{ maxWidth: 760 }}>
        <Box>
          <Typography variant="h6" component="h1">Holidays</Typography>
          <Typography variant="body2" color="text.secondary">
            Days off for everybody here. Meeting times, booking pages and planned tasks leave them out, each in the person's own time zone. Anybody's own time off is in their account.
          </Typography>
        </Box>
        {failed && (
          <Alert severity="info">This tenant's People app is from before holidays. Update Calendar in Administration › Tenants › Applications, which updates People too, then open this page again.</Alert>
        )}
        {mayEdit && !failed && (
          <Stack direction="row" sx={{ flexWrap: 'wrap', gap: 1 }}>
            <Button variant="contained" startIcon={<AddIcon />} onClick={() => setOpen({ dialog: 'edit' })}>Add holiday</Button>
            <Button startIcon={<PlaylistAddIcon />} onClick={() => setOpen({ dialog: 'us' })}>Add US federal holidays</Button>
          </Stack>
        )}
        {needed && <ListSearchBox {...box} label="Search holidays" />}
        {!loading && !failed && rows.length === 0 && <Typography color="text.secondary">No holidays yet.</Typography>}
        <List disablePadding aria-label="Holidays">
          {shown.map((h) => (
            <Row key={h.id} holiday={h} mayEdit={mayEdit} onEdit={() => setOpen({ dialog: 'edit', holiday: h })} onRemove={() => setOpen({ dialog: 'remove', holiday: h })} />
          ))}
        </List>
      </Stack>
      {open?.dialog === 'edit' && <HolidayDialog holiday={open.holiday} onClose={close} />}
      {open?.dialog === 'remove' && <RemoveDialog holiday={open.holiday} onClose={close} />}
      {open?.dialog === 'us' && <FederalDialog have={holidays} onClose={close} />}
    </Box>
  )
}

const touch = { width: { xs: 44, sm: 34 }, height: { xs: 44, sm: 34 } }

function Row({ holiday: h, mayEdit, onEdit, onRemove }: { holiday: Listed; mayEdit: boolean; onEdit: () => void; onRemove: () => void }) {
  const over = !h.next && h.repeats === 'once' && h.date < new Date().toISOString().slice(0, 10)
  const day = h.next?.date ?? h.date
  const until = h.days > 1 ? ` for ${h.days} days` : ''
  const moved = h.next?.moved ? ` (in place of ${dayText(h.next.moved, { weekday: 'long', month: 'short', day: 'numeric' })})` : ''
  return (
    <ListItem
      divider
      disableGutters
      sx={{ gap: 1, alignItems: 'center', opacity: over ? 0.6 : 1 }}
    >
      <Typography variant="body2" sx={{ width: { xs: 104, sm: 150 }, flexShrink: 0 }}>{dayText(day)}</Typography>
      <ListItemText primary={h.name} secondary={`${over ? 'Over' : repeatText(h.repeats, h.date)}${until}${moved}`} />
      {mayEdit && (
        <Stack direction="row">
          <Tooltip title="Change"><IconButton sx={touch} aria-label={`Change ${h.name}`} onClick={onEdit}><EditIcon fontSize="small" /></IconButton></Tooltip>
          <Tooltip title="Remove"><IconButton sx={touch} aria-label={`Remove ${h.name}`} onClick={onRemove}><DeleteIcon fontSize="small" /></IconButton></Tooltip>
        </Stack>
      )}
    </ListItem>
  )
}

// useSending runs a dialog's commands once, closing it when they are done
function useSending(onClose: () => void) {
  const [busy, setBusy] = useState(false)
  const [error, setError] = useState('')
  const send = async (work: () => Promise<unknown>) => {
    setBusy(true)
    setError('')
    try {
      await work()
      onClose()
    } catch (err) {
      setError((err as Error).message)
      setBusy(false)
    }
  }
  return { busy, error, send }
}

function HolidayDialog({ holiday, onClose }: { holiday?: Holiday; onClose: () => void }) {
  const [id] = useState(() => holiday?.id ?? newRecordId())
  const [name, setName] = useState(holiday?.name ?? '')
  const [date, setDate] = useState(holiday?.date ?? '')
  const [until, setUntil] = useState(holiday && holiday.days > 1 ? lastDay(holiday) : '')
  const [repeats, setRepeats] = useState<Repeats>(holiday?.repeats ?? 'once')
  const [observed, setObserved] = useState<Observed>(holiday?.observed ?? 'same')
  const { busy, error, send } = useSending(onClose)
  const choices = repeatChoices(date)
  const comes = choices.includes(repeats) ? repeats : 'once'
  const several = until !== '' && until !== date
  const ends = until !== '' && (!isDate(until) || until < date) ? 'Not before the first day' : ''
  const ready = name.trim() !== '' && isDate(date) && !ends

  // a new first day keeps how long the holiday lasts
  const move = (next: string) => {
    if (until && isDate(date) && isDate(next)) setUntil(lastDay({ date: next, days: Math.round((Date.parse(until) - Date.parse(date)) / 86_400_000) + 1 }))
    setDate(next)
  }
  const save = () =>
    send(async () => {
      const all = { name: name.trim(), date, until: until || date, repeats: comes, observed: several ? 'same' : observed }
      if (!holiday) return sendPeople('people.holiday.add', id, all)
      // only what changed here, so that somebody else's change stays
      const was: typeof all = { name: holiday.name, date: holiday.date, until: lastDay(holiday), repeats: holiday.repeats, observed: holiday.observed }
      const args = Object.fromEntries(Object.entries(all).filter(([k, v]) => was[k as keyof typeof all] !== v))
      if (Object.keys(args).length) await sendPeople('people.holiday.update', id, args)
    })

  return (
    <Dialog open onClose={onClose} fullWidth maxWidth="xs">
      <DialogTitle>{holiday ? 'Change holiday' : 'Add holiday'}</DialogTitle>
      <DialogContent>
        <Stack component="form" id="holiday" spacing={2} sx={{ pt: 1 }} onSubmit={(e) => { e.preventDefault(); if (ready && !busy) void save() }}>
          <TextField label="Name" value={name} onChange={(e) => setName(e.target.value)} autoFocus required slotProps={{ htmlInput: { maxLength: 200 } }} />
          <Stack direction={{ xs: 'column', sm: 'row' }} spacing={2}>
            <TextField label="First day" type="date" value={date} onChange={(e) => move(e.target.value)} required fullWidth slotProps={{ inputLabel: { shrink: true } }} />
            <TextField label="Last day" type="date" value={until || date} onChange={(e) => setUntil(e.target.value)} fullWidth error={!!ends} helperText={ends || undefined} slotProps={{ inputLabel: { shrink: true } }} />
          </Stack>
          <TextField select label="Comes back" value={comes} onChange={(e) => setRepeats(e.target.value as Repeats)} disabled={!isDate(date)}>
            {choices.map((c) => <MenuItem key={c} value={c}>{c === 'once' ? 'Only this once' : repeatText(c, date)}</MenuItem>)}
          </TextField>
          {comes === 'yearly' && !several && (
            <TextField select label="On a weekend, the day off is" value={observed} onChange={(e) => setObserved(e.target.value as Observed)}>
              {(Object.keys(observedText) as Observed[]).map((o) => <MenuItem key={o} value={o}>{observedText[o]}</MenuItem>)}
            </TextField>
          )}
          {error && <Alert severity="error">{error}</Alert>}
        </Stack>
      </DialogContent>
      <DialogActions>
        <Button onClick={onClose}>Cancel</Button>
        <Button type="submit" form="holiday" variant="contained" disabled={!ready || busy}>{holiday ? 'Save' : 'Add'}</Button>
      </DialogActions>
    </Dialog>
  )
}

function RemoveDialog({ holiday, onClose }: { holiday: Holiday; onClose: () => void }) {
  const { busy, error, send } = useSending(onClose)
  return (
    <Dialog open onClose={onClose} fullWidth maxWidth="xs">
      <DialogTitle>Remove {holiday.name}?</DialogTitle>
      <DialogContent>
        <Typography>{holiday.repeats === 'once' ? 'It is a working day again.' : 'It is a working day again, every year.'}</Typography>
        {error && <Alert severity="error" sx={{ mt: 2 }}>{error}</Alert>}
      </DialogContent>
      <DialogActions>
        <Button onClick={onClose}>Cancel</Button>
        <Button color="error" variant="contained" disabled={busy} onClick={() => void send(() => sendPeople('people.holiday.remove', holiday.id, {}))}>Remove</Button>
      </DialogActions>
    </Dialog>
  )
}

// FederalDialog adds the US federal holidays chosen; one with the name of a
// holiday already here is left alone
function FederalDialog({ have, onClose }: { have: Holiday[]; onClose: () => void }) {
  const [offered] = useState(() => usFederal(new Date().getFullYear()).map((h) => ({ ...h, id: newRecordId() })))
  const [left, setLeft] = useState<Set<string>>(new Set())
  const { busy, error, send } = useSending(onClose)
  const here = new Set(have.map((h) => h.name.toLowerCase()))
  const chosen = offered.filter((h) => !here.has(h.name.toLowerCase()) && !left.has(h.id))
  const toggle = (id: string) => setLeft((s) => {
    const next = new Set(s)
    if (!next.delete(id)) next.add(id)
    return next
  })
  const add = () => send(() => live.gesture(() => Promise.all(chosen.map(({ id, ...args }) => sendPeople('people.holiday.add', id, args)))))
  return (
    <Dialog open onClose={onClose} fullWidth maxWidth="xs">
      <DialogTitle>Add US federal holidays</DialogTitle>
      <DialogContent>
        <Typography variant="body2" color="text.secondary" sx={{ mb: 1 }}>They come back every year. One that falls on a weekend is off on the nearest weekday.</Typography>
        <Stack>
          {offered.map((h) => {
            const already = here.has(h.name.toLowerCase())
            return (
              <FormControlLabel
                key={h.id}
                disabled={already}
                control={<Checkbox checked={already || !left.has(h.id)} onChange={() => toggle(h.id)} />}
                label={<>{h.name} <Typography component="span" variant="body2" color="text.secondary">{already ? 'already here' : repeatText(h.repeats, h.date).replace(/^Every /, '')}</Typography></>}
              />
            )
          })}
        </Stack>
        {error && <Alert severity="error">{error}</Alert>}
      </DialogContent>
      <DialogActions>
        <Button onClick={onClose}>Cancel</Button>
        <Button variant="contained" disabled={busy || chosen.length === 0} onClick={() => void add()}>{chosen.length === 1 ? 'Add 1 holiday' : `Add ${chosen.length} holidays`}</Button>
      </DialogActions>
    </Dialog>
  )
}

export default HolidaysEditor
