// A tenant's prepaid AI credits in Administration › Tenants (forge 250b-1):
// what it has left and what that can cost, giving more, and the margin. Only
// who may give credits sees it, since the tenant never sees dollars.

import { useMemo, useState, type FormEvent } from 'react'
import { Alert, Box, Button, CircularProgress, FormControlLabel, InputAdornment, List, ListItem, ListItemText, Stack, Switch, TextField, Typography } from '@mui/material'
import { AICredits, useAICreditAccounts, type AICreditAccount } from '../../services/AICredits.ts'
import type { TenantSummary } from '../../services/Tenants.ts'
import { TimeStamp } from '../../time/TimeStamp.tsx'

type Notice = { severity: 'success' | 'error'; text: string } | undefined

const dollars = (n: number) => n.toLocaleString('en-US', { style: 'currency', currency: 'USD' })
const count = (n: number) => n.toLocaleString(undefined, { maximumFractionDigits: 1 })
const newKey = () => crypto.randomUUID()

function Figure({ label, value, detail }: { label: string; value: string; detail?: string }) {
  return (
    <Box sx={{ minWidth: 130 }}>
      <Typography variant="caption" color="text.secondary">{label}</Typography>
      <Typography variant="h5" component="p" sx={{ fontVariantNumeric: 'tabular-nums' }}>{value}</Typography>
      {detail && <Typography variant="caption" color="text.secondary">{detail}</Typography>}
    </Box>
  )
}

function Account({ account }: { account: AICreditAccount }) {
  const [amount, setAmount] = useState('')
  const [margin, setMargin] = useState('')
  const [note, setNote] = useState('')
  const [key, setKey] = useState(newKey)
  const [busy, setBusy] = useState(false)
  const [notice, setNotice] = useState<Notice>()
  const paid = Number(amount)
  const share = margin === '' ? account.margin : Number(margin)
  const badMargin = !(share >= 0 && share < 100)
  const valid = amount.trim() !== '' && Number.isFinite(paid) && paid !== 0 && Math.abs(paid * 100 - Math.round(paid * 100)) < 1e-6
  const grants = useMemo(() => [...account.grants].reverse(), [account.grants])

  const run = async (op: () => Promise<string>, done?: () => void) => {
    setBusy(true)
    setNotice(undefined)
    try {
      setNotice({ severity: 'success', text: await op() })
      done?.()
    } catch (err) {
      setNotice({ severity: 'error', text: (err as Error).message })
    } finally {
      setBusy(false)
    }
  }
  const give = (e: FormEvent) => {
    e.preventDefault()
    void run(
      () => AICredits.give({ tenant: account.tenant, dollars: paid, margin: margin === '' ? undefined : share, note: note.trim() || undefined, key }),
      () => { setAmount(''); setMargin(''); setNote(''); setKey(newKey()) },
    )
  }

  return (
    <Stack spacing={3} sx={{ maxWidth: 720 }}>
      {account.free ? (
        <Alert severity="info">
          {account.name} uses this server's AI keys without a limit.{account.default ? ' It is the tenant of whoever runs this server.' : ''} Once you give it credits, it is held to them.
        </Alert>
      ) : (
        <Stack direction="row" sx={{ flexWrap: 'wrap', gap: 3 }}>
          <Figure label="Credits left" value={count(account.left)} detail={`of ${count(account.given)} given`} />
          <Figure label="Used this month" value={count(account.month)} />
          <Figure label="Can still cost you" value={`${dollars(account.costLeft / 1e6)}`} detail={`at most, at a ${account.margin}% margin`} />
        </Stack>
      )}
      <Stack component="form" spacing={2} onSubmit={give}>
        <Typography variant="subtitle1" component="h3">Give credits</Typography>
        <Stack direction="row" sx={{ flexWrap: 'wrap', gap: 2 }}>
          <TextField
            label="What they pay"
            sx={{ width: 220 }}
            value={amount}
            onChange={(e) => setAmount(e.target.value)}
            size="small"
            slotProps={{ input: { startAdornment: <InputAdornment position="start">$</InputAdornment> }, htmlInput: { inputMode: 'decimal' } }}
            helperText={valid ? `${count(Math.round(paid * 100))} credits` : 'A credit is a cent; minus takes back'}
          />
          <TextField
            label="Your margin"
            sx={{ width: 220 }}
            value={margin}
            placeholder={String(account.margin)}
            onChange={(e) => setMargin(e.target.value)}
            size="small"
            error={badMargin}
            slotProps={{ input: { endAdornment: <InputAdornment position="end">%</InputAdornment> }, htmlInput: { inputMode: 'decimal' }, inputLabel: { shrink: true } }}
            helperText={badMargin ? 'From 0 to less than 100' : valid && paid > 0 ? `Costs you at most ${dollars(paid * (1 - share / 100))}` : 'For all the credits it has left'}
          />
          <TextField label="Note" value={note} onChange={(e) => setNote(e.target.value)} size="small" helperText="The tenant does not see it" sx={{ flex: 1, minWidth: 220 }} />
        </Stack>
        <Stack direction="row" spacing={1}>
          <Button type="submit" variant="contained" disabled={busy || !valid || badMargin}>{paid < 0 ? 'Take back' : 'Give credits'}</Button>
          {margin !== '' && !badMargin && share !== account.margin && amount === '' && (
            <Button disabled={busy} onClick={() => void run(() => AICredits.change({ tenant: account.tenant, margin: share }), () => setMargin(''))}>Change the margin only</Button>
          )}
        </Stack>
      </Stack>
      {notice && <Alert severity={notice.severity} onClose={() => setNotice(undefined)}>{notice.text}</Alert>}
      <FormControlLabel
        control={<Switch checked={account.free} disabled={busy} onChange={(_, free) => void run(() => AICredits.change({ tenant: account.tenant, free }))} />}
        label="No limit: it uses this server's AI keys without credits"
      />
      {grants.length > 0 && (
        <Box>
          <Typography variant="subtitle1" component="h3">Given so far</Typography>
          <List dense disablePadding aria-label="Credits given">
            {grants.map((g) => (
              <ListItem key={g.id} disableGutters>
                <ListItemText
                  primary={`${g.credits > 0 ? '+' : ''}${count(g.credits)} credits (${dollars(g.credits / 100)})${g.note ? `: ${g.note}` : ''}`}
                  secondary={<><TimeStamp value={g.at} variant="body2" />{g.by ? ` · ${g.by}` : ''}</>}
                />
              </ListItem>
            ))}
          </List>
        </Box>
      )}
      <Typography variant="body2" color="text.secondary">
        A call to an AI model starts only if its highest possible cost fits what is left, so a tenant never goes beyond its credits. Calls made with a key of its own cost no credits. Its people see credits, never dollars or your margin.
      </Typography>
    </Stack>
  )
}

export default function AICreditsTab({ tenant }: { tenant: TenantSummary }) {
  const { data, error } = useAICreditAccounts()
  if (error) return <Alert severity="error">{error.message}</Alert>
  if (!data) return <CircularProgress size={24} />
  if (!data.metered) {
    return <Typography variant="body2" color="text.secondary">This server does not count AI credits: it has no Infrastructure tenant, so every tenant uses its AI keys freely.</Typography>
  }
  const account = data.accounts.find((a) => a.tenant === tenant.id)
  if (!account) return <Typography variant="body2" color="text.secondary">{tenant.name} is part of Axiom itself, and pays for no AI.</Typography>
  return <Account account={account} />
}
