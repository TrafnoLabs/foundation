// What Administration › Sign-ups shows beside the places (forge 88k-5c): the
// pages visitors reported, how many came in by day, and who stopped at the
// card.

import { Alert, Box, Button, Link, Paper, Stack, Table, TableBody, TableCell, TableHead, TableRow, Typography } from '@mui/material'
import type { ReportedPage, SignUpFigures } from '../../services/SignUps.ts'
import { TimeStamp } from '../../time/TimeStamp.tsx'

export function ReportedPages({ reports, busy, onDone }: { reports: ReportedPage[]; busy: boolean; onDone: (id: string) => void }) {
  return (
    <Alert severity="warning">
      {reports.length === 1 ? 'A visitor reported a public page.' : `Visitors reported ${reports.length} public pages.`} Look at it, and suspend the tenant in Administration › Tenants if it is what they say.
      <Stack component="ul" spacing={1} sx={{ m: 0, mt: 1, pl: 2.5 }}>
        {reports.map((r) => (
          <li key={r.id}>
            <Link href={r.page} target="_blank" rel="noopener noreferrer nofollow" sx={{ wordBreak: 'break-all' }}>{r.page}</Link> of {r.tenant}, <TimeStamp value={r.at} variant="body2" />
            <Button size="small" color="inherit" disabled={busy} onClick={() => onDone(r.id)} aria-label={`Done with ${r.page}`} sx={{ ml: 1 }}>Done</Button>
            <Box>{r.kind}{r.why && `: “${r.why}”`}</Box>
          </li>
        ))}
      </Stack>
    </Alert>
  )
}

function Figure({ value, label }: { value: string | number; label: string }) {
  return (
    <Paper variant="outlined" sx={{ px: 2, py: 1, minWidth: 140 }}>
      <Typography variant="h5" component="div">{value}</Typography>
      <Typography variant="body2" color="text.secondary">{label}</Typography>
    </Paper>
  )
}

export function HowItGoes({ figures: f }: { figures: SignUpFigures }) {
  const trials = f.days.reduce((n, d) => n + d.trials, 0)
  const subscribed = f.days.reduce((n, d) => n + d.subscribed, 0)
  return (
    <Stack spacing={1}>
      <Stack direction="row" sx={{ flexWrap: 'wrap', gap: 1.5 }}>
        <Figure value={f.running} label={f.running === 1 ? 'trial running' : 'trials running'} />
        <Figure value={f.waiting} label="on the waiting list" />
        <Figure value={f.dayCap > 0 ? `${f.today} of ${f.dayCap}` : f.today} label="new workspaces, 24 hours" />
        <Figure value={trials} label="trials started, 30 days" />
        <Figure value={subscribed} label="subscribed at once, 30 days" />
      </Stack>
      {f.days.length > 0 && (
        <Box component="details">
          <Typography component="summary" variant="body2" sx={{ cursor: 'pointer' }}>By day</Typography>
          <Table size="small" aria-label="New workspaces by day" sx={{ maxWidth: 420 }}>
            <TableHead>
              <TableRow>
                <TableCell>Day (UTC)</TableCell>
                <TableCell align="right">Trials</TableCell>
                <TableCell align="right">Subscribed</TableCell>
              </TableRow>
            </TableHead>
            <TableBody>
              {f.days.map((d) => (
                <TableRow key={d.day}>
                  <TableCell>{d.day}</TableCell>
                  <TableCell align="right">{d.trials}</TableCell>
                  <TableCell align="right">{d.subscribed}</TableCell>
                </TableRow>
              ))}
            </TableBody>
          </Table>
        </Box>
      )}
    </Stack>
  )
}

export function AtTheCard({ people, nameOf }: { people: SignUpFigures['atCard']; nameOf: (bundle: string) => string }) {
  return (
    <Stack spacing={0.5}>
      <Typography variant="subtitle1" component="h2">Stopped at the card</Typography>
      <Typography variant="body2" color="text.secondary">They proved their address and gave no card. Forgotten after a week.</Typography>
      <Table size="small" aria-label="Stopped at the card">
        <TableBody>
          {people.map((p) => (
            <TableRow key={p.email}>
              <TableCell>
                {p.name || p.email}
                {p.name && <Typography variant="body2" color="text.secondary">{p.email}</Typography>}
              </TableCell>
              <TableCell>{nameOf(p.bundle)}</TableCell>
              <TableCell align="right"><TimeStamp value={p.at} variant="body2" /></TableCell>
            </TableRow>
          ))}
        </TableBody>
      </Table>
    </Stack>
  )
}
