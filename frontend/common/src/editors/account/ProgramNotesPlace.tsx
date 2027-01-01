import { useEffect, useState } from 'react'
import { Box, Button, FormControlLabel, MenuItem, Stack, Switch, TextField, Typography } from '@mui/material'
import type { ConnectedProgram, ProgramNotes } from '../../services/Programs.ts'
import { Chronicle, type Entry } from '../../services/Chronicle.ts'
import { Volume } from '../../services/Volume.ts'
import { useQuery } from '../../live/useQuery.ts'
import { useSession } from '../../session/session.ts'
import { placesFor, type Library } from './notesPlaces.ts'

// Where a connected program keeps what it learns and writes without the person
// saying yes each time: a Chronicle its own go under, and a Library for its
// documents, in the tenant the person is in. A new one of each is offered
// first. keep is given what makes them, which makes them once however often it
// is asked.
export function ProgramNotesPlace({ program, keep }: { program: ConnectedProgram; keep: (place: (() => Promise<ProgramNotes>) | null) => void }) {
  const { account } = useSession()
  const here = account?.tenantId ?? ''
  const { notes } = program
  const elsewhere = !!notes && notes.tenantId !== here
  const [choosing, setChoosing] = useState(false)
  const shown = choosing || (!!notes && !elsewhere)
  const volumes = useQuery<{ volumes: Library[] }>(shown ? 'kb.volumes' : undefined, {})
  const [entries, setEntries] = useState<Entry[]>()
  const [failed, setFailed] = useState<string>()
  const [chronicle, setChronicle] = useState<string>()
  const [library, setLibrary] = useState<string>()
  const name = `${program.name}'s notes`
  useEffect(() => {
    if (!shown) return
    let gone = false
    Chronicle.list().then(
      (r) => !gone && setEntries(r.entries ?? []),
      (err: Error) => !gone && setFailed(err.message),
    )
    return () => {
      gone = true
    }
  }, [shown, notes?.chronicle])

  const loading = !entries || !volumes.data
  const places = placesFor(name, account?.user.id, entries ?? [], volumes.data?.volumes ?? [])
  const under = chronicle ?? places.chronicle
  const shelf = library ?? places.library
  const tenant = (id: string) => account?.tenants.find((t) => t.id === id)?.name ?? 'another tenant'
  const kept = {
    chronicle: entries?.find((e) => e.id === notes?.chronicle)?.title,
    library: volumes.data?.volumes.find((v) => v.id === notes?.library)?.name,
  }
  const save = () => {
    setChoosing(false)
    let made: Promise<ProgramNotes> | undefined
    const make = async (): Promise<ProgramNotes> => {
      let entry = under
      if (!entry) {
        const r = await Chronicle.create({ type: 'note', title: name, shortSummary: `What ${program.name} learned while working with me. It keeps the entries under this one up to date itself.`, fullSummary: '', fullContext: '' })
        entry = r.entry?.id ?? ''
      }
      let volume = shelf
      if (!volume) {
        const path = { folders: [name] }
        await Volume.makeFolder({ path })
        volume = (await Volume.createVolume({ path })).volumeId ?? ''
      }
      return { tenantId: here, chronicle: entry, library: volume }
    }
    keep(() => (made ??= make()))
  }
  return (
    <Box>
      <FormControlLabel
        control={
          <Switch
            size="small"
            checked={!!notes || choosing}
            disabled={!program.changes && !notes}
            onChange={(_, on) => {
              setChoosing(on)
              if (!on && notes) keep(null)
            }}
          />
        }
        label={<Typography variant="body2">Keep its notes here without asking me</Typography>}
      />
      <Typography variant="caption" color="text.secondary" component="p">
        {!program.changes
          ? 'It may only look. To let it, connect it again and let it change what you approve.'
          : elsewhere
            ? `It keeps what it learns and writes in ${tenant(notes.tenantId)}. Everything else it changes still asks you first.`
            : notes
              ? loading
                ? 'It keeps what it learns and writes here.'
                : `It keeps what it learns under ${kept.chronicle ? `the Chronicle “${kept.chronicle}”` : 'a Chronicle that is not there any more'}, and what it writes in ${kept.library ? `the Library “${kept.library}”` : 'a Library that is not there any more'}. Your chats use both. Everything else it changes still asks you first.`
              : 'It keeps what it learns as Chronicles and what it writes as documents, so that your chats know it too. It changes only what it made.'}
      </Typography>
      {choosing && (
        <Stack spacing={1.5} sx={{ mt: 1 }}>
          <TextField select size="small" label="Under the Chronicle" value={loading ? '' : under} disabled={loading} slotProps={{ select: { displayEmpty: true }, inputLabel: { shrink: true } }} onChange={(e) => setChronicle(e.target.value)}>
            <MenuItem value="">A new one, {name}</MenuItem>
            {places.chronicles.map((e) => <MenuItem key={e.id} value={e.id}>{e.title}</MenuItem>)}
          </TextField>
          <TextField select size="small" label="In the Library" value={loading ? '' : shelf} disabled={loading} slotProps={{ select: { displayEmpty: true }, inputLabel: { shrink: true } }} onChange={(e) => setLibrary(e.target.value)}>
            <MenuItem value="">A new one, {name}</MenuItem>
            {places.libraries.map((v) => <MenuItem key={v.id} value={v.id}>{v.path}</MenuItem>)}
          </TextField>
          {failed && <Typography variant="caption" color="error">{failed}</Typography>}
          <Stack direction="row" spacing={1}>
            <Button size="small" variant="contained" disabled={loading} onClick={save}>Keep them there</Button>
            <Button size="small" onClick={() => setChoosing(false)}>Cancel</Button>
          </Stack>
        </Stack>
      )}
      {notes && !choosing && <Button size="small" onClick={() => setChoosing(true)}>Choose another place</Button>}
    </Box>
  )
}
