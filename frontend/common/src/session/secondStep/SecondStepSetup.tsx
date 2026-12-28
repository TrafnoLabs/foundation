import { useState } from 'react'
import { Button, Card, CardActionArea, CircularProgress, Dialog, DialogActions, DialogContent, DialogTitle, Stack, Typography } from '@mui/material'
import { Identity, type FactorsResponse } from '../../services/Identity.ts'
import { session, useSession } from '../session.ts'
import { useConfirmIdentity } from './ConfirmIdentity.tsx'
import { usePasskeys } from './passkeys.ts'
import RecoveryCodes from './RecoveryCodes.tsx'
import SetUpApp from './SetUpApp.tsx'
import SetUpPasskey from './SetUpPasskey.tsx'

type Kind = 'app' | 'passkey'

// The dialog that turns two-factor sign-in on, or adds another method
// (forge 88l-3), of a kind chosen first where the page can use passkeys
// (88l-5). why says what needs it, where something does (88l-4).
// onClose tells whether one was added.
export default function SecondStepSetup({ why, onClose }: { why?: string; onClose: (added: boolean) => void }) {
  const { account } = useSession()
  const { run, dialog } = useConfirmIdentity()
  const [codes, setCodes] = useState<string[]>()
  const passkeys = usePasskeys()
  const [chosen, setChosen] = useState<Kind>()
  const kind = chosen ?? (passkeys === false ? 'app' : undefined)
  const added = (resp: FactorsResponse | undefined) => {
    if (!resp) return onClose(false)
    if (resp.expiresAt) session.updated({ expiresAt: resp.expiresAt })
    if (resp.codes?.length) setCodes(resp.codes)
    else onClose(true)
  }
  const title = codes ? 'Two-factor sign-in is on' : kind === 'app' ? 'Set up an authenticator app' : kind === 'passkey' ? 'Set up a passkey' : 'Choose your second step'

  return (
    <>
      <Dialog open onClose={codes ? undefined : () => onClose(false)} fullWidth maxWidth="sm" aria-labelledby="second-step-setup">
        <DialogTitle id="second-step-setup">{title}</DialogTitle>
        <DialogContent>
          {codes ? (
            <RecoveryCodes codes={codes} username={account?.user.username ?? ''} onDone={() => onClose(true)}>
              You are signed out everywhere else: other browsers and phones, and programs such as Claude Code, sign in again with your second step.
            </RecoveryCodes>
          ) : (
            <Stack spacing={2}>
              {why && <Typography>{why}</Typography>}
              {!kind && !passkeys && <CircularProgress size={28} aria-label="Loading" />}
              {!kind && passkeys && (
                <>
                  <Choice title="Authenticator app" onClick={() => setChosen('app')}>An app on your phone shows a new code every half minute. It works in every browser, and in programs such as Claude Code.</Choice>
                  <Choice title="Passkey or security key" onClick={() => setChosen('passkey')}>Your fingerprint, face or PIN on this device, or a key you plug in. It can also sign you in without your password.</Choice>
                </>
              )}
              {kind === 'passkey' && (
                <SetUpPasskey run={run} add={async (name, key) => added(await run(() => Identity.addPasskey(name, key)))} />
              )}
              {kind === 'app' && <SetUpApp
                begin={async () => {
                  const app = await run(Identity.beginFactor)
                  if (!app) onClose(false)
                  return app ?? {}
                }}
                confirm={async (factorId, name, code) => {
                  added(await run(() => Identity.confirmFactor({ factorId, name, code })))
                }}
              />}
            </Stack>
          )}
        </DialogContent>
        {!codes && (
          <DialogActions>
            {chosen && <Button sx={{ mr: 'auto' }} onClick={() => setChosen(undefined)}>Another way</Button>}
            <Button onClick={() => onClose(false)}>Cancel</Button>
          </DialogActions>
        )}
      </Dialog>
      {dialog}
    </>
  )
}

function Choice({ title, children, onClick }: { title: string; children: string; onClick: () => void }) {
  return (
    <Card variant="outlined">
      <CardActionArea onClick={onClick} sx={{ p: 2 }}>
        <Typography component="div" variant="subtitle1">{title}</Typography>
        <Typography variant="body2" color="text.secondary">{children}</Typography>
      </CardActionArea>
    </Card>
  )
}
