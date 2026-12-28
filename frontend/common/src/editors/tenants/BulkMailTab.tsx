// A tenant's marketing email through Axiom's own servers in Administration ›
// Tenants (forge 62c-3): the monthly limit, for everyone and for this tenant,
// what it sent, and why it is paused.

import { useState, type FormEvent } from 'react'
import { Alert, Box, Button, Chip, CircularProgress, LinearProgress, MenuItem, Stack, TextField, Typography } from '@mui/material'
import { BulkMail, useBulkMailTenants, type BulkMailOverview, type BulkMailTenant } from '../../services/BulkMail.ts'
import type { TenantSummary } from '../../services/Tenants.ts'
import { TimeStamp } from '../../time/TimeStamp.tsx'

type Notice = { severity: 'success' | 'error'; text: string } | undefined
type Run = (op: () => Promise<string>, done?: () => void) => void

const count = (n: number) => n.toLocaleString()
const limitOf = (text: string) => (/^\d{1,8}$/.test(text.replace(/[,\s]/g, '')) ? Number(text.replace(/[,\s]/g, '')) : undefined)

function LimitField({ label, now, helper, action, busy, onSave }: { label: string; now: number; helper: string; action: string; busy: boolean; onSave: (n: number, done: () => void) => void }) {
  const [text, setText] = useState('')
  const n = limitOf(text)
  const submit = (e: FormEvent) => {
    e.preventDefault()
    if (n !== undefined) onSave(n, () => setText(''))
  }
  return (
    <Stack component="form" direction="row" spacing={1} onSubmit={submit} sx={{ alignItems: 'flex-start' }}>
      <TextField
        label={label}
        size="small"
        sx={{ width: 260 }}
        value={text}
        placeholder={count(now)}
        onChange={(e) => setText(e.target.value)}
        error={text !== '' && n === undefined}
        helperText={text !== '' && n === undefined ? 'A whole number, such as 10,000' : helper}
        slotProps={{ htmlInput: { inputMode: 'numeric' }, inputLabel: { shrink: true } }}
      />
      <Button type="submit" variant="outlined" disabled={busy || n === undefined} sx={{ height: 40 }}>{action}</Button>
    </Stack>
  )
}

function Tenant({ account, busy, run }: { account: BulkMailTenant; busy: boolean; run: Run }) {
  const [why, setWhy] = useState('')
  const share = account.limit > 0 ? Math.min(100, (account.used * 100) / account.limit) : 100
  const { sent, bounced, complained } = account.week
  return (
    <Stack spacing={3}>
      {account.paused && (
        <Alert
          severity="warning"
          action={<Button color="inherit" size="small" disabled={busy} onClick={() => run(() => BulkMail.resume(account.tenant))}>Resume</Button>}
        >
          Paused {account.pausedAt && <TimeStamp value={account.pausedAt} variant="body2" />} by {account.pausedBy === 'axiom' ? 'Axiom itself' : account.pausedBy === 'amazon' ? 'Amazon' : account.pausedBy}, because {account.pausedWhy}. Resuming forgets the bounces and complaints so far, so see that the cause is put right first.
        </Alert>
      )}
      <Box>
        <Typography variant="body1" sx={{ fontVariantNumeric: 'tabular-nums' }}>
          {count(account.used)} of {count(account.limit)} emails sent this month
        </Typography>
        <LinearProgress variant="determinate" value={share} aria-label="Used this month" sx={{ my: 1, maxWidth: 420 }} />
        <Typography variant="body2" color="text.secondary">
          In the last 7 days: {count(sent)} sent, {count(bounced)} bounced, {count(complained)} marked as spam.
        </Typography>
      </Box>
      <Stack direction="row" sx={{ flexWrap: 'wrap', gap: 1, alignItems: 'flex-start' }}>
        <LimitField
          label={`Emails a month for ${account.name}`}
          now={account.limit}
          helper={account.monthly === null ? "It has everyone's limit" : 'It has a limit of its own'}
          action="Set its own"
          busy={busy}
          onSave={(monthly, done) => run(() => BulkMail.change({ tenant: account.tenant, monthly }), done)}
        />
        {account.monthly !== null && (
          <Button disabled={busy} sx={{ height: 40 }} onClick={() => run(() => BulkMail.change({ tenant: account.tenant, asEveryone: true }))}>Use everyone's</Button>
        )}
      </Stack>
      <TextField
        select
        label="May use it"
        size="small"
        sx={{ width: 260 }}
        value={account.access}
        disabled={busy}
        onChange={(e) => run(() => BulkMail.change({ tenant: account.tenant, access: e.target.value }))}
        helperText={account.allowed ? 'It may now' : 'It may not now'}
      >
        <MenuItem value="plan">With Freelance Marketing</MenuItem>
        <MenuItem value="yes">Yes, whatever its plan</MenuItem>
        <MenuItem value="no">No</MenuItem>
      </TextField>
      {account.domains.length + account.asked.length > 0 && (
        <Box>
          <Typography variant="subtitle1" component="h3">Domains</Typography>
          <Stack direction="row" sx={{ flexWrap: 'wrap', gap: 1, mt: 0.5 }}>
            {account.domains.map((d) => <Chip key={d} label={d} />)}
            {account.asked.map((d) => <Chip key={d} variant="outlined" label={`${d}: not proven yet`} onDelete={busy ? undefined : () => run(() => BulkMail.removeDomain(account.tenant, d))} />)}
          </Stack>
        </Box>
      )}
      {!account.paused && (
        <Stack direction="row" spacing={1} sx={{ alignItems: 'flex-start' }}>
          <TextField label="Why" size="small" sx={{ width: 260 }} value={why} onChange={(e) => setWhy(e.target.value)} helperText="Its people read this" />
          <Button color="warning" sx={{ height: 40 }} disabled={busy} onClick={() => run(() => BulkMail.pause(account.tenant, why), () => setWhy(''))}>Pause its email</Button>
        </Stack>
      )}
    </Stack>
  )
}

function Setup({ data }: { data: BulkMailOverview }) {
  if (!data.ready) return <Alert severity="info">Not set up yet: run scripts/bulk-mail-setup.sh, which connects your Amazon SES account. What you set here holds from then on.</Alert>
  if (data.problem) return <Alert severity="error">Marketing email cannot go out now: {data.problem}</Alert>
  if (!data.approved) return <Alert severity="warning">Amazon has not approved your account for sending yet. Until it does, only test emails go out, to addresses you verified there.</Alert>
  return null
}

export default function BulkMailTab({ tenant }: { tenant: TenantSummary }) {
  const { data, error } = useBulkMailTenants()
  const [busy, setBusy] = useState(false)
  const [notice, setNotice] = useState<Notice>()
  const run: Run = (op, done) => {
    setBusy(true)
    setNotice(undefined)
    op().then(
      (text) => { setNotice({ severity: 'success', text }); done?.() },
      (err: Error) => setNotice({ severity: 'error', text: err.message }),
    ).finally(() => setBusy(false))
  }
  if (error) return <Alert severity="error">{error.message}</Alert>
  if (!data) return <CircularProgress size={24} />
  if (!data.here) {
    return <Typography variant="body2" color="text.secondary">This server has no bulk mail of its own, since it has no Infrastructure tenant. Tenants connect their own provider.</Typography>
  }
  const account = data.tenants.find((t) => t.tenant === tenant.id)
  return (
    <Stack spacing={3} sx={{ maxWidth: 720 }}>
      <Setup data={data} />
      {notice && <Alert severity={notice.severity} onClose={() => setNotice(undefined)}>{notice.text}</Alert>}
      {account ? <Tenant account={account} busy={busy} run={run} /> : <Typography variant="body2" color="text.secondary">{tenant.name} is part of Axiom itself, and sends no marketing email.</Typography>}
      <Box>
        <Typography variant="subtitle1" component="h3" sx={{ mb: 1.5 }}>Everyone</Typography>
        <LimitField
          label="Emails a month for everyone"
          now={data.monthly}
          helper="For every tenant without a limit of its own"
          action="Set for everyone"
          busy={busy}
          onSave={(monthly, done) => run(() => BulkMail.change({ monthly }), done)}
        />
      </Box>
      <Typography variant="body2" color="text.secondary">
        This is marketing email sent through your Amazon SES account. A tenant at its limit waits for the next month (UTC) by itself, and one with too many bounces or complaints is paused by itself.
      </Typography>
    </Stack>
  )
}
