import { useState } from 'react'
import { Alert, Button, Dialog, DialogActions, DialogContent, DialogTitle, FormControlLabel, Radio, RadioGroup, Stack, Typography } from '@mui/material'
import { Tenants } from '../../services/Tenants.ts'
import { useConfirmIdentity } from '../../session/secondStep/ConfirmIdentity.tsx'

function Choice({ title, text }: { title: string; text: string }) {
  return (
    <>
      <Typography variant="body2" sx={{ fontWeight: 600 }}>{title}</Typography>
      <Typography variant="body2" color="text.secondary">{text}</Typography>
    </>
  )
}

// Asks for a copy of what is in a tenant (forge 88k-11). It is made in the
// background: Account › Tenants lists it, and a notification says when it is
// ready.
function TakeThingsDialog({ tenant, owner, deleting, onClose, onAsked }: {
  tenant: { id: string; name: string }
  owner: boolean // only an Owner takes everything
  deleting?: boolean // it is taken before the tenant is deleted, and goes with it
  onClose: () => void
  onAsked?: () => void
}) {
  const [all, setAll] = useState(false)
  const [busy, setBusy] = useState(false)
  const [asked, setAsked] = useState(false)
  const [error, setError] = useState<string>()
  const { run, dialog } = useConfirmIdentity('take a copy')
  const ask = async () => {
    setBusy(true)
    setError(undefined)
    try {
      if (await run(() => Tenants.export(tenant.id, !all))) {
        setAsked(true)
        onAsked?.()
      }
    } catch (err) {
      setError((err as Error).message)
    } finally {
      setBusy(false)
    }
  }
  return (
    <>
      <Dialog open onClose={busy ? undefined : onClose} fullWidth maxWidth="sm" aria-labelledby="take-things">
        <DialogTitle id="take-things">Take your things from {tenant.name}</DialogTitle>
        <DialogContent>
          {asked ? (
            <Typography variant="body2">
              Your copy is being made. You are told when it is ready, and you find it in your account under Tenants, where you can download it for 7 days.{deleting && ' Download it before you delete the tenant: it cannot be downloaded afterwards.'}
            </Typography>
          ) : (
            <Stack spacing={2}>
              <Typography variant="body2">
                You get one zip file that opens without Axiom: records as spreadsheets, documents and chats as text, and files as they were uploaded. Nothing here changes.
              </Typography>
              {owner ? (
                <RadioGroup value={all ? 'all' : 'mine'} onChange={(e) => setAll(e.target.value === 'all')} aria-label="What to take" sx={{ gap: 1 }}>
                  <FormControlLabel value="mine" control={<Radio />} label={<Choice title="What I made" text="Your records, the files you uploaded, the documents you started and your own chats." />} />
                  <FormControlLabel value="all" control={<Radio />} label={<Choice title="Everything" text="Every record, document and file you may read, whoever made it. What is private to somebody else is left out. Once a day." />} />
                </RadioGroup>
              ) : (
                <Typography variant="body2">It holds what you made: your records, the files you uploaded, the documents you started and your own chats.</Typography>
              )}
              {error && <Alert severity="error">{error}</Alert>}
            </Stack>
          )}
        </DialogContent>
        <DialogActions>
          <Button onClick={onClose} disabled={busy}>{asked ? 'Close' : 'Cancel'}</Button>
          {!asked && <Button variant="contained" disabled={busy} onClick={() => void ask()}>Make a copy</Button>}
        </DialogActions>
      </Dialog>
      {dialog}
    </>
  )
}

export default TakeThingsDialog
