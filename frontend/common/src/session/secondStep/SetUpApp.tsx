import { useEffect, useRef, useState, type FormEvent } from 'react'
import { Alert, Box, Button, CircularProgress, Link, Stack, TextField, Typography } from '@mui/material'
import { ServiceError, type BeginFactorResponse } from '../../services/Identity.ts'
import { useFormFactor } from '../../ui/formFactor.ts'
import CodeField from './CodeField.tsx'
import { grouped } from './code.ts'

// Setting up an authenticator app (forge 88l-3): the picture to scan, with
// its key as text beneath, then the app's first code. begin and confirm are
// the signed-in account's, or the sign-in's whose account must have one.
export default function SetUpApp({ begin, confirm, onError }: {
  begin: () => Promise<BeginFactorResponse>
  confirm: (factorId: string, name: string, code: string) => Promise<void>
  onError?: (err: ServiceError) => boolean // true when it was dealt with
}) {
  const compact = useFormFactor() === 'phone'
  const [app, setApp] = useState<BeginFactorResponse>()
  const [scanned, setScanned] = useState(false)
  const [name, setName] = useState('')
  const [code, setCode] = useState('')
  const [wrong, setWrong] = useState<string>()
  const [error, setError] = useState<string>()
  const [busy, setBusy] = useState(false)
  const begun = useRef(false)

  const failed = (err: unknown) => {
    if (!(err instanceof ServiceError) || !onError?.(err)) setError((err as Error).message)
  }
  useEffect(() => {
    if (begun.current) return // once, though development mounts twice
    begun.current = true
    begin().then(setApp, failed)
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [])

  const submit = async (given: string) => {
    if (busy || given.length !== 6) return
    setBusy(true)
    setWrong(undefined)
    setError(undefined)
    try {
      await confirm(app!.factorId!, name, given)
    } catch (err) {
      if (err instanceof ServiceError && err.errorCode === 'wrong_code') {
        setWrong('That code is not right. Give the one your app shows now.')
        setCode('')
      } else failed(err)
      setBusy(false)
    }
  }

  if (error && !app) return <Alert severity="error">{error}</Alert>
  if (!app) return <CircularProgress size={28} aria-label="Loading" />
  if (!scanned) {
    return (
      <Stack spacing={2}>
        {compact ? (
          <>
            <Typography>Add Axiom to an authenticator app on this phone, such as Google Authenticator, Microsoft Authenticator or 1Password.</Typography>
            <Button variant="contained" component={Link} href={app.uri} sx={{ minHeight: 44 }}>Open in your authenticator app</Button>
          </>
        ) : (
          <>
            <Typography>Scan this with an authenticator app, such as Google Authenticator, Microsoft Authenticator or 1Password.</Typography>
            {/* White around it in every theme, or a phone cannot read it */}
            {app.picture && <Box component="img" src={app.picture} alt="QR code to scan with your authenticator app" sx={{ width: 200, height: 200, p: 1, bgcolor: 'common.white', alignSelf: 'center', borderRadius: 1 }} />}
          </>
        )}
        <Box>
          <Typography variant="body2" color="text.secondary">{compact ? 'Or type this key into it:' : 'If you cannot scan it, type this key into the app:'}</Typography>
          <Typography component="code" sx={{ fontFamily: 'monospace', overflowWrap: 'anywhere', userSelect: 'all' }}>{grouped(app.key ?? '')}</Typography>
        </Box>
        <Box>
          <Button variant={compact ? 'outlined' : 'contained'} onClick={() => setScanned(true)}>Next</Button>
        </Box>
      </Stack>
    )
  }
  return (
    <Stack component="form" spacing={2} noValidate onSubmit={(e: FormEvent) => { e.preventDefault(); void submit(code) }}>
      <Typography>Enter the code your app shows for Axiom.</Typography>
      <TextField label="Name (optional)" placeholder="My phone" value={name} onChange={(e) => setName(e.target.value)} helperText="Tells it from others you add later" slotProps={{ htmlInput: { maxLength: 60 } }} />
      <CodeField value={code} onChange={setCode} onFull={(c) => void submit(c)} error={wrong} disabled={busy} />
      {error && <Alert severity="error">{error}</Alert>}
      <Stack direction="row" spacing={1}>
        <Button type="submit" variant="contained" disabled={busy || code.length !== 6}>Confirm</Button>
        <Button onClick={() => setScanned(false)}>Back</Button>
      </Stack>
    </Stack>
  )
}
