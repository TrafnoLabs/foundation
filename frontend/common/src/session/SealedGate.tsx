// Shows the sealed page while the server waits to be unsealed or is still
// starting (documentation/Secrets.md › Sealed start), and the app once
// it is ready. While the front door answers for a server that is not there
// (502, 504: it is being replaced, forge 23d-7b) it says so and goes on by
// itself; a server that cannot be reached at all is left to the pages,
// which already say so.

import { useEffect, useState, type ReactNode } from 'react'
import { Box, CircularProgress, Paper, Stack, Typography } from '@mui/material'
import LockIcon from '@mui/icons-material/Lock'
import { log } from '../logging/index.ts'
import { Bootstrap, type BootstrapState } from '../services/Bootstrap.ts'
import { ServiceError } from '../services/http/client.ts'

const bootLog = log.In('secrets').Tags('bootstrap')

function SealedGate({ children }: { children: ReactNode }) {
  const [state, setState] = useState<BootstrapState | 'unknown' | 'away'>()

  useEffect(() => {
    let stopped = false
    let timer: ReturnType<typeof setTimeout>
    const poll = () => {
      Bootstrap.status()
        .then((r) => r.state, (err: unknown) => {
          bootLog.fromError(err).debug('cannot read the bootstrap state')
          return err instanceof ServiceError && (err.status === 502 || err.status === 504) ? ('away' as const) : ('unknown' as const)
        })
        .then((s) => {
          if (stopped) return
          setState(s)
          if (s === 'sealed' || s === 'starting' || s === 'away') timer = setTimeout(poll, 3000)
        })
    }
    poll()
    return () => {
      stopped = true
      clearTimeout(timer)
    }
  }, [])

  if (state === undefined) return null
  if (state !== 'sealed' && state !== 'starting' && state !== 'away') return <>{children}</>
  return (
    <Box sx={{ minHeight: '100vh', display: 'grid', placeItems: 'center', bgcolor: 'background.default', p: 2 }}>
      <Paper variant="outlined" sx={{ p: 3, maxWidth: 480 }}>
        <Stack direction="row" spacing={1.5} sx={{ alignItems: 'center', mb: 1.5 }}>
          {state === 'sealed' ? <LockIcon color="warning" /> : <CircularProgress size={22} />}
          <Typography variant="h6" component="h1">
            {state === 'sealed' ? 'Axiom is locked' : state === 'away' ? 'Down for maintenance, back shortly' : 'The server is starting'}
          </Typography>
        </Stack>
        <Typography variant="body2" color="text.secondary">
          {state === 'sealed' ? (
            <>
              It starts locked and opens once it is handed its keys. A hosted Axiom gets them by itself, usually within a few minutes of a restart, and
              this page then goes on by itself. If nothing has changed after ten minutes, an administrator can unlock it with{' '}
              <code>backend/scripts/secrets/unseal.sh</code>.
            </>
          ) : state === 'away' ? (
            'Axiom is not answering right now. This page continues by itself once it does.'
          ) : (
            'It has its keys and is opening its databases. This page continues by itself in a moment.'
          )}
        </Typography>
      </Paper>
    </Box>
  )
}

export default SealedGate
