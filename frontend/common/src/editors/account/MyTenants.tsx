import { useCallback, useEffect, useState, type FormEvent, type ReactNode } from 'react'
import {
  Alert, Box, Button, Chip, CircularProgress, Dialog, DialogActions, DialogContent, DialogTitle, List, ListItem, ListItemText, Paper, Stack, TextField, Tooltip, Typography,
} from '@mui/material'
import { AppCatalog, personalPlan, type PersonalPlans } from '../../services/AppCatalog.ts'
import { BusyTimes, type BusySide } from '../../services/BusyTimes.ts'
import { Identity, type PrivateAddressResponse } from '../../services/Identity.ts'
import { ServiceError, Tenants, type MakePersonalResponse, type MySidesResponse, type PersonalPerson, type Side, type TenantExport, type TenantRemoval } from '../../services/Tenants.ts'
import { PersonalMark } from '../../session/PersonalMark.tsx'
import { usePrivateAddress } from '../../session/PrivateAddress.tsx'
import { session, useSession } from '../../session/session.ts'
import { TimeStamp } from '../../time/TimeStamp.tsx'
import DeletedTenants from '../tenants/DeletedTenants.tsx'
import { BusyTimesOf } from './BusyTimes.tsx'
import MyCopies from './MyCopies.tsx'
import { PayButtons, WhoPays } from './WhoPays.tsx'
import TakeThingsDialog from './TakeThingsDialog.tsx'
import { own } from './payText.ts'
import { pay } from './pay.ts'
import { asked, closing, listed, mayTurn, offered, room, whom, whyStay } from './personal.ts'

const states = { waiting: 'has not answered yet', yes: 'said yes', no: 'said no' }

// What a press asks first
export interface Confirm {
  title: string
  body: ReactNode
  action: string
  color?: 'error'
  goes?: boolean // the tenant closes at once, and a copy asked for with it
  take?: Side // offers to take a copy first
  own?: boolean // run says itself how it went
  run?: () => Promise<unknown> // none: there is nothing to confirm yet
}

// Asking somebody into the caller's personal tenant, by username or by a
// link mailed to them: that nobody has the name is never said.
function AskIn({ left, onAsk }: { left: number; onAsk: (who: string) => Promise<boolean> }) {
  const [username, setUsername] = useState('')
  const [busy, setBusy] = useState(false)
  const ask = async (e: FormEvent) => {
    e.preventDefault()
    setBusy(true)
    if (await onAsk(username.trim())) setUsername('')
    setBusy(false)
  }
  return (
    <Stack component="form" direction="row" spacing={1} onSubmit={ask} sx={{ alignItems: 'flex-start' }}>
      <TextField
        size="small" label="Username or email" value={username} onChange={(e) => setUsername(e.target.value)} sx={{ flex: 1 }}
        helperText={`Ask ${left === 1 ? 'one more person' : `up to ${left} more people`} in. By username they see the question in their own account; by email they get a link, and need no account yet. They come in once they say yes.`}
        slotProps={{ htmlInput: { autoCapitalize: 'none', autoComplete: 'off' } }}
      />
      <Button type="submit" disabled={busy || !username.trim()} sx={{ mt: 0.25 }}>Ask</Button>
    </Stack>
  )
}

// One tenant: who is in a personal one, what was asked, and what the caller
// may do with it.
function SideCard({ side, plans, busy, most, off, current, act, confirm, take }: {
  side: Side
  plans?: PersonalPlans
  busy?: BusySide
  most: number
  off?: boolean // no more personal tenants are made here
  current: string
  act: (done: string | undefined, op: () => Promise<unknown>) => Promise<boolean>
  confirm: (c: Confirm) => void
  take: (side: Side) => void
}) {
  const me = useSession().account?.user.id
  const stay = whyStay(side, current)
  const turning = side.questions.filter((q) => q.kind === 'turn')
  const waiting = turning.filter((q) => q.state === 'waiting').map((q) => q.name)
  const others = side.people.filter((p) => p.userId !== me).map((p) => p.name)
  const plan = side.personal && !side.closesAt ? plans?.tenants.find((t) => t.tenantId === side.id) : undefined

  const turn = () => {
    if (side.problems.length) {
      confirm({ title: `${side.name} cannot be personal yet`, action: 'Close', body: <Box component="ul" sx={{ m: 0, pl: 2.5 }}>{side.problems.map((p) => <li key={p.code}>{p.text}</li>)}</Box> })
      return
    }
    confirm({
      title: `Make ${side.name} your personal tenant?`,
      action: others.length ? `Ask ${listed(others)}` : 'Make it mine',
      body: (
        <>
          Everything in it stays as it is. It then counts as your own rather than a business’s: at most {most} people are in it, and nobody comes in without saying yes themselves.
          {others.length > 0 && ` ${listed(others)} ${others.length > 1 ? 'are' : 'is'} asked first, and it changes once ${others.length > 1 ? 'they all have' : 'they have'} said yes.`} You have one personal tenant, and this cannot be turned back into a business’s.
        </>
      ),
      run: () => Tenants.makePersonal(side.id),
    })
  }
  const handOver = (p: PersonalPerson) => confirm({
    title: `Hand ${side.name} over to ${p.name}?`,
    action: `Ask ${p.name}`,
    body: `${p.name} is asked first. With their yes it is theirs, with everything in it. You stay in it until you leave, and may then have another personal tenant.`,
    run: () => Tenants.handOver(side.id, p.userId),
  })
  const close = () => {
    const words = closing(side, others)
    confirm({ title: words.title, action: words.action, color: 'error', body: words.text, take: side, goes: !others.length, run: () => Tenants.closePersonal(side.id) })
  }

  return (
    <Paper variant="outlined" sx={{ p: 1.5 }} aria-label={side.name} role="group">
      <Stack direction="row" spacing={1} sx={{ alignItems: 'center', flexWrap: 'wrap', rowGap: 1 }}>
        <Typography sx={{ minWidth: 0, overflowWrap: 'anywhere' }}>{side.name}</Typography>
        {side.personal && <PersonalMark />}
        {side.id === current && <Chip size="small" label="Current" />}
        <Box sx={{ flex: 1 }} />
        {side.id !== current && <Button size="small" onClick={() => void act(undefined, () => session.switchTenant(side.id))}>Switch</Button>}
        <Button size="small" aria-label={`Take your things from ${side.name}`} onClick={() => take(side)}>Take your things…</Button>
        {!side.mine && (
          <Tooltip title={stay ?? ''}>
            <span>
              <Button
                size="small" disabled={!!stay}
                onClick={() => confirm({
                  title: `Leave ${side.name}?`, action: 'Leave', color: 'error', take: side,
                  body: side.personal
                    ? 'You no longer see anything in it. What you made stays there, and you get a copy of it: here under Your copies, for 14 days. To come back you have to be asked in again.'
                    : 'You no longer see anything in it. What you made there stays there. To come back you have to be let in again.',
                  run: () => Tenants.leave(side.id),
                })}
              >
                Leave…
              </Button>
            </span>
          </Tooltip>
        )}
        {side.mine && !side.closesAt && (
          <Tooltip title={!others.length && side.id === current ? 'Switch to another tenant first' : ''}>
            <span>
              <Button size="small" color="error" disabled={!others.length && side.id === current} onClick={close}>Close…</Button>
            </span>
          </Tooltip>
        )}
      </Stack>
      {side.closesAt && (
        <Alert
          severity="warning" sx={{ mt: 1 }}
          action={side.mine && <Button color="inherit" size="small" onClick={() => void act(`${side.name} stays.`, () => Tenants.keepPersonal(side.id))}>Keep it</Button>}
        >
          It closes on <TimeStamp value={side.closesAt} format="date" variant="body2" />. {side.mine ? `${listed(others)} ${others.length > 1 ? 'have' : 'has'} been told.` : 'What you made in it is put together for you then, to download here for 14 days.'}
        </Alert>
      )}
      {side.personal && (
        <List dense disablePadding sx={{ mt: 0.5 }}>
          {side.people.map((p) => (
            <ListItem key={p.userId} disableGutters>
              <ListItemText primary={p.userId === me ? `${p.name} (you)` : p.name} secondary={p.mine ? (p.userId === me ? 'It is yours' : 'It is theirs') : undefined} />
              {side.mine && p.userId !== me && (
                <>
                  <Button size="small" onClick={() => handOver(p)}>Hand over…</Button>
                  <Button
                    size="small" color="error"
                    onClick={() => confirm({
                      title: `Take ${p.name} out of ${side.name}?`, action: 'Take out', color: 'error',
                      body: 'They no longer see anything in it. What they made there stays, and they get a copy of it, which they can download for 14 days.',
                      run: () => Tenants.removeMember(side.id, p.userId),
                    })}
                  >
                    Take out…
                  </Button>
                </>
              )}
            </ListItem>
          ))}
        </List>
      )}
      {plans && plan && <WhoPays name={side.name} plan={plan} plans={plans} others={others} act={act} confirm={confirm} />}
      {side.personal && busy && <BusyTimesOf side={busy} act={act} />}
      {side.questions.filter((q) => q.kind !== 'turn' || !side.personal).map((q) => (
        <Stack key={q.id} direction="row" spacing={1} sx={{ alignItems: 'center' }}>
          <Typography variant="body2" color="text.secondary" sx={{ flex: 1 }}>
            {q.kind === 'own' ? `${q.name}, asked to take it over, ` : `${q.name} `}
            {states[q.state]}
          </Typography>
          {q.state !== 'no' && <Button size="small" onClick={() => void act(undefined, () => Tenants.withdraw(q.id))}>Take back</Button>}
        </Stack>
      ))}
      {side.helps.length > 0 && (
        <Box sx={{ mt: 1 }}>
          <Typography variant="subtitle2" component="h3">Let in to help</Typography>
          <List dense disablePadding>
            {side.helps.map((h) => (
              <ListItem key={`${h.userId} ${h.since}`} disableGutters>
                <ListItemText
                  primary={h.name}
                  secondary={<><TimeStamp value={h.since} variant="body2" prefix={h.over ? '' : 'Since '} /> <TimeStamp value={h.until} variant="body2" prefix={h.over ? 'to ' : 'until '} /></>}
                />
                {!h.over && <Button size="small" color="error" onClick={() => void act(`${h.name} is out of ${side.name}.`, () => Tenants.endHelp(side.id, h.userId))}>End now</Button>}
              </ListItem>
            ))}
          </List>
        </Box>
      )}
      {side.mine && room(side, most) > 0 && <Box sx={{ mt: 1 }}><AskIn left={room(side, most)} onAsk={(name) => act(name.includes('@') ? `A link is on its way to ${name}.` : `${name} is asked, if somebody has that username.`, () => Tenants.ask(side.id, whom(name)))} /></Box>}
      {!off && mayTurn(side) && (
        waiting.length ? (
          <Typography variant="body2" color="text.secondary">It becomes your personal tenant once {listed(waiting)} {waiting.length > 1 ? 'have' : 'has'} said yes.</Typography>
        ) : (
          <Button size="small" onClick={turn} sx={{ ml: -0.5 }}>Make it my personal tenant…</Button>
        )
      )}
    </Paper>
  )
}

// Account › Tenants: what the person is asked, the tenants they are in,
// their personal one among them (forge 79a-1), and those they deleted that
// can be brought back (forge 88k-10).
function MyTenants() {
  const { account } = useSession()
  const [mine, setMine] = useState<MySidesResponse>()
  const [plans, setPlans] = useState<PersonalPlans>()
  const [busy, setBusy] = useState<BusySide[]>([])
  const [address, setAddress] = useState<PrivateAddressResponse>()
  const [removals, setRemovals] = useState<TenantRemoval[]>([])
  const { run: withAddress, open: giveAddress, dialog } = usePrivateAddress()
  const [copies, setCopies] = useState<TenantExport[]>([])
  const [taking, setTaking] = useState<Side & { goes?: boolean }>()
  const [error, setError] = useState<string>()
  const [done, setDone] = useState<string>()
  const [confirming, setConfirming] = useState<Confirm>()
  // The new personal tenant whose applications are being installed, or were not
  const [settling, setSettling] = useState<{ id: string; name: string; failed?: string }>()
  const loadCopies = useCallback(() => void Tenants.exports().then((r) => setCopies(r.exports), (err: Error) => setError(err.message)), [])
  // Who pays is told by itself: the rest is here without it
  const loadPlans = useCallback(() => AppCatalog.personalPlans().then(setPlans, () => setPlans(undefined)), [])
  const load = useCallback(async () => {
    void loadPlans()
    void BusyTimes.look().then(setBusy, () => setBusy([]))
    try {
      const [sides, deleted, own] = await Promise.all([Tenants.mine(), Tenants.removals(), Identity.privateAddress()])
      setMine(sides)
      setAddress(own)
      setRemovals(deleted.removals.filter((r) => r.own))
    } catch (err) {
      setError((err as Error).message)
    }
  }, [loadPlans])
  useEffect(() => {
    void load()
    loadCopies()
  }, [load, loadCopies])
  // What was just paid for is put in place on the server within a minute or
  // two, and shown here as it is
  const finishing = !!plans && (plans.finishing || plans.tenants.some((t) => t.finishing))
  useEffect(() => {
    if (!finishing) return
    const timer = setInterval(() => void loadPlans(), 5000)
    return () => {
      clearInterval(timer)
      void Promise.all([load(), session.look()])
    }
  }, [finishing, load, loadPlans])

  // The account in the menus follows what changed here
  const act = async (said: string | undefined, op: () => Promise<unknown>) => {
    setError(undefined)
    setDone(undefined)
    let ok = true
    try {
      ok = !!(await withAddress(async () => {
        await op()
        return true
      }))
      if (ok) setDone(said)
    } catch (err) {
      ok = false
      setError(err instanceof ServiceError || err instanceof Error ? err.message : String(err))
    }
    await Promise.all([load(), session.look()])
    // Stripe tells of a change to a bill a moment later
    if (ok && plans?.tenants.some((t) => t.subscription)) setTimeout(() => void loadPlans(), 4000)
    return ok
  }

  // Puts what the Personal plan holds into a new tenant (forge 79b-2)
  const settle = async ({ id, name }: { id: string; name: string }) => {
    setSettling({ id, name })
    // The server puts its library applications into a new tenant at the same
    // time and may win one of them, so an install that fails is tried again
    for (let left = 3; ; left--) {
      try {
        await AppCatalog.install(personalPlan, id)
        break
      } catch (err) {
        const code = err instanceof ServiceError ? err.errorCode : undefined
        if (code === 'app_installed') break
        if (code !== 'install_failed' || !left) {
          setSettling({ id, name, failed: (err as Error).message })
          return
        }
        await new Promise((r) => setTimeout(r, 2000))
      }
    }
    setSettling(undefined)
    setDone(`${name} is ready. Switch to it to begin.`)
  }
  const make = async () => {
    let made: MakePersonalResponse | undefined
    await act(undefined, async () => { made = await Tenants.makePersonal() })
    if (made?.covered && made.tenant) await settle(made.tenant)
  }

  if (!account) return null
  return (
    <Stack spacing={2} sx={{ maxWidth: 560 }}>
      <Typography variant="h6" component="h2">Tenants</Typography>
      {error && <Alert severity="error" onClose={() => setError(undefined)}>{error}</Alert>}
      {done && <Alert severity="success" onClose={() => setDone(undefined)}>{done}</Alert>}
      {settling && (
        <Alert
          severity={settling.failed ? 'warning' : 'info'} icon={settling.failed ? undefined : <CircularProgress size={20} aria-hidden />} role="status"
          action={settling.failed && <Button color="inherit" size="small" onClick={() => void settle(settling)}>Try again</Button>}
        >
          {settling.failed ? `${settling.name} is made, but not all its applications are in it: ${settling.failed}` : `${settling.name} is made. Its applications are being installed, which takes a minute.`}
        </Alert>
      )}
      {finishing && (
        <Alert severity="info" icon={<CircularProgress size={20} aria-hidden />} role="status">
          Thank you, it is paid. {plans.finishing ? 'Your personal tenant is being made' : 'The applications are being installed'}, which takes a minute or two. You need not wait here.
        </Alert>
      )}
      {mine?.offer && (
        <Paper variant="outlined" sx={{ p: 2, borderColor: 'primary.main' }} role="group" aria-label={offered.title}>
          <Typography sx={{ fontWeight: 600 }}>{offered.title}</Typography>
          <Typography variant="body2" color="text.secondary" sx={{ my: 1 }}>{offered.text}</Typography>
          <Stack direction="row" spacing={1}>
            <Button variant="contained" size="small" onClick={() => void make()}>Make it</Button>
            <Button size="small" onClick={() => void act('You can make one here whenever you like.', () => Tenants.laterPersonal())}>Not now</Button>
          </Stack>
        </Paper>
      )}
      {mine?.questions.map((q) => {
        const words = asked(q, mine.most)
        return (
          <Paper key={q.id} variant="outlined" sx={{ p: 2, borderColor: 'primary.main' }} role="group" aria-label={words.title}>
            <Typography sx={{ fontWeight: 600 }}>{words.title}</Typography>
            <Typography variant="body2" color="text.secondary" sx={{ my: 1 }}>{words.text}</Typography>
            <Stack direction="row" spacing={1} sx={{ alignItems: 'center', flexWrap: 'wrap', rowGap: 1 }}>
              <Button variant="contained" size="small" onClick={() => void act(undefined, () => Tenants.answer(q.id, true))}>{words.yes}</Button>
              <Button size="small" onClick={() => void act(undefined, () => Tenants.answer(q.id, false))}>No</Button>
              <Box sx={{ flex: 1 }} />
              <TimeStamp value={q.expires} prefix="Answer by " />
            </Stack>
          </Paper>
        )
      })}
      {mine?.sides.map((s) => <SideCard key={s.id} side={s} plans={plans} busy={busy.find((b) => b.id === s.id)} most={mine.most} off={mine.off} current={account.tenantId} act={act} confirm={setConfirming} take={setTaking} />)}
      {plans?.new && (
        <Paper variant="outlined" sx={{ p: 1.5 }} role="group" aria-label={own.title}>
          <Typography>{own.title}</Typography>
          <Typography variant="body2" color="text.secondary" sx={{ my: 1 }}>{own.text(mine?.most ?? 3)}</Typography>
          <PayButtons items={plans.items} currency={plans.currency} people={1} onPay={(item) => act(undefined, () => pay('0', item))} />
        </Paper>
      )}
      {mine?.mayMake && !mine.offer && (
        <Box>
          <Button
            variant="outlined"
            onClick={() => setConfirming({
              title: 'Make a personal tenant?', action: 'Make it',
              body: `A tenant that is your own, beside any business you work in: for your own notes, books, games and plans. Up to ${mine.most} people may be in it, whom you ask yourself.${mine.sponsored ? ' It costs you nothing while a business pays for your seat.' : ''}`,
              run: make, own: true,
            })}
          >
            Make a personal tenant…
          </Button>
        </Box>
      )}
      {address && (address.address || mine?.sides.some((s) => s.personal)) && (
        <Paper variant="outlined" sx={{ p: 1.5 }} role="group" aria-label="Private address">
          <Stack direction="row" spacing={1} sx={{ alignItems: 'center' }}>
            <Box sx={{ flex: 1, minWidth: 0 }}>
              <Typography>Private address</Typography>
              <Typography variant="body2" color="text.secondary" sx={{ overflowWrap: 'anywhere' }}>{address.address ?? 'None yet'}</Typography>
            </Box>
            <Button size="small" onClick={() => void giveAddress(address.address).then((yes) => (yes ? load() : undefined))}>{address.address ? 'Change…' : 'Give one…'}</Button>
          </Stack>
          <Typography variant="body2" color="text.secondary" sx={{ mt: 1 }}>We write there about your personal tenant: who came in or left, who was let in to help, and a new browser. By it you also get a new password. No business you work with is shown it.</Typography>
        </Paper>
      )}
      {copies.length > 0 && <MyCopies copies={copies} onChange={loadCopies} />}
      {removals.length > 0 && <DeletedTenants removals={removals} onChange={() => void Promise.all([load(), session.look()])} />}
      <Dialog open={!!confirming} onClose={() => setConfirming(undefined)} maxWidth="xs" fullWidth>
        <DialogTitle>{confirming?.title}</DialogTitle>
        <DialogContent>
          <Typography variant="body2" component="div">{confirming?.body}</Typography>
        </DialogContent>
        <DialogActions>
          {confirming?.take && <Button sx={{ mr: 'auto' }} onClick={() => { setTaking(confirming.take && { ...confirming.take, goes: confirming.goes }); setConfirming(undefined) }}>Take your things first…</Button>}
          {confirming?.run && <Button onClick={() => setConfirming(undefined)}>Cancel</Button>}
          <Button
            variant={confirming?.run ? 'contained' : 'text'} color={confirming?.color}
            onClick={() => {
              const { run, own } = confirming ?? {}
              setConfirming(undefined)
              if (run) void (own ? run() : act(undefined, run))
            }}
          >
            {confirming?.action}
          </Button>
        </DialogActions>
      </Dialog>
      {dialog}
      {taking && <TakeThingsDialog tenant={taking} owner={!!taking.owner} deleting={taking.goes} onClose={() => setTaking(undefined)} onAsked={loadCopies} />}
    </Stack>
  )
}

export default MyTenants
