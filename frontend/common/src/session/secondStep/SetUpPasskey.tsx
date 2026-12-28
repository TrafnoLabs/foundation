import { useState, type FormEvent } from 'react'
import { Alert, Box, Button, Stack, TextField, Typography } from '@mui/material'
import type { PasskeyAnswer } from '../../services/Identity.ts'
import { makePasskey } from './passkeys.ts'

// Setting up a passkey or a security key (forge 88l-5). run is
// useConfirmIdentity's; add puts the new passkey in use.
export default function SetUpPasskey({ run, add }: {
  run: <T>(work: () => Promise<T>) => Promise<T | undefined>
  add: (name: string, key: PasskeyAnswer) => Promise<void>
}) {
  const [name, setName] = useState('')
  const [error, setError] = useState<string>()
  const [busy, setBusy] = useState(false)
  const submit = async (e: FormEvent) => {
    e.preventDefault()
    if (busy) return
    setBusy(true)
    setError(undefined)
    try {
      const key = await run(makePasskey)
      if (key) await add(name, key)
    } catch (err) {
      setError((err as Error).message)
    }
    setBusy(false)
  }
  return (
    <Stack component="form" spacing={2} noValidate onSubmit={(e: FormEvent) => void submit(e)}>
      <Typography>A passkey is kept by this device, by your password manager, or on a security key you plug in. It signs you in with your fingerprint, your face or a PIN, and works only on this site, so a copy of the page cannot take it.</Typography>
      <TextField label="Name (optional)" placeholder="My laptop" value={name} onChange={(e) => setName(e.target.value)} helperText="Tells it from others you add later" slotProps={{ htmlInput: { maxLength: 60 } }} />
      {error && <Alert severity="error">{error}</Alert>}
      <Box>
        <Button type="submit" variant="contained" disabled={busy}>{busy ? 'Follow your browser…' : 'Make a passkey'}</Button>
      </Box>
    </Stack>
  )
}
