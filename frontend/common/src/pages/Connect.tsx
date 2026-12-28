import { useEffect, useState, type FormEvent } from 'react'
import { useLocation, useSearchParams } from 'react-router'
import {
  Alert,
  Box,
  Button,
  CircularProgress,
  FormControl,
  FormControlLabel,
  FormLabel,
  MenuItem,
  Paper,
  Radio,
  RadioGroup,
  Stack,
  TextField,
  Typography,
} from '@mui/material'
import { Programs, type LookResponse, type ProgramAsk } from '../services/Programs.ts'
import { Identity } from '../services/Identity.ts'
import { withSecondStep } from '../session/secondStep/needed.ts'
import { useSession } from '../session/session.ts'

// Where a program such as Claude sends the person who is connecting it
// (forge 077e-1): who it would work as, where, and whether it may change
// things. Nothing is connected until they press Connect.
function Connect() {
  const [params] = useSearchParams()
  const location = useLocation()
  const { account, status } = useSession()
  const [ask] = useState<ProgramAsk>(() => ({
    clientId: params.get('client_id') ?? '',
    redirectUri: params.get('redirect_uri') ?? '',
    responseType: params.get('response_type') ?? '',
    state: params.get('state') ?? '',
    codeChallenge: params.get('code_challenge') ?? '',
    codeChallengeMethod: params.get('code_challenge_method') ?? '',
    resource: params.get('resource') ?? '',
  }))
  const [program, setProgram] = useState<LookResponse>()
  const [tenantId, setTenantId] = useState('')
  const [changes, setChanges] = useState(false)
  const [error, setError] = useState<string>()
  const [busy, setBusy] = useState(false)
  const here = account?.tenantId

  useEffect(() => {
    Programs.look(ask)
      .then((p) => {
        setProgram(p)
        setTenantId((p.tenants.find((t) => t.id === here) ?? p.tenants[0])?.id ?? '')
      })
      .catch((err: Error) => setError(err.message))
  }, [ask, here])

  const answer = async (allow: boolean) => {
    setBusy(true)
    setError(undefined)
    try {
      const { redirect } = await withSecondStep(
        () => Programs.approve({ ...ask, allow, tenantId: tenantId || '0', changes }),
        'That tenant asks for two-factor sign-in, of the programs you connect too. The program is connected once this is done.',
      )
      window.location.assign(redirect)
    } catch (err) {
      setError((err as Error).message)
      setBusy(false)
    }
  }
  const submit = (e: FormEvent) => {
    e.preventDefault()
    void answer(true)
  }
  const someoneElse = async () => {
    setBusy(true)
    try {
      await Identity.logout()
      window.location.assign(`/login?next=${encodeURIComponent(location.pathname + location.search)}`)
    } catch (err) {
      setError((err as Error).message)
      setBusy(false)
    }
  }

  const who = account && `${account.user.displayName || account.user.username} (${account.user.username})`
  return (
    <Box component="main" sx={{ display: 'grid', placeItems: 'center', minHeight: '100vh', p: 2, bgcolor: 'background.default' }}>
      <Paper variant="outlined" sx={{ width: '100%', maxWidth: 480, p: 3 }}>
        {!program && !error && <CircularProgress aria-label="Loading" />}
        {!program && error && (
          <Stack spacing={2}>
            <Typography variant="h5" component="h1">Not connected</Typography>
            <Alert severity="error">{error}</Alert>
          </Stack>
        )}
        {program && (
          <Stack component="form" spacing={2.5} onSubmit={submit}>
            <Box>
              <Typography variant="h5" component="h1">Connect {program.name} to Axiom?</Typography>
              <Typography variant="body2" color="text.secondary" sx={{ mt: 0.5 }}>
                {program.where}. The answer goes to {program.sendsTo}. Go on only if you just asked {program.name} to connect.
              </Typography>
            </Box>
            {status === 'singleUser' ? (
              <Alert severity="info">Nobody signs in to this Axiom yet. Set up accounts first, then connect {program.name} again.</Alert>
            ) : (
              <>
                <Box>
                  <Typography variant="body2">
                    It will work as <strong>{who}</strong>, with every role this account has.
                  </Typography>
                  <Button size="small" onClick={() => void someoneElse()} disabled={busy} sx={{ mt: 0.5, ml: -0.5 }}>
                    Sign out and use another account
                  </Button>
                </Box>
                {account?.user.superAdmin && (
                  <Alert severity="warning">
                    This account is a Super Administrator, so {program.name} could read everything in this Axiom. An account of its own, with only the
                    roles it needs, is safer.
                  </Alert>
                )}
                {program.tenants.length === 0 ? (
                  <Alert severity="info">This account is in no tenant a program can work in.</Alert>
                ) : (
                  <>
                    <TextField
                      select
                      label="Starts in"
                      value={tenantId}
                      onChange={(e) => setTenantId(e.target.value)}
                      helperText={program.tenants.length > 1 ? 'It can also work in this account’s other tenants, when you name one' : undefined}
                    >
                      {program.tenants.map((t) => (
                        <MenuItem key={t.id} value={t.id}>{t.name}</MenuItem>
                      ))}
                    </TextField>
                    <FormControl>
                      <FormLabel id="connect-may">It may</FormLabel>
                      <RadioGroup aria-labelledby="connect-may" value={changes ? 'change' : 'look'} onChange={(_, v) => setChanges(v === 'change')}>
                        <FormControlLabel value="look" control={<Radio />} label="Look, and change nothing" />
                        <FormControlLabel value="change" control={<Radio />} label="Look, and change what I approve" />
                      </RadioGroup>
                      {changes && (
                        <Typography variant="body2" color="text.secondary">
                          {program.name} works out each change first and is told to ask you before making it. It is {program.name} that asks, not Axiom, so
                          never choose to always allow it.
                        </Typography>
                      )}
                    </FormControl>
                  </>
                )}
              </>
            )}
            {error && <Alert severity="error">{error}</Alert>}
            <Stack direction="row" spacing={1} sx={{ justifyContent: 'flex-end' }}>
              <Button onClick={() => void answer(false)} disabled={busy}>Cancel</Button>
              <Button type="submit" variant="contained" disabled={busy || !tenantId}>Connect</Button>
            </Stack>
            <Typography variant="caption" color="text.secondary">
              You can disconnect it at any time in Account › Security. A new password, or turning two-factor sign-in on or off, disconnects it too.
            </Typography>
          </Stack>
        )}
      </Paper>
    </Box>
  )
}

export default Connect
