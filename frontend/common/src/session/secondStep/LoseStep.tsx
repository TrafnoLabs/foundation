import { useState } from 'react'
import { Alert, Button, Link, Stack, Typography } from '@mui/material'
import { Identity, type ServiceError } from '../../services/Identity.ts'
import { TimeStamp } from '../../time/TimeStamp.tsx'

// Getting back in without the phone, the passkey and the recovery codes
// (forge 88l-6): what it takes, and the link that begins it.
export default function LoseStep({ stepId, onEnded, onBack }: { stepId: string; onEnded: (err: ServiceError) => boolean; onBack: () => void }) {
  const [busy, setBusy] = useState(false)
  const [error, setError] = useState<string>()
  const [sent, setSent] = useState<{ until?: string }>()
  const send = async () => {
    setBusy(true)
    setError(undefined)
    try {
      setSent(await Identity.loseStep(stepId))
    } catch (e) {
      if (!onEnded(e as ServiceError)) setError((e as Error).message)
    }
    setBusy(false)
  }
  return (
    <Stack spacing={2}>
      <Typography variant="h5" component="h1">Get back in</Typography>
      {sent ? (
        <Alert severity="success">
          {sent.until ? <>The wait has begun already. It ends <TimeStamp value={sent.until} variant="body2" />, and you are mailed the link that lets you in then.</> : 'A link is on its way to your account’s address. Open it within a day.'}
        </Alert>
      ) : (
        <>
          <Typography>Without your phone, your passkey and your recovery codes, you can still get in, but it takes three days:</Typography>
          <Typography component="ol" sx={{ pl: 3, m: 0, '& li': { mb: 0.5 } }}>
            <li>You are mailed a link, which begins the wait.</li>
            <li>For three days your account is told that somebody is getting in, so that you can stop it if it is not you.</li>
            <li>You are mailed a second link. With your password it lets you in, and you set up a new second step.</li>
          </Typography>
          <Typography variant="body2" color="text.secondary">If you are in a hurry, an administrator can reset your two-factor sign-in at once.</Typography>
          <Button variant="contained" disabled={busy} onClick={() => void send()}>Mail me a link</Button>
        </>
      )}
      {error && <Alert severity="error">{error}</Alert>}
      <Link component="button" type="button" variant="body2" onClick={onBack}>I found it after all</Link>
    </Stack>
  )
}
