// connection.form (forge 07c): makes or edits a connection. It picks a
// connector type implementing the contract (an offline one shown as
// such), draws its settings from the type's settings schema with
// Configuration's SchemaField, shows its secrets as write-only fields
// (a stored secret is only "set"; an empty field keeps it), and has Test
// (the connection.test call) and Save (connection.create or
// connection.update, sent with {secret: true} so DevTools records no
// secret). Generic over every connector type, scripted and announced ones
// included. After a create it goes on editing the new connection. A type
// with OAuth (forge 26a-1) shows who signed it in and Sign in with …
// (Sign in again once its sign-in expired), which opens the provider in a
// popup (the connection.signIn call) and hears the callback's result; with
// popups blocked, the page itself goes and comes back. A type with a link
// (forge 83b-1: a bank) is signed in the same way on a page its service makes,
// or, when its link has a code (forge 83b-3), with what its person pastes
// from the service: no page opens, and the code is sent once and not kept. A type that
// receives callbacks shows its hook (forge 26b-2): registered, the URL to
// paste into the service when the type registers nothing, or why not. Types
// the page connects in a way of its own are left out with exclude, and
// start is what a new connection begins with. A brief form (forge 83b-1)
// asks only what the person alone knows: for a new connection what start
// does not give, saved and signed in with one button; for one there is, only
// its sign-in. Where a provider has a page of the documentation on how it is
// set up (forge 099-102), a link reads it here, over the form.

import { useEffect, useMemo, useRef, useState, useSyncExternalStore } from 'react'
import { Alert, Box, Button, Chip, FormControl, InputLabel, Link, MenuItem, Select, Stack, TextField, Typography } from '@mui/material'
import { SignInGuide } from './SignInGuide.tsx'
import { openOutside } from '../../../components/markdown/links.ts'
import { live } from '../../../live/LiveConnection.ts'
import { useQuery } from '../../../live/useQuery.ts'
import type { ConnectionDescription, ConnectionTestResult, OAuthResult, TypeList } from '../../../services/Connectors.ts'
import type { Schema } from '../../../settings/schema.ts'
import { withSecondStep } from '../../../session/secondStep/needed.ts'
import { SecondStepHint } from '../../../session/secondStep/SecondStepHost.tsx'
import { SchemaField, type FieldContext } from '../../../tabs/settings/SchemaField.tsx'
import { getAt, setAt } from '../../../settings/schema.ts'
import type { RendererProps } from '../../points.ts'

const str = (v: unknown) => (v === undefined || v === null ? '' : String(v))

// Why a sign-in was refused, by connection: a page may draw another form as
// soon as the connection exists, and that one says it
let refusals: Record<string, string> = {}
const hearers = new Set<() => void>()
const heed = (fn: () => void) => {
  hearers.add(fn)
  return () => void hearers.delete(fn)
}
function refuse(connection: string, why: string) {
  if ((refusals[connection] ?? '') === why) return
  refusals = { ...refusals, [connection]: why }
  hearers.forEach((fn) => fn())
}

// splitSchema is the settings schema without its secret fields, and those
function splitSchema(raw: unknown): { plain: Schema; secrets: [string, Schema][] } {
  const s = (raw ?? { type: 'object', properties: {} }) as Schema
  const plain: Schema = { ...s, properties: {} }
  const secrets: [string, Schema][] = []
  for (const [k, p] of Object.entries(s.properties ?? {})) {
    if (p.type === 'secret') secrets.push([k, p])
    else plain.properties![k] = p
  }
  return { plain, secrets }
}

export function ConnectionForm(p: RendererProps) {
  // A connection this form made goes on being edited here (Test, then
  // Save again) until the connection prop names another
  const [made, setMade] = useState('')
  // A page that lets its connection go (forge 099-172) starts a new one
  const given = str(p.props.connection)
  const [had, setHad] = useState(given)
  if (had !== given) {
    setHad(given)
    if (!given) setMade('')
  }
  const id = given || made
  const contract = str(p.props.contract)
  const owner = str(p.props.owner) || 'me'
  const disabled = !!p.props.disabled
  const brief = !!p.props.brief
  const types = useQuery<TypeList>('connectors.types', contract ? { contract, direction: 'outbound' } : { direction: 'outbound' })
  const described = useQuery<ConnectionDescription>(id ? 'connections.describe' : undefined, { id })
  const existing = described.data?.connection ?? undefined

  // A type that signs in on a page of its service (forge 83b-1), else OAuth
  const link = described.data?.type?.type.link
  const sign = link ? { title: link.title, appPage: undefined } : described.data?.oauth

  const start = (p.props.start ?? {}) as { type?: string; name?: string; settings?: Record<string, unknown> }
  const [type, setType] = useState(start.type ?? '')
  const [name, setName] = useState<string | undefined>()
  const [settings, setSettings] = useState<Record<string, unknown> | undefined>()
  const [secrets, setSecrets] = useState<Record<string, string>>({})
  const [code, setCode] = useState('')
  const [errors, setErrors] = useState<Record<string, string>>({})
  const [message, setMessage] = useState<{ severity: 'success' | 'error' | 'info'; text: string }>()
  const [busy, setBusy] = useState(false)
  const refused = useSyncExternalStore(heed, () => refusals)[id]

  const exclude = Array.isArray(p.props.exclude) ? (p.props.exclude as unknown[]).map(str) : []
  const choices = (types.data?.types ?? []).filter((t) => !t.type.noConnection && !exclude.includes(t.type.id))
  const typeId = existing?.type ?? (type || (choices.length === 1 ? choices[0].type.id : ''))
  const info = choices.find((t) => t.type.id === typeId) ?? described.data?.type
  const wants = info?.type.link?.code
  // Whom one signs in with: the connection's choice, else the type's only one
  const provider = described.data?.oauth?.provider ?? info?.type.oauth?.provider
  const { plain, secrets: secretFields } = useMemo(() => splitSchema(info?.type.settings), [info?.type.settings])
  // What a brief form leaves out: what start gives
  const asked: Schema = brief && !existing
    ? { ...plain, properties: Object.fromEntries(Object.entries(plain.properties ?? {}).filter(([k]) => start.settings?.[k] === undefined)) }
    : plain
  const shownName = name ?? existing?.name ?? start.name ?? ''
  const shownSettings = settings ?? existing?.settings ?? (typeId === start.type ? start.settings : undefined) ?? {}

  const ctx: FieldContext = {
    sectionId: 'connection',
    rootSchema: plain,
    sectionScopes: ['user'],
    scope: 'user',
    readOnly: disabled,
    original: existing?.settings ?? {},
    draft: shownSettings,
    sources: {},
    resets: new Set(),
    toggleReset: () => undefined,
    errors,
    onChange: (path, value) => setSettings(setAt(shownSettings, path, value) as Record<string, unknown>),
  }

  // The settings a save sends: all of them on create, only what changed
  // on update (a merge; null removes)
  const changed = (): Record<string, unknown> => {
    if (!existing) return shownSettings
    const out: Record<string, unknown> = {}
    const keys = new Set([...Object.keys(existing.settings ?? {}), ...Object.keys(shownSettings)])
    for (const k of keys) {
      const a = JSON.stringify(getAt(existing.settings, k) ?? null)
      const b = JSON.stringify(getAt(shownSettings, k) ?? null)
      if (a !== b) out[k] = getAt(shownSettings, k) ?? null
    }
    return out
  }

  const fail = (err: unknown) => {
    const e = err as { message?: string; problems?: { path?: string; message: string }[] }
    const byPath: Record<string, string> = {}
    for (const pr of e.problems ?? []) {
      if (pr.path?.startsWith('settings.')) byPath[pr.path.slice('settings.'.length)] = pr.message
      if (pr.path?.startsWith('secrets.')) byPath['$' + pr.path.slice('secrets.'.length)] = pr.message
    }
    setErrors(byPath)
    setMessage({ severity: 'error', text: e.problems?.[0]?.message ?? e.message ?? 'Not saved' })
  }

  const save = async () => {
    let signInTo = ''
    setBusy(true)
    setMessage(undefined)
    setErrors({})
    try {
      const filled = Object.fromEntries(Object.entries(secrets).filter(([, v]) => v !== ''))
      if (existing) {
        if (shownName !== existing.name) await live.command('connection.rename', existing.id, { name: shownName })
        await withSecondStep(() => live.command('connection.update', existing.id, { settings: changed(), secrets: filled }, { secret: true }))
        p.emit('saved', { id: existing.id })
      } else {
        const ack = await withSecondStep(() => live.command('connection.create', '', { type: typeId, name: shownName, owner, settings: shownSettings, secrets: filled }, { secret: true }))
        if (ack.target) setMade(ack.target)
        if (brief && (info?.type.link || info?.type.oauth)) signInTo = ack.target ?? ''
        p.emit('saved', { id: ack.target })
      }
      setSecrets({})
      setSettings(undefined)
      setName(undefined)
      setMessage({ severity: 'success', text: 'Saved' })
    } catch (err) {
      fail(err)
    } finally {
      setBusy(false)
    }
    if (signInTo) await signIn(signInTo)
  }

  // The provider's window while it is open. One closed without an answer
  // (by its person, or by a page that let go of ours) must not hold the form
  const opened = useRef<Window | null>(null)
  const [waiting, setWaiting] = useState(false)
  useEffect(() => {
    if (!waiting) return
    const look = setInterval(() => {
      if (opened.current && !opened.current.closed) return
      // Its answer may be on its way
      setTimeout(() => {
        if (!opened.current) return
        opened.current = null
        setWaiting(false)
        setBusy(false)
        setMessage({ severity: 'info', text: 'The sign-in window is closed. If nobody is shown as signed in above, sign in again.' })
      }, 1000)
      clearInterval(look)
    }, 500)
    return () => clearInterval(look)
  }, [waiting])

  // The OAuth popup's answer. One that failed before its connection was
  // known names none: it is this form's when this form opened the window
  useEffect(() => {
    const heard = (e: MessageEvent) => {
      const r = e.data as OAuthResult
      if (e.origin !== window.location.origin || r?.type !== 'connector.oauth' || (r.connection ? r.connection !== existing?.id : !opened.current || e.source !== opened.current)) return
      opened.current = null
      setWaiting(false)
      setBusy(false)
      if (r.error) setMessage({ severity: 'error', text: r.message || r.error })
      else signedInAs(str(r.account))
      p.emit('signedIn', { id: r.connection || existing?.id, ok: !r.error, account: r.account, error: r.error })
    }
    window.addEventListener('message', heard)
    return () => window.removeEventListener('message', heard)
  }, [existing?.id, p])

  const signedInAs = (account: string) => setMessage({ severity: 'success', text: account ? `Signed in as ${account}` : 'Signed in' })

  // With the code its person brought from the service: no page opens
  const bring = async (connection: string) => {
    let account = ''
    await withSecondStep(() => live.call('connection.signIn', { id: connection, secrets: { code: code.trim() } }, (event, data) => {
      if (event === 'result') account = str((data as { account?: string }).account)
    }, undefined, undefined, true))
    setCode('')
    setBusy(false)
    signedInAs(account)
    p.emit('signedIn', { id: connection, ok: true, account })
  }

  const signIn = async (connection: string) => {
    setBusy(true)
    refuse(connection, '')
    setMessage({ severity: 'info', text: wants ? 'Connecting…' : 'Signing in…' })
    try {
      if (wants) return await bring(connection)
      await withSecondStep(async () => {
        // Opened in the click, so no popup blocker takes it for an ad
        const popup = window.open('', 'connector-oauth', 'popup,width=520,height=680')
        try {
          const back = window.location.pathname + window.location.search
          let url = ''
          await live.call('connection.signIn', { id: connection, return: back }, (event, data) => {
            if (event === 'result') url = (data as { url: string }).url
          })
          if (popup) {
            popup.location.href = url
            opened.current = popup
            setWaiting(true)
          } else window.location.assign(url)
        } catch (err) {
          popup?.close()
          throw err
        }
      })
    } catch (err) {
      setBusy(false)
      setMessage(undefined)
      const why = (err as Error).message
      refuse(connection, why.charAt(0).toUpperCase() + why.slice(1))
    }
  }

  const test = async () => {
    if (!existing) return
    setBusy(true)
    setMessage({ severity: 'info', text: 'Testing…' })
    try {
      await live.call('connection.test', { id: existing.id }, (event, data) => {
        if (event !== 'result') return
        const r = data as ConnectionTestResult
        setMessage(r.ok ? { severity: 'success', text: 'The connection works' } : { severity: 'error', text: `${r.error?.code}: ${r.error?.message}` })
        p.emit('tested', { ok: r.ok, error: r.error })
      })
    } catch (err) {
      setMessage({ severity: 'error', text: (err as Error).message })
    } finally {
      setBusy(false)
    }
  }

  const codeField = wants && (
    <TextField size="small" type="password" autoComplete="off" label={wants.title} disabled={disabled || busy} value={code} onChange={(e) => setCode(e.target.value)}
      helperText={<>{wants.note} {wants.page && <Link component="button" type="button" variant="caption" sx={{ verticalAlign: 'baseline' }} onClick={() => openOutside(wants.page ?? '')}>Open {link?.title ?? info?.type.link?.title}</Link>}</>} />
  )

  return (
    <Stack spacing={2} sx={{ maxWidth: 560 }}>
      {brief && (existing || start.type) ? null : existing ? (
        <Stack direction="row" spacing={1} sx={{ alignItems: 'center' }}>
          <Typography variant="body2" color="text.secondary">
            {info?.type.meta.title ?? existing.type}
          </Typography>
          <Chip size="small" label={existing.status} color={existing.status === 'ok' ? 'success' : existing.status === 'error' ? 'error' : 'default'} />
          {existing.lastError && (
            <Typography variant="caption" color="error">
              {existing.lastError}
            </Typography>
          )}
        </Stack>
      ) : (
        <FormControl size="small" fullWidth disabled={disabled}>
          <InputLabel id="connection-type">Connector type</InputLabel>
          <Select labelId="connection-type" label="Connector type" value={typeId} onChange={(e) => setType(e.target.value)}>
            {choices.map((t) => (
              <MenuItem key={t.type.id} value={t.type.id}>
                {t.type.meta.title}
                {!t.online && <Chip size="small" label="offline" sx={{ ml: 1 }} />}
              </MenuItem>
            ))}
          </Select>
        </FormControl>
      )}
      {existing && sign && codeField}
      {existing && sign && (
        <Stack direction="row" spacing={1} sx={{ alignItems: 'center' }}>
          <Button variant={existing.account && existing.status !== 'error' ? 'outlined' : 'contained'} disabled={disabled || busy || (!!wants && !code.trim())} onClick={() => void signIn(existing.id)}>
            {wants ? (existing.account ? 'Connect again' : 'Connect') : existing.account ? 'Sign in again' : link ? `Sign in to ${sign.title}` : `Sign in with ${sign.title}`}
          </Button>
          <Typography variant="body2" color="text.secondary">
            {existing.account ? `Signed in as ${existing.account}` : 'Not signed in yet'}
          </Typography>
          {existing.account && sign.appPage && (
            <Button size="small" onClick={() => openOutside(sign.appPage ?? '')}>
              Choose what {sign.title} shares
            </Button>
          )}
        </Stack>
      )}
      {existing && !disabled && sign && <SecondStepHint />}
      {existing && link?.note && !existing.account && <Alert severity="info">{link.note}</Alert>}
      {!brief && !existing && (info?.type.oauth || info?.type.link) && <Alert severity="info">Save it, then sign in.</Alert>}
      {existing?.hook?.manual && existing.hook.url && (
        <Alert severity="info">
          Paste this address into the service's webhook settings, for {existing.hook.events?.join(', ')}:{' '}
          <Typography component="span" variant="body2" sx={{ fontFamily: 'monospace', wordBreak: 'break-all' }}>{existing.hook.url}</Typography>
        </Alert>
      )}
      {existing?.hook?.registered && (
        <Typography variant="caption" color="text.secondary">
          The service sends {existing.hook.events?.join(', ')} to this connection's hook.
        </Typography>
      )}
      {existing?.hook?.error && <Alert severity="warning">The hook is not registered: {existing.hook.error}</Alert>}
      {info && !info.online && <Alert severity="warning">No adapter serves {info.type.meta.title} right now: it can be saved, not tested or used.</Alert>}
      {typeId && !(brief && existing && sign) && (
        <>
          {!(brief && start.name) && <TextField size="small" label="Name" required value={shownName} disabled={disabled} onChange={(e) => setName(e.target.value)} />}
          <SchemaField schema={asked} path="" value={shownSettings} ctx={ctx} />
          {brief && !existing && codeField}
          {secretFields.map(([k, s]) => {
            const set = existing?.secrets?.[k]?.set
            return (
              <TextField key={k} size="small" type="password" autoComplete="new-password" label={s.title ?? k} disabled={disabled}
                value={secrets[k] ?? ''} onChange={(e) => setSecrets({ ...secrets, [k]: e.target.value })}
                error={!!errors['$' + k]} helperText={errors['$' + k] ?? (set ? 'Set: leave empty to keep it' : s.description)} />
            )
          })}
          {!disabled && (secretFields.length > 0 || (brief && !!wants)) && !(existing && sign) && <SecondStepHint />}
          <Box>
            <Stack direction="row" spacing={1}>
              <Button variant="contained" disabled={disabled || busy || !shownName.trim() || (brief && !existing && !!wants && !code.trim())} onClick={() => void save()}>
                {str(p.props.saveLabel) || 'Save'}
              </Button>
              {!brief && (
                <Button disabled={disabled || busy || !existing} onClick={() => void test()}>
                  Test
                </Button>
              )}
            </Stack>
          </Box>
        </>
      )}
      {!disabled && provider && <SignInGuide provider={provider} />}
      {message ? <Alert severity={message.severity}>{message.text}</Alert> : refused && <Alert severity="error">{refused}</Alert>}
    </Stack>
  )
}
