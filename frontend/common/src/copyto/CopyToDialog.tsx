import { useEffect, useState } from 'react'
import { Alert, Autocomplete, Box, Button, Dialog, DialogActions, DialogContent, DialogTitle, FormControl, FormControlLabel, FormLabel, LinearProgress, Radio, RadioGroup, Stack, TextField, Typography } from '@mui/material'
import { CopyTo, type Copied, type CopyLook, type CopyPlace } from '../services/CopyTo.ts'
import { workspaces } from '../workspace/workspaceStore.ts'
import { placeFirst, ready, targetFirst, type Wanted } from './thing.ts'

const named: Record<Wanted['kind'], string> = { page: 'page', task: 'task', idea: 'idea', event: 'event', file: 'file' }

function Lines({ title, lines }: { title: string; lines: string[] }) {
  return (
    <Box sx={{ flex: 1, minWidth: 220 }}>
      <Typography variant="subtitle2" component="h3">{title}</Typography>
      <Box component="ul" sx={{ m: 0, pl: 2.5 }}>
        {lines.map((l) => <Typography key={l} component="li" variant="body2">{l}</Typography>)}
      </Box>
    </Box>
  )
}

// Copying one thing into another tenant of the person's (forge 79c-3): says
// what goes and what stays before anything does.
export default function CopyToDialog({ kind, id, onClose }: Wanted & { onClose: () => void }) {
  const [look, setLook] = useState<CopyLook>()
  const [to, setTo] = useState('')
  const [place, setPlace] = useState('')
  const [busy, setBusy] = useState(false)
  const [error, setError] = useState<string>()
  const [done, setDone] = useState<Copied>()
  useEffect(() => {
    let here = true
    CopyTo.look(kind, id).then((l) => {
      if (!here) return
      const first = targetFirst(l)
      setLook(l)
      setTo(first)
      setPlace(placeFirst(l.tenants.find((t) => t.id === first)))
    }, (err: Error) => here && setError(err.message))
    return () => { here = false }
  }, [kind, id])

  const target = look?.tenants.find((t) => t.id === to)
  const at = target?.places.find((p) => p.id === place)
  const choose = (tenant: string) => {
    setTo(tenant)
    setPlace(placeFirst(look?.tenants.find((t) => t.id === tenant)))
    setError(undefined)
  }
  const copy = async () => {
    setBusy(true)
    setError(undefined)
    try {
      setDone(await CopyTo.copy(kind, id, to, place))
    } catch (err) {
      setError((err as Error).message)
    }
    setBusy(false)
  }
  const openThere = () => {
    if (!target || !done) return
    onClose()
    // It asks about unsaved work first, in a dialog of its own
    workspaces.switchTenant({ tenant: { id: target.id, name: target.name }, open: { link: done.link } }).catch(() => undefined)
  }

  return (
    <Dialog open onClose={busy ? undefined : onClose} fullWidth maxWidth="sm" aria-labelledby="copy-to">
      <DialogTitle id="copy-to">{done ? 'Copied' : look ? `Copy “${look.title}” to…` : `Copy this ${named[kind]} to…`}</DialogTitle>
      <DialogContent>
        {done && target ? (
          <Stack spacing={2}>
            <Typography>{`“${look?.title}” is in ${target.name} now${at ? `, in ${at.name}` : ''}. The one here is as it was, and what is changed in one does not reach the other.`}</Typography>
            {!!done.left?.length && <Alert severity="warning">{`These files could not be copied: ${new Intl.ListFormat('en').format(done.left)}.`}</Alert>}
          </Stack>
        ) : (
          <Stack spacing={2}>
            {!look && !error && <LinearProgress aria-label="Looking at what goes" />}
            {look && (
              <>
                <FormControl>
                  <FormLabel id="copy-to-tenant">Where to</FormLabel>
                  <RadioGroup aria-labelledby="copy-to-tenant" value={to} onChange={(e) => choose(e.target.value)}>
                    {look.tenants.map((t) => (
                      <FormControlLabel key={t.id} value={t.id} disabled={!!t.problem || busy} control={<Radio size="small" />}
                        label={<>{t.name}{(t.problem || t.personal) && <Typography variant="body2" color="text.secondary">{t.problem ?? 'Your personal tenant'}</Typography>}</>} />
                    ))}
                  </RadioGroup>
                </FormControl>
                {look.where && target && (
                  // Searched by words alone: these names are the other tenant's,
                  // and a search by meaning would show them to this one's model
                  <Autocomplete<CopyPlace, false, true> key={target.id} disableClearable size="small" options={target.places} value={at ?? (null as unknown as CopyPlace)} disabled={busy}
                    getOptionLabel={(p) => p.name} getOptionKey={(p) => p.id} isOptionEqualToValue={(a, b) => a.id === b.id}
                    onChange={(_, p) => setPlace(p.id)} renderInput={(params) => <TextField {...params} label={`${look.where} in ${target.name}`} />} />
                )}
                <Stack direction="row" useFlexGap spacing={2} sx={{ flexWrap: 'wrap' }}>
                  <Lines title="Goes along" lines={look.goes} />
                  {look.stays.length > 0 && <Lines title="Stays here" lines={look.stays} />}
                </Stack>
                {look.closed && target && !at?.closed && (look.where === undefined || at) && <Alert severity="warning">{`This ${named[kind]} is closed to AI here. ${at?.name ?? target.name} in ${target.name} is not, so AI there may read the copy.`}</Alert>}
                {target && !target.personal && <Alert severity="info">{`The copy belongs to ${target.name}. Whoever may see what is kept there may see it, and you cannot take it back once you have left.`}</Alert>}
                <Typography variant="body2" color="text.secondary">This makes a copy, not a link. Neither says where the other is.</Typography>
              </>
            )}
            {error && <Alert severity="error">{error}</Alert>}
          </Stack>
        )}
      </DialogContent>
      <DialogActions>
        {done ? (
          <>
            <Button onClick={openThere}>Open it there</Button>
            <Button variant="contained" autoFocus onClick={onClose}>Done</Button>
          </>
        ) : (
          <>
            <Button onClick={onClose} disabled={busy}>{look ? 'Cancel' : 'Close'}</Button>
            <Button variant="contained" loading={busy} disabled={!ready(look, target, place)} onClick={() => void copy()}>Copy</Button>
          </>
        )}
      </DialogActions>
    </Dialog>
  )
}
