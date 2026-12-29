// mail.caution (forge 7t-3, 7t-5): the caution zone of a mail account's
// settings, where it is moved to another of the person's tenants or taken
// out of Axiom; and mail.moves, how those that go on or ended are doing,
// wherever the account is by now. The names of a person's other tenants
// come from the server straight to the window: they are never in the
// page's state, a graph's trace or the chat's view of the page.

import { useEffect, useState, type ReactNode } from 'react'
import { Alert, Box, Button, Dialog, DialogActions, DialogContent, DialogTitle, FormControlLabel, LinearProgress, Paper, Radio, RadioGroup, Skeleton, Stack, TextField, Typography } from '@mui/material'
import type { RendererProps } from '../../points.ts'
import { useCompact } from '../../compact.ts'
import { live } from '../../../live/LiveConnection.ts'
import { useQuery } from '../../../live/useQuery.ts'
import { log } from '../../../logging/index.ts'
import { NamedIcon } from '../mui/icons.tsx'
import { withSecondStep } from '../../../session/secondStep/needed.ts'
import { SecondStepHint } from '../../../session/secondStep/SecondStepHost.tsx'
import { useSession } from '../../../session/session.ts'
import { useCan } from '../../../session/permissions.ts'
import { defaultWorkspaceId } from '../../../workspace/current.ts'
import { workspaces } from '../../../workspace/workspaceStore.ts'
import { counted, confirms, goesAlong, inWords, isOver, type Look, type Move } from './moves.ts'

const moveLog = log.In('mail').Tags('move')

const said = (err: unknown) => (err instanceof Error && err.message ? err.message : 'That did not work. Try again.')

const useMoves = () => useQuery<{ moves: Move[] }>('mailMove.moves').data?.moves ?? []

export function MailCaution(p: RendererProps) {
  const account = typeof p.props.account === 'string' ? p.props.account : ''
  const address = typeof p.props.address === 'string' ? p.props.address : ''
  const { account: me } = useSession()
  const can = useCan()
  const [asking, setAsking] = useState<'move' | 'remove'>()
  const move = useMoves().find((m) => m.account === account && !isOver(m))
  // The server decides; this only leaves out what it would refuse
  const mine = !!me && (p.props.shared === true ? can('grant.write') : String(p.props.owner ?? '') === me.user.id)
  if (!account || !address || !mine) return null
  const elsewhere = me.tenants.some((t) => t.id !== me.tenantId)
  return (
    <Box component="section" aria-labelledby="mail-caution" data-mail-caution sx={{ border: 1, borderColor: 'warning.main', borderRadius: 1, p: 2, mt: 2 }}>
      <Stack direction="row" spacing={1} sx={{ alignItems: 'center', mb: 1 }}>
        <NamedIcon name="warning" color="warning" fontSize="small" />
        <Typography id="mail-caution" variant="subtitle1" component="h2">Caution zone</Typography>
      </Stack>
      {move ? (
        <Progress move={move} />
      ) : (
        <Stack spacing={2}>
          <Choice
            title="Move to another tenant"
            text={elsewhere ? 'The account goes to another of your tenants with all its mail, and nothing of it stays here.' : 'You are in no other tenant, so there is nowhere to move it.'}
            button="Move…"
            disabled={!elsewhere}
            onClick={() => setAsking('move')}
          />
          <Choice
            title="Remove from Axiom"
            text="Axiom forgets the account and all its mail. The mailbox at your mail service stays as it is."
            button="Remove…"
            onClick={() => setAsking('remove')}
          />
        </Stack>
      )}
      {asking && <Ask what={asking} account={account} address={address} onClose={() => setAsking(undefined)} />}
    </Box>
  )
}

function Choice({ title, text, button, disabled, onClick }: { title: string; text: string; button: string; disabled?: boolean; onClick: () => void }) {
  return (
    <Stack direction="row" sx={{ alignItems: 'center', justifyContent: 'space-between', flexWrap: 'wrap', gap: 1.5 }}>
      <Box sx={{ flex: '1 1 240px' }}>
        <Typography variant="body2" sx={{ fontWeight: 600 }}>{title}</Typography>
        <Typography variant="body2" color="text.secondary">{text}</Typography>
      </Box>
      <Button variant="outlined" color="warning" disabled={disabled} onClick={onClick} aria-label={`${title}…`}>{button}</Button>
    </Stack>
  )
}

// Progress is a move or removal under way.
function Progress({ move }: { move: Move }) {
  const [error, setError] = useState('')
  const [busy, setBusy] = useState(false)
  const stop = async () => {
    setBusy(true)
    setError('')
    try {
      await live.call('mailMove.stop', { account: move.account }, () => {})
    } catch (err) {
      moveLog.fromError(err).debug('a move was not stopped')
      setError(said(err))
    } finally {
      setBusy(false)
    }
  }
  const part = move.step === 'copy' && move.total > 0
  return (
    <Stack spacing={1} role="status" data-mail-move={move.state}>
      <Typography variant="body2">{inWords(move)}</Typography>
      <LinearProgress variant={part ? 'determinate' : 'indeterminate'} value={part ? Math.min(100, (move.done / move.total) * 100) : undefined} aria-label={inWords(move)} />
      <Stack direction="row" sx={{ alignItems: 'center', justifyContent: 'space-between', flexWrap: 'wrap', gap: 1 }}>
        <Typography variant="caption" color="text.secondary">
          {part ? `${move.done.toLocaleString()} of ${counted(move.total, 'item')}. ` : ''}You can close this; it goes on by itself.
        </Typography>
        {move.canStop && <Button size="small" disabled={busy} onClick={() => void stop()}>Stop</Button>}
      </Stack>
      {error && <Alert severity="error">{error}</Alert>}
    </Stack>
  )
}

const dismissedKey = 'mail.moves.seen'
const seen = (): string[] => {
  try {
    return JSON.parse(localStorage.getItem(dismissedKey) ?? '[]') as string[]
  } catch {
    return []
  }
}

// MailMoves lists the person's moves out of and into this tenant: those
// under way, and what came of the others until they are dismissed here.
export function MailMoves() {
  const { account: me } = useSession()
  const moves = useMoves()
  const [gone, setGone] = useState(seen)
  const [error, setError] = useState('')
  if (!me) return null
  const name = (m: Move) => `${m.account}@${m.ended ?? ''}`
  const shown = moves.filter((m) => !isOver(m) || !gone.includes(name(m)))
  if (shown.length === 0) return null
  const dismiss = (m: Move) => {
    const next = [...gone, name(m)].slice(-50)
    setGone(next)
    try {
      localStorage.setItem(dismissedKey, JSON.stringify(next))
    } catch {
      // it is only shown again
    }
  }
  const open = (m: Move) =>
    workspaces.switchTenant({ tenant: { id: m.to ?? '', name: m.toName }, workspace: { id: defaultWorkspaceId, name: 'Default' } }).catch((err) => {
      moveLog.fromError(err).warn('cannot open the other tenant')
      setError(said(err))
    })
  // As wide as what it stands under, and never what makes that wider
  return (
    <Stack spacing={1} data-mail-moves sx={{ width: 0, minWidth: '100%', overflowWrap: 'anywhere' }}>
      {shown.map((m) =>
        isOver(m) ? (
          <Alert key={name(m)} severity={m.state === 'failed' ? 'warning' : m.state === 'stopped' ? 'info' : 'success'} onClose={() => dismiss(m)} data-mail-move={m.state}>
            {inWords(m, m.to === me.tenantId)}
            {m.problem ? ` ${m.problem}` : ''}
            {m.state === 'moved' && m.to !== me.tenantId && (
              <Box sx={{ mt: 0.5 }}>
                <Button size="small" color="inherit" variant="outlined" onClick={() => void open(m)}>Open {m.toName || 'it there'}</Button>
              </Box>
            )}
          </Alert>
        ) : (
          <Paper key={name(m)} variant="outlined" sx={{ p: 1.5 }}>
            <Progress move={m} />
          </Paper>
        ),
      )}
      {error && <Alert severity="error" onClose={() => setError('')}>{error}</Alert>}
    </Stack>
  )
}

// Ask is the window: what is to happen, then the address typed.
function Ask({ what, account, address, onClose }: { what: 'move' | 'remove'; account: string; address: string; onClose: () => void }) {
  const compact = useCompact()
  const [look, setLook] = useState<Look>()
  const [to, setTo] = useState('')
  const [step, setStep] = useState(0)
  const [typed, setTyped] = useState('')
  const [error, setError] = useState('')
  const [busy, setBusy] = useState(false)
  useEffect(() => {
    const stop = new AbortController()
    live
      .call('mailMove.look', { account }, (event, data) => event === 'result' && !stop.signal.aborted && setLook(data as Look), stop.signal)
      .catch((err) => {
        if (stop.signal.aborted) return
        moveLog.fromError(err).debug('an account to move was not looked at')
        setError(said(err))
      })
    return () => stop.abort()
  }, [account])
  const place = look?.tenants.find((t) => t.id === to)
  const steps = what === 'move' ? ['where', 'what', 'confirm'] : ['what', 'confirm']
  const at = steps[step]
  const held = what === 'move' ? look?.problem : look?.stays
  const run = async () => {
    setBusy(true)
    setError('')
    try {
      const go = () => live.call(what === 'move' ? 'mailMove.start' : 'mailMove.remove', { account, to: to || undefined, address: typed.trim() }, () => {})
      await (what === 'move' ? withSecondStep(go) : go())
      onClose()
    } catch (err) {
      moveLog.fromError(err).debug('an account was not moved')
      setError(said(err))
      setBusy(false)
    }
  }
  const ready = !!look && !held && (at === 'where' ? !!place && !place.problem : at === 'confirm' ? confirms(typed, address) && !busy : true)
  const next = () => (at === 'confirm' ? void run() : setStep(step + 1))
  return (
    <Dialog open onClose={busy ? undefined : onClose} fullWidth maxWidth="sm" fullScreen={compact} aria-labelledby="mail-ask">
      <DialogTitle id="mail-ask" sx={{ overflowWrap: 'anywhere' }}>{what === 'move' ? `Move ${address}` : `Remove ${address}`}</DialogTitle>
      <DialogContent>
        <Stack component="form" id="mail-ask-form" spacing={2} data-mail-ask={at} onSubmit={(e) => { e.preventDefault(); if (ready) next() }}>
          {!look && !error && <Stack spacing={1}><Skeleton /><Skeleton /><Skeleton width="60%" /></Stack>}
          {look && held && <Alert severity="warning">{held}</Alert>}
          {look && !held && at === 'where' && <Where look={look} to={to} onPick={setTo} />}
          {look && !held && at === 'what' && (what === 'move' ? <WhatMoves look={look} to={place?.name ?? ''} /> : <WhatGoes look={look} />)}
          {look && !held && at === 'confirm' && (
            <>
              <Typography variant="body2">
                {what === 'move' ? `Type the address to move it to ${place?.name ?? ''}.` : 'Type the address to remove it. This cannot be taken back.'}
              </Typography>
              <TextField autoFocus label="Email address" placeholder={address} value={typed} onChange={(e) => setTyped(e.target.value)} slotProps={{ htmlInput: { autoCapitalize: 'none', autoCorrect: 'off', spellCheck: false } }} autoComplete="off" />
              {what === 'move' && <SecondStepHint />}
            </>
          )}
          {error && <Alert severity="error">{error}</Alert>}
        </Stack>
      </DialogContent>
      <DialogActions>
        {step > 0 && <Button disabled={busy} onClick={() => setStep(step - 1)} sx={{ mr: 'auto' }}>Back</Button>}
        <Button disabled={busy} onClick={onClose}>Cancel</Button>
        <Button type="submit" form="mail-ask-form" variant="contained" color={at === 'confirm' ? 'warning' : 'primary'} disabled={!ready}>
          {at === 'confirm' ? (what === 'move' ? 'Move account' : 'Remove account') : 'Next'}
        </Button>
      </DialogActions>
    </Dialog>
  )
}

function Where({ look, to, onPick }: { look: Look; to: string; onPick: (id: string) => void }) {
  return (
    <>
      <Typography id="mail-where" variant="body2">Where should it go?</Typography>
      <RadioGroup aria-labelledby="mail-where" value={to} onChange={(_, v) => onPick(v)}>
        {look.tenants.map((t) => (
          <FormControlLabel
            key={t.id}
            value={t.id}
            disabled={!!t.problem}
            control={<Radio />}
            sx={{ alignItems: 'flex-start', mb: 1, '& .MuiRadio-root': { mt: -1 } }}
            label={
              <>
                <Typography variant="body1">{t.name}</Typography>
                {t.problem && <Typography variant="body2" color="text.secondary">{t.problem}</Typography>}
              </>
            }
          />
        ))}
      </RadioGroup>
      {look.tenants.length === 0 && <Alert severity="info">You are in no other tenant.</Alert>}
    </>
  )
}

function Points({ title, children }: { title: string; children: ReactNode[] }) {
  return (
    <Box>
      <Typography variant="subtitle2">{title}</Typography>
      <Box component="ul" sx={{ m: 0, pl: 2.5 }}>
        {children.filter(Boolean).map((c, i) => <Typography key={i} component="li" variant="body2">{c}</Typography>)}
      </Box>
    </Box>
  )
}

function WhatMoves({ look, to }: { look: Look; to: string }) {
  return (
    <>
      <Points title={`What goes to ${to}`}>
        {[
          goesAlong(look),
          'Its folders, labels, drafts, signature, templates and connections with their sign-ins.',
          'There it is a personal account, yours alone.',
        ]}
      </Points>
      <Points title="What changes here">
        {[
          'The account and everything in it is deleted here, and cannot be got back here.',
          look.others > 0 && `${counted(look.others, 'other person', 'other people')} who use it lose it.`,
          'Agents and automations here no longer see it. What agents did with its mail is deleted.',
          'What was made from its mail, such as tasks and notes, stays here.',
        ]}
      </Points>
      <Typography variant="body2" color="text.secondary">Mail goes on arriving while it moves. Until it has arrived there, you can stop it and it stays as it was.</Typography>
    </>
  )
}

function WhatGoes({ look }: { look: Look }) {
  return (
    <>
      {look.alone && <Alert severity="warning">Axiom may hold the only copy of this mail. What is not on another device or at your mail service is lost.</Alert>}
      <Points title="What is deleted from Axiom">
        {[
          goesAlong(look),
          'Its folders, drafts, templates and connections with their sign-ins.',
          look.others > 0 && `${counted(look.others, 'other person', 'other people')} who use it lose it.`,
        ]}
      </Points>
      <Points title="What stays">
        {[
          'The mailbox at your mail service, with the mail that is in it.',
          'What was made from its mail, such as tasks and notes.',
        ]}
      </Points>
    </>
  )
}
