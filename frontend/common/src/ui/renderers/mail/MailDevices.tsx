// mail.devices (forge 23h-4): the phones and mail programs that read a
// mailbox on Axiom's servers. A device's password comes straight from the
// server to this dialog and is gone when it closes: it is never in the
// page's state, a graph's trace or DevTools' frames.

import { useState } from 'react'
import { Alert, Button, Dialog, DialogActions, DialogContent, DialogTitle, IconButton, Stack, Table, TableBody, TableCell, TableRow, TextField, Tooltip, Typography } from '@mui/material'
import type { RendererProps } from '../../points.ts'
import { live } from '../../../live/LiveConnection.ts'
import { log } from '../../../logging/index.ts'
import { TimeStamp } from '../../../time/TimeStamp.tsx'
import { NamedIcon } from '../mui/icons.tsx'
import { withSecondStep } from '../../../session/secondStep/needed.ts'
import { SecondStepHint } from '../../../session/secondStep/SecondStepHost.tsx'

const deviceLog = log.In('mail').Tags('devices')

interface Device {
  id: string
  name: string
  createdAt?: string
  usedAt?: string
}

interface Made {
  password: string
  name: string
}

const said = (err: unknown) => (err instanceof Error && err.message ? err.message : 'That did not work. Try again.')

export function MailDevices(p: RendererProps) {
  const address = typeof p.props.address === 'string' ? p.props.address : ''
  const host = typeof p.props.host === 'string' ? p.props.host : ''
  const devices = Array.isArray(p.props.passwords) ? (p.props.passwords as Device[]) : []
  const may = p.props.may === true
  const [adding, setAdding] = useState(false)
  const [removing, setRemoving] = useState<Device>()
  if (!address || (devices.length === 0 && !(may && host))) return null
  return (
    <Stack spacing={0.5} sx={{ alignItems: 'flex-start' }}>
      {devices.map((d) => (
        <Stack key={d.id} direction="row" spacing={1} sx={{ alignItems: 'center' }}>
          <NamedIcon name="phone_iphone" color="action" fontSize="small" />
          <Typography variant="body2">{d.name}</Typography>
          {d.usedAt ? <TimeStamp value={d.usedAt} prefix="last signed in " /> : <Typography variant="caption" color="text.secondary">not signed in yet</Typography>}
          <Tooltip title="Remove this device">
            <IconButton size="small" aria-label={`Remove ${d.name}`} onClick={() => setRemoving(d)}>
              <NamedIcon name="delete" fontSize="small" />
            </IconButton>
          </Tooltip>
        </Stack>
      ))}
      {may && host && (
        <Button size="small" startIcon={<NamedIcon name="add" />} onClick={() => setAdding(true)}>
          Add a phone or mail program…
        </Button>
      )}
      {adding && <AddDevice address={address} host={host} onClose={() => setAdding(false)} />}
      {removing && <RemoveDevice address={address} device={removing} onClose={() => setRemoving(undefined)} />}
    </Stack>
  )
}

function AddDevice({ address, host, onClose }: { address: string; host: string; onClose: () => void }) {
  const [name, setName] = useState('')
  const [made, setMade] = useState<Made>()
  const [error, setError] = useState('')
  const [busy, setBusy] = useState(false)
  const [copied, setCopied] = useState(false)
  const make = async () => {
    setBusy(true)
    setError('')
    try {
      await withSecondStep(() => live.call('mailbox.addPassword', { address, name: name.trim() }, (event, data) => {
        if (event === 'result') setMade(data as Made)
      }, undefined, undefined, true))
    } catch (err) {
      deviceLog.fromError(err).debug('no device password made')
      setError(said(err))
    } finally {
      setBusy(false)
    }
  }
  const settings: [string, string][] = [
    ['User name', address],
    ['Incoming mail (IMAP)', `${host}, port 993, SSL/TLS`],
    ['Outgoing mail (SMTP)', `${host}, port 465, SSL/TLS`],
    ['', `or port 587, STARTTLS. The same user name and password for both.`],
  ]
  // Closed only by its button once there is a password, which is shown once
  return (
    <Dialog open onClose={made ? undefined : onClose} fullWidth maxWidth="sm">
      <DialogTitle>{made ? `Set up ${made.name}` : `Read ${address} on a phone or in a mail program`}</DialogTitle>
      <DialogContent>
        {made ? (
          <Stack spacing={2}>
            <Alert severity="warning">This password is shown only now. Type or paste it into the device before you close this.</Alert>
            <Stack direction="row" spacing={1} sx={{ alignItems: 'center', flexWrap: 'wrap' }}>
              <Typography variant="h6" component="code" sx={{ fontFamily: 'monospace', overflowWrap: 'anywhere' }} data-device-password>
                {made.password}
              </Typography>
              <Button size="small" onClick={() => void navigator.clipboard?.writeText(made.password).then(() => setCopied(true), () => setCopied(false))}>
                {copied ? 'Copied' : 'Copy'}
              </Button>
            </Stack>
            <Table size="small">
              <TableBody>
                {settings.map(([k, v]) => (
                  <TableRow key={v}>
                    <TableCell sx={{ color: 'text.secondary', whiteSpace: 'nowrap' }}>{k}</TableCell>
                    <TableCell sx={{ overflowWrap: 'anywhere' }}>{v}</TableCell>
                  </TableRow>
                ))}
              </TableBody>
            </Table>
          </Stack>
        ) : (
          <Stack component="form" id="mail-device" spacing={2} onSubmit={(e) => { e.preventDefault(); void make() }}>
            <Typography variant="body2" color="text.secondary">
              Each device gets a password of its own, so that you can remove one without touching the others.
            </Typography>
            <TextField autoFocus label="Device" placeholder="My iPhone" value={name} onChange={(e) => setName(e.target.value)} slotProps={{ htmlInput: { maxLength: 60 } }} />
            <SecondStepHint />
            {error && <Alert severity="error">{error}</Alert>}
          </Stack>
        )}
      </DialogContent>
      <DialogActions>
        {made ? (
          <Button variant="contained" onClick={onClose}>Done</Button>
        ) : (
          <>
            <Button onClick={onClose}>Cancel</Button>
            <Button type="submit" form="mail-device" variant="contained" disabled={busy || !name.trim()}>Make a password</Button>
          </>
        )}
      </DialogActions>
    </Dialog>
  )
}

function RemoveDevice({ address, device, onClose }: { address: string; device: Device; onClose: () => void }) {
  const [error, setError] = useState('')
  const [busy, setBusy] = useState(false)
  const remove = async () => {
    setBusy(true)
    try {
      await live.call('mailbox.removePassword', { address, id: device.id }, () => {})
      onClose()
    } catch (err) {
      deviceLog.fromError(err).debug('device password not removed')
      setError(said(err))
      setBusy(false)
    }
  }
  return (
    <Dialog open onClose={onClose}>
      <DialogTitle>Remove {device.name}?</DialogTitle>
      <DialogContent>
        <Typography variant="body2">It is signed out within moments, and its password opens nothing any more. The mail stays.</Typography>
        {error && <Alert severity="error" sx={{ mt: 2 }}>{error}</Alert>}
      </DialogContent>
      <DialogActions>
        <Button onClick={onClose}>Cancel</Button>
        <Button variant="contained" color="error" disabled={busy} onClick={() => void remove()}>Remove</Button>
      </DialogActions>
    </Dialog>
  )
}
