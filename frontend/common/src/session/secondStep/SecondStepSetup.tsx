import { useState } from 'react'
import { Dialog, DialogActions, DialogContent, DialogTitle, Button, Stack, Typography } from '@mui/material'
import { Identity } from '../../services/Identity.ts'
import { session, useSession } from '../session.ts'
import { useConfirmIdentity } from './ConfirmIdentity.tsx'
import RecoveryCodes from './RecoveryCodes.tsx'
import SetUpApp from './SetUpApp.tsx'

// The dialog that turns two-factor sign-in on, or adds another authenticator
// app (forge 88l-3). why says what needs it, where something does (88l-4).
// onClose tells whether one was added.
export default function SecondStepSetup({ why, onClose }: { why?: string; onClose: (added: boolean) => void }) {
  const { account } = useSession()
  const { run, dialog } = useConfirmIdentity()
  const [codes, setCodes] = useState<string[]>()

  return (
    <>
      <Dialog open onClose={codes ? undefined : () => onClose(false)} fullWidth maxWidth="sm" aria-labelledby="second-step-setup">
        <DialogTitle id="second-step-setup">{codes ? 'Two-factor sign-in is on' : 'Set up an authenticator app'}</DialogTitle>
        <DialogContent>
          {codes ? (
            <RecoveryCodes codes={codes} username={account?.user.username ?? ''} onDone={() => onClose(true)}>
              You are signed out everywhere else: other browsers and phones, and programs such as Claude Code, sign in again with a code.
            </RecoveryCodes>
          ) : (
            <Stack spacing={2}>
              {why && <Typography>{why}</Typography>}
              <SetUpApp
                begin={async () => {
                  const app = await run(Identity.beginFactor)
                  if (!app) onClose(false)
                  return app ?? {}
                }}
                confirm={async (factorId, name, code) => {
                  const resp = await run(() => Identity.confirmFactor({ factorId, name, code }))
                  if (!resp) return onClose(false)
                  if (resp.expiresAt) session.updated({ expiresAt: resp.expiresAt })
                  if (resp.codes?.length) setCodes(resp.codes)
                  else onClose(true)
                }}
              />
            </Stack>
          )}
        </DialogContent>
        {!codes && (
          <DialogActions>
            <Button onClick={() => onClose(false)}>Cancel</Button>
          </DialogActions>
        )}
      </Dialog>
      {dialog}
    </>
  )
}
