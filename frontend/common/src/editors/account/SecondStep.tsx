// Account › Security's two-factor sign-in (forge 88l-3): off, with what
// turning it on does, or on, with the person's methods and recovery codes.

import { useCallback, useEffect, useState } from 'react'
import { Alert, Box, Button, Chip, CircularProgress, Dialog, DialogActions, DialogContent, DialogContentText, DialogTitle, List, ListItem, ListItemText, Stack, TextField, Typography } from '@mui/material'
import { Identity, type Factor, type FactorsResponse } from '../../services/Identity.ts'
import { useSession } from '../../session/session.ts'
import { useConfirmIdentity } from '../../session/secondStep/ConfirmIdentity.tsx'
import { LostAlert } from '../../session/secondStep/LostNotice.tsx'
import RecoveryCodes from '../../session/secondStep/RecoveryCodes.tsx'
import SecondStepSetup from '../../session/secondStep/SecondStepSetup.tsx'
import { TimeStamp } from '../../time/TimeStamp.tsx'

const listed = (kept: string[]) => (kept.length > 3 ? `${kept.slice(0, 3).join(', ')} and ${kept.length - 3} more` : new Intl.ListFormat('en').format(kept))

export default function SecondStep() {
  const { account } = useSession()
  const { run, dialog } = useConfirmIdentity()
  const [data, setData] = useState<FactorsResponse>()
  const [error, setError] = useState<string>()
  const [adding, setAdding] = useState(false)
  const [renaming, setRenaming] = useState<Factor>()
  const [removing, setRemoving] = useState<Factor>()
  const [name, setName] = useState('')
  const [codes, setCodes] = useState<string[]>()

  const load = useCallback(() => void Identity.factors().then(setData, (err: Error) => setError(err.message)), [])
  useEffect(load, [load])

  const change = async (work: () => Promise<FactorsResponse>) => {
    setError(undefined)
    try {
      const resp = await run(work)
      if (!resp) return
      setData(resp)
      if (resp.codes?.length) setCodes(resp.codes)
    } catch (err) {
      setError((err as Error).message)
    }
  }

  const on = !!data?.factors.length
  return (
    <Stack spacing={2} sx={{ maxWidth: 560 }} component="section" aria-labelledby="account-second-step" data-guide="account.secondStep">
      <Stack direction="row" spacing={1} sx={{ alignItems: 'center' }}>
        <Typography variant="h6" component="h2" id="account-second-step">Two-factor sign-in</Typography>
        {data && <Chip size="small" label={on ? 'On' : 'Off'} color={on ? 'success' : 'default'} />}
      </Stack>
      <Typography variant="body2" color="text.secondary">
        {on
          ? 'Signing in asks for your password, then for one of these. A passkey can also sign you in alone.'
          : 'Your password alone signs you in. With an authenticator app or a passkey as the second step, somebody who learns your password still cannot get in.'}
      </Typography>
      {!data && !error && <CircularProgress size={24} aria-label="Loading" />}
      {!on && !!data?.kept?.length && (
        <Alert severity="warning">
          Axiom keeps {listed(data.kept)} for you, which needs two-factor sign-in.{' '}
          {data.askedFrom && <>From <TimeStamp value={data.askedFrom} variant="body2" /> signing in asks you to set it up. </>}
          Until then nothing of yours stops, but you cannot change those or add another.
        </Alert>
      )}
      {!on && data?.askedBy?.map((t) => (
        <Alert key={t.name} severity="warning">{t.name} asks for two-factor sign-in. From <TimeStamp value={t.from} variant="body2" /> you need it to open {t.name}.</Alert>
      ))}
      <LostAlert />
      {on && (
        <List disablePadding aria-label="Your second steps">
          {data.factors.map((f) => (
            <ListItem key={f.id} disableGutters divider sx={{ flexWrap: 'wrap', gap: 1 }}>
              <ListItemText
                primary={f.name}
                sx={{ flex: '1 1 220px' }}
                secondary={<>{f.kind === 'passkey' ? (f.synced ? 'Passkey, copied to your other devices' : 'Passkey on one device') : 'Authenticator app'} · added {f.addedAt ? <TimeStamp value={f.addedAt} variant="body2" /> : ''}{f.lastUsedAt && <> · last used <TimeStamp value={f.lastUsedAt} variant="body2" /></>}</>}
                slotProps={{ secondary: { component: 'div' } }}
              />
              <Button size="small" aria-label={`Rename ${f.name}`} onClick={() => { setName(f.name); setRenaming(f) }}>Rename</Button>
              <Button size="small" color="error" aria-label={`Remove ${f.name}`} onClick={() => setRemoving(f)}>Remove</Button>
            </ListItem>
          ))}
        </List>
      )}
      {data?.factors.length === 1 && data.factors[0].kind === 'passkey' && (
        <Alert severity="info">Add an authenticator app too: a passkey cannot sign you in everywhere, for example in Claude Code, and you may lose the device it is on.</Alert>
      )}
      {data && (
        <Box>
          <Button variant={on ? 'outlined' : 'contained'} onClick={() => setAdding(true)} data-guide="account.secondStep.turnOn">{on ? 'Add another' : 'Turn on'}</Button>
        </Box>
      )}
      {on && (
        <Stack spacing={1}>
          <Typography variant="subtitle2" component="h3">Recovery codes</Typography>
          {data.codesLeft <= 3 && <Alert severity="warning">{data.codesLeft === 0 ? 'You have no recovery codes left.' : `Only ${data.codesLeft} ${data.codesLeft === 1 ? 'is' : 'are'} left.`} Make new ones, so that you can still sign in without your phone or passkey.</Alert>}
          <Stack direction="row" spacing={1} sx={{ alignItems: 'center', flexWrap: 'wrap' }}>
            <Typography variant="body2">{data.codesLeft} left, each for one sign-in without your phone or passkey.</Typography>
            <Button size="small" onClick={() => void change(Identity.newRecoveryCodes)}>Make new ones</Button>
          </Stack>
        </Stack>
      )}
      {error && <Alert severity="error">{error}</Alert>}

      {adding && <SecondStepSetup onClose={(added) => { setAdding(false); if (added) load() }} />}
      {codes && (
        <Dialog open fullWidth maxWidth="sm" aria-labelledby="new-recovery-codes">
          <DialogTitle id="new-recovery-codes">Your new recovery codes</DialogTitle>
          <DialogContent>
            <RecoveryCodes codes={codes} username={account?.user.username ?? ''} onDone={() => setCodes(undefined)}>The codes you had before work no more.</RecoveryCodes>
          </DialogContent>
        </Dialog>
      )}
      {renaming && (
        <Dialog open onClose={() => setRenaming(undefined)} fullWidth maxWidth="xs" aria-labelledby="rename-method">
          <form onSubmit={(e) => { e.preventDefault(); const f = renaming; setRenaming(undefined); void change(() => Identity.renameFactor(f.id, name)) }}>
            <DialogTitle id="rename-method">Rename {renaming.name}</DialogTitle>
            <DialogContent><TextField autoFocus fullWidth margin="dense" label="Name" value={name} onChange={(e) => setName(e.target.value)} slotProps={{ htmlInput: { maxLength: 60 } }} /></DialogContent>
            <DialogActions>
              <Button onClick={() => setRenaming(undefined)}>Cancel</Button>
              <Button type="submit" variant="contained" disabled={!name.trim()}>Rename</Button>
            </DialogActions>
          </form>
        </Dialog>
      )}
      {removing && (
        <Dialog open onClose={() => setRemoving(undefined)} fullWidth maxWidth="xs" aria-labelledby="remove-method">
          <DialogTitle id="remove-method">Remove {removing.name}?</DialogTitle>
          <DialogContent>
            <DialogContentText>
              {data!.factors.length > 1 ? 'It stops signing you in. Your others go on working.' : 'It is your only one, so this turns two-factor sign-in off: your password alone signs you in, and your recovery codes are deleted.'}
            </DialogContentText>
          </DialogContent>
          <DialogActions>
            <Button onClick={() => setRemoving(undefined)}>Cancel</Button>
            <Button color="error" variant="contained" onClick={() => { const f = removing; setRemoving(undefined); void change(() => Identity.removeFactor(f.id)) }}>{data!.factors.length > 1 ? 'Remove' : 'Turn off'}</Button>
          </DialogActions>
        </Dialog>
      )}
      {dialog}
    </Stack>
  )
}
