import { Alert, Box, Button, Dialog, DialogActions, DialogContent, DialogTitle, LinearProgress, Stack, Typography } from '@mui/material'
import type { TenantApp } from '../../services/AppCatalog.ts'
import type { TenantSummary } from '../../services/Tenants.ts'
import type { EveryKind, EveryRun } from './everyApp.ts'

const count = (n: number) => (n === 1 ? '1 application' : `${n} applications`)

// What Install all or Upgrade all is about to do. An upgrade says how many,
// not which or what of them (Tony, 2026-12-30).
export function EveryDialog({ kind, apps, tenant, onClose, onRun }: { kind: EveryKind; apps: TenantApp[]; tenant: TenantSummary; onClose: () => void; onRun: () => void }) {
  return (
    <Dialog open onClose={onClose} maxWidth="sm" fullWidth>
      <DialogTitle>
        {kind === 'install' ? 'Install' : 'Upgrade'} {count(apps.length)} in {tenant.name}?
      </DialogTitle>
      <DialogContent>
        <Stack spacing={1}>
          {kind === 'install' ? (
            <>
              <Typography variant="body2">Everything offered that is not installed, with what it needs: {apps.map((a) => a.name).join(', ')}.</Typography>
              <Typography variant="body2">You get the administrator role of each, if you are a member here. Give others theirs in Roles.</Typography>
            </>
          ) : (
            <Typography variant="body2">Each goes to the newest version. Records and what was changed here are kept: where a change made here and the new version differ, the one made here stays, and is listed at the end.</Typography>
          )}
        </Stack>
      </DialogContent>
      <DialogActions>
        <Button onClick={onClose}>Cancel</Button>
        <Button variant="contained" onClick={onRun}>
          {kind === 'install' ? 'Install all' : 'Upgrade all'}
        </Button>
      </DialogActions>
    </Dialog>
  )
}

// How far it is, and then what came of it
export function EveryStatus({ run, onStop, onClose }: { run: EveryRun; onStop: () => void; onClose: () => void }) {
  if (run.now) {
    return (
      <Alert
        severity="info"
        action={
          <Button color="inherit" size="small" disabled={run.stopping} onClick={onStop}>
            Stop
          </Button>
        }
        sx={{ '& .MuiAlert-message': { flex: 1, minWidth: 0 } }}
      >
        {run.kind === 'install' ? 'Installing' : 'Upgrading'} {run.now} ({run.at + 1} of {run.total}). {run.stopping ? 'Stopping after this one.' : 'Keep this page open until it is done.'}
        <LinearProgress variant="determinate" value={(100 * run.at) / run.total} aria-label="Progress" sx={{ mt: 1 }} />
      </Alert>
    )
  }
  const lines = [...run.failed.map((f) => ({ key: `failed ${f.app}`, name: f.name, text: f.why })), ...run.kept.map((k) => ({ key: `kept ${k.app}`, name: k.name, text: k.what.join('; ') }))]
  const list = (kind: string) => (
    <Box component="ul" sx={{ m: 0, pl: 2.5 }}>
      {lines
        .filter((l) => l.key.startsWith(kind))
        .map((l) => (
          <li key={l.key}>
            <b>{l.name}</b>: {l.text}
          </li>
        ))}
    </Box>
  )
  return (
    <Alert severity={run.failed.length ? 'warning' : 'success'} onClose={onClose} sx={{ overflowWrap: 'anywhere', '& .MuiAlert-message': { minWidth: 0 } }}>
      {count(run.done.length)} {run.kind === 'install' ? 'installed' : 'upgraded'}.{run.left > 0 && ` ${count(run.left)} not started.`}
      {run.failed.length > 0 && (
        <>
          <Box sx={{ mt: 1 }}>{run.kind === 'install' ? 'Could not be installed:' : 'Could not be upgraded:'}</Box>
          {list('failed')}
        </>
      )}
      {run.kept.length > 0 && (
        <>
          <Box sx={{ mt: 1 }}>Changed both here and in the new version. The change made here stayed; to have Axiom's instead, use Reset to Axiom's version in the application's ⋮ menu:</Box>
          {list('kept')}
        </>
      )}
    </Alert>
  )
}
