// Administration › Sign-ups (forge 88k-2): who has a place in the free
// trial, giving one, which mails its link, and taking one back. Whether the
// public page is open, and how many places there are, are settings.

import { useState, type FormEvent } from 'react'
import {
  Alert, Button, Chip, CircularProgress, Dialog, DialogActions, DialogContent, DialogTitle, MenuItem, Stack, Table, TableBody, TableCell, TableHead, TableRow, TextField, Typography,
} from '@mui/material'
import { SignUps, useTrialPlaces, type TrialPlace, type TrialPlaces } from '../../services/SignUps.ts'
import ListSearchBox from '../../search/ListSearchBox.tsx'
import { useListSearch } from '../../search/useListSearch.ts'
import { TimeStamp } from '../../time/TimeStamp.tsx'
import { useCan } from '../../session/permissions.ts'
import { AtTheCard, HowItGoes, ReportedPages } from './SignUpFigures.tsx'
import { giveAsk, type GiveAsk } from './askToGive.ts'

const standing: Record<TrialPlace['kind'], { label: string; color: 'default' | 'info' | 'success' }> = {
  offered: { label: 'Offered', color: 'default' },
  card: { label: 'Giving a card', color: 'info' },
  running: { label: 'Trial running', color: 'success' },
}

function GiveDialog({ data, who, onClose, onGiven }: { data: TrialPlaces; who?: GiveAsk; onClose: () => void; onGiven: (said: string) => void }) {
  const [email, setEmail] = useState(who?.email ?? '')
  const [name, setName] = useState(who?.name ?? '')
  const [bundle, setBundle] = useState(data.bundles.some((b) => b.id === who?.bundle) ? who!.bundle! : '')
  const [error, setError] = useState<string>()
  const [busy, setBusy] = useState(false)
  const give = async (e: FormEvent) => {
    e.preventDefault()
    setBusy(true)
    setError(undefined)
    try {
      onGiven(await SignUps.give({ email: email.trim(), name: name.trim(), bundle }))
    } catch (err) {
      setError((err as Error).message)
      setBusy(false)
    }
  }
  return (
    <Dialog open onClose={busy ? undefined : onClose} fullWidth maxWidth="sm" aria-labelledby="give-title">
      <form onSubmit={(e) => void give(e)}>
        <DialogTitle id="give-title">Give a place in the free trial</DialogTitle>
        <DialogContent>
          <Stack spacing={2} sx={{ pt: 1 }}>
            <Typography variant="body2" color="text.secondary">
              They get an email with a link to start, which works for {data.offerDays} days. You can give a place even when trials are closed or every place is taken.
            </Typography>
            <TextField label="Email" type="email" required autoFocus value={email} onChange={(e) => setEmail(e.target.value)} />
            <TextField label="Name" value={name} onChange={(e) => setName(e.target.value)} />
            <TextField
              select
              label="Bundle"
              value={bundle}
              onChange={(e) => setBundle(e.target.value)}
              slotProps={{ select: { displayEmpty: true }, inputLabel: { shrink: true } }}
            >
              <MenuItem value="">They choose</MenuItem>
              {data.bundles.map((b) => <MenuItem key={b.id} value={b.id}>{b.name}</MenuItem>)}
            </TextField>
            {error && <Alert severity="error">{error}</Alert>}
          </Stack>
        </DialogContent>
        <DialogActions>
          <Button onClick={onClose} disabled={busy}>Cancel</Button>
          <Button type="submit" variant="contained" disabled={busy || !email.trim()}>Give and email the link</Button>
        </DialogActions>
      </form>
    </Dialog>
  )
}

function said(data: TrialPlaces): string {
  const trials = data.trials !== 'open'
    ? 'Free trials are closed: only people you give a place can start one.'
    : data.places === 0
      ? 'Free trials are open with no places: everyone joins the waiting list, and you give each place.'
      : `Free trials are open, with ${data.places === 1 ? 'one place' : `${data.places} places`}. ${Math.min(data.held.length, data.places)} taken.`
  return `${trials} ${data.subscribe ? 'Anybody can subscribe without a trial.' : 'Subscribing without a trial is closed.'}`
}

export default function SignUpsEditor() {
  const { data, error } = useTrialPlaces()
  const ask = giveAsk.use()
  const mayStop = useCan()('config.write', 'app')
  const [giving, setGiving] = useState(false)
  const [notice, setNotice] = useState<{ severity: 'success' | 'error'; text: string }>()
  const [busy, setBusy] = useState('')
  const nameOf = (id: string) => (id ? (data?.bundles.find((b) => b.id === id)?.name ?? id) : 'They choose')
  const { shown, box } = useListSearch(data?.held ?? [], (p) => ({ id: p.id, title: p.name || p.email, keywords: p.email, text: `${nameOf(p.bundle)} ${standing[p.kind].label}` }))

  if (error) return <Alert severity="error" sx={{ m: 2 }}>{error.message}</Alert>
  if (!data) return <CircularProgress size={24} sx={{ m: 2 }} aria-label="Loading" />
  const act = async (id: string, op: () => Promise<string>) => {
    setBusy(id)
    setNotice(undefined)
    try {
      const text = await op()
      if (text) setNotice({ severity: 'success', text })
    } catch (err) {
      setNotice({ severity: 'error', text: (err as Error).message })
    } finally {
      setBusy('')
    }
  }
  const close = () => {
    setGiving(false)
    giveAsk.done()
  }
  return (
    <Stack spacing={2} sx={{ p: 2, height: '100%', overflow: 'auto' }}>
      <Stack direction="row" sx={{ alignItems: 'center', flexWrap: 'wrap', gap: 2 }}>
        <Typography variant="h6" component="h1" sx={{ flex: 1 }}>Sign-ups</Typography>
        {mayStop && !data.stopped && (
          <Button color="error" data-guide="signups.stop" disabled={!!busy} onClick={() => void act('stop', async () => { await SignUps.stop(true); return '' })}>Stop sign-ups</Button>
        )}
        <Button variant="contained" data-guide="signups.give" disabled={data.stopped || !data.mail || data.bundles.length === 0} onClick={() => setGiving(true)}>Give a place</Button>
      </Stack>
      {!data.stopped && <Typography variant="body2" color="text.secondary">{said(data)} Change this in Settings › Sign-up.</Typography>}
      {data.stopped && (
        <Alert severity="warning" action={mayStop && <Button color="inherit" size="small" disabled={!!busy} onClick={() => void act('stop', async () => { await SignUps.stop(false); return 'Sign-ups are as they were before.' })}>Allow again</Button>}>
          Sign-ups are stopped. The page says it is closed, and links to places you gave do not work. Whoever is giving a card now can finish, and workspaces that exist go on.
        </Alert>
      )}
      {!data.mail && <Alert severity="warning">This server has no mail sender, so no place can be given: set one in Settings › Deployment mail.</Alert>}
      {!!data.reports?.length && <ReportedPages reports={data.reports} busy={!!busy} onDone={(id) => void act(id, () => SignUps.reportSeen(id))} />}
      {data.problem && <Alert severity="warning">The sign-up page says it is closed, because no card can be taken: {data.problem}</Alert>}
      {!!data.stuck?.length && (
        <Alert severity="error">
          {data.stuck.length === 1 ? 'Somebody gave a card and waits for their workspace.' : `${data.stuck.length} people gave a card and wait for their workspaces.`} Axiom keeps trying for an hour, then cancels the subscription, gives the money back and tells them.
          <Stack component="ul" spacing={0.5} sx={{ m: 0, mt: 1, pl: 2.5 }}>
            {data.stuck.map((p) => (
              <li key={p.email}>
                {p.email}, since <TimeStamp value={p.since} variant="body2" />: {p.back ? 'being taken back. ' : ''}{p.problem}
              </li>
            ))}
          </Stack>
        </Alert>
      )}
      {data.bundles.length === 0 && <Alert severity="info">Nothing on sale has a trial yet. Choose what has one in Administration › Application catalog › Subscriptions.</Alert>}
      {notice && <Alert severity={notice.severity} onClose={() => setNotice(undefined)}>{notice.text}</Alert>}
      {data.figures && <HowItGoes figures={data.figures} />}
      {data.held.length === 0 ? (
        <Typography variant="body2" color="text.secondary">Nobody has a place yet.</Typography>
      ) : (
        <>
          <ListSearchBox {...box} label="Search places" sx={{ maxWidth: 420 }} />
          <Table size="small" aria-label="Places in the free trial">
            <TableHead>
              <TableRow>
                <TableCell>Who</TableCell>
                <TableCell>Bundle</TableCell>
                <TableCell>Standing</TableCell>
                <TableCell>Until</TableCell>
                <TableCell />
              </TableRow>
            </TableHead>
            <TableBody>
              {shown.map((p) => (
                <TableRow key={p.id}>
                  <TableCell>
                    {p.name || p.email}
                    {p.name && <Typography variant="body2" color="text.secondary">{p.email}</Typography>}
                    {p.by && <Typography variant="caption" color="text.secondary">Given by {p.by}</Typography>}
                  </TableCell>
                  <TableCell>{nameOf(p.bundle)}</TableCell>
                  <TableCell>
                    <Chip size="small" variant="outlined" color={standing[p.kind].color} label={standing[p.kind].label} />
                    {p.kind === 'offered' && !p.mailed && <Typography variant="caption" color="error" sx={{ display: 'block' }}>The link was not sent</Typography>}
                  </TableCell>
                  <TableCell><TimeStamp value={p.until} format="date" variant="body2" /></TableCell>
                  <TableCell align="right">
                    {p.kind === 'offered' && (
                      <>
                        <Button size="small" disabled={!!busy || !data.mail} onClick={() => void act(p.id, async () => { await SignUps.give({ email: p.email }); return `Sent ${p.email} the link again.` })}>Send again</Button>
                        <Button size="small" color="error" disabled={!!busy} onClick={() => void act(p.id, () => SignUps.takeBack(p.id))}>Take back</Button>
                      </>
                    )}
                  </TableCell>
                </TableRow>
              ))}
            </TableBody>
          </Table>
        </>
      )}
      {!!data.figures?.atCard.length && <AtTheCard people={data.figures.atCard} nameOf={(id) => (id ? nameOf(id) : '')} />}
      {(giving || ask) && (
        <GiveDialog
          key={ask?.email ?? ''}
          data={data}
          who={ask}
          onClose={close}
          onGiven={(text) => {
            const after = ask?.onGiven
            close()
            setNotice({ severity: 'success', text })
            void Promise.resolve(after?.()).catch((err: Error) => setNotice({ severity: 'error', text: `The place was given, but the waiting list could not be changed: ${err.message}` }))
          }}
        />
      )}
    </Stack>
  )
}
