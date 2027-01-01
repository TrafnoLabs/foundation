import assert from 'node:assert/strict'
import { test } from 'node:test'
import { clock, Line, noMicrophone, type Told } from './line.ts'
import type { CallState, Joined, Joining } from './points.ts'

function setup(opts: { mic?: unknown; carrier?: boolean } = {}) {
  const log: string[] = []
  let how: Joining | undefined
  const stream = { getTracks: () => [{ stop: () => log.push('mic off') }] } as unknown as MediaStream
  const line = new Line({
    microphone: () => (opts.mic ? Promise.reject(opts.mic) : Promise.resolve(stream)),
    join: (provider, h): Promise<Joined> => {
      how = h
      if (opts.carrier === false) return Promise.reject(new Error('no'))
      log.push(`join ${provider} ${h.client} ${h.token}`)
      return Promise.resolve({ mute: (on: boolean) => log.push(`mute ${on}`), heard: (s: CallState) => log.push(`heard ${s}`), leave: () => log.push('leave') })
    },
    guard: (on) => log.push(`guard ${on}`),
  })
  const told: Told = { take: () => log.push('take'), ready: () => log.push('ready'), refused: (r) => log.push(`refused ${r}`) }
  return { line, log, told, lost: (r: string) => how?.lost(r) }
}

test('a window asks for the microphone, joins, mutes and lets go when the call ends', async () => {
  const { line, log, told } = setup()
  await line.ask('c1', told)
  await line.ask('c1', told) // a page drawn anew asks again: once a call
  await line.join('c1', 'voicetest.phone', 'u1-ab', 'tok', told)
  await line.join('c1', 'voicetest.phone', 'u1-ab', 'tok', told)
  assert.equal(line.getState().status, 'on')
  line.hear('c1', 'answered')
  line.hear('c1', 'answered')
  line.mute(true)
  assert.equal(line.getState().muted, true)
  line.hear('other', 'ended') // another call's end is not this one's
  assert.equal(line.getState().status, 'on')
  line.hear('c1', 'ended')
  assert.deepEqual(line.getState(), { status: 'idle', muted: false })
  assert.deepEqual(log, ['take', 'join voicetest.phone u1-ab tok', 'mute false', 'guard true', 'heard ', 'ready', 'heard answered', 'mute true', 'leave', 'mic off', 'guard false'])
})

test('without a microphone the call is refused, never placed', async () => {
  const { line, log, told } = setup({ mic: { name: 'NotAllowedError' } })
  await line.ask('c1', told)
  assert.equal(log.length, 1)
  assert.match(log[0], /^refused This browser may not use the microphone/)
  assert.equal(line.getState().status, 'lost')
  assert.match(noMicrophone({ name: 'NotFoundError' }), /no microphone/)
})

test('a carrier that cannot be reached refuses and lets go of the microphone', async () => {
  const { line, log, told } = setup({ carrier: false })
  await line.ask('c1', told)
  await line.join('c1', 'x', 'u', 't', told)
  assert.ok(log.includes('mic off'))
  assert.match(log.at(-1) ?? '', /^refused This browser could not reach/)
})

test('a call that ended while the microphone was asked for is not taken', async () => {
  const { line, log, told } = setup()
  const asking = line.ask('c1', told)
  line.leave()
  await asking
  assert.deepEqual(log, ['guard false', 'mic off'])
})

test('sound lost on the way is told', async () => {
  const { line, told, lost } = setup()
  await line.ask('c1', told)
  await line.join('c1', 'x', 'u', 't', told)
  lost('gone')
  assert.equal(line.getState().why, 'gone')
})

test('the clock', () => {
  const at = Date.parse('2026-12-31T10:00:00Z')
  assert.equal(clock('2026-12-31T10:00:00Z', at + 247_000), '4:07')
  assert.equal(clock('2026-12-31T10:00:00Z', at + 3_847_000), '1:04:07')
  assert.equal(clock('2026-12-31T10:00:00Z', at - 5000), '0:00')
  assert.equal(clock(undefined, at), '')
})

test('a line whose page goes rings no more, and soon lets go of the microphone', async (t) => {
  t.mock.timers.enable({ apis: ['setTimeout'] })
  const { line, log, told } = setup()
  let gone = line.shown()
  await line.ask('c1', told)
  await line.join('c1', 'x', 'u', 't', told)
  line.hear('c1', 'ringing')
  log.length = 0
  gone()
  gone = line.shown() // drawn anew
  line.hear('c1', 'ringing')
  t.mock.timers.tick(20_000)
  assert.deepEqual(log, ['heard ended', 'heard ringing'])
  gone()
  assert.equal(log.at(-1), 'heard ended')
  t.mock.timers.tick(20_000)
  assert.deepEqual(log.slice(3), ['leave', 'mic off', 'guard false'])
  assert.equal(line.getState().status, 'idle')
})

test('another microphone is used while the call goes on, and the old one is let go of', async () => {
  const log: string[] = []
  const mic = (n: number) => ({ getTracks: () => [{ stop: () => log.push(`off ${n}`) }], n }) as unknown as MediaStream
  let opened = 0
  let broken = false
  const line = new Line({
    microphone: () => (broken ? Promise.reject(new Error('gone')) : Promise.resolve(mic(++opened))),
    join: () =>
      Promise.resolve({
        mute: (on: boolean) => log.push(`mute ${on}`),
        microphone: (s: MediaStream) => Promise.resolve(void log.push(`use ${(s as unknown as { n: number }).n}`)),
        speaker: (id: string | undefined) => log.push(`speaker ${id}`),
        leave: () => log.push('leave'),
      }),
    guard: () => {},
  })
  const told: Told = { take: () => {}, ready: () => {}, refused: () => {} }
  await line.changeMicrophone() // no call: nothing is opened
  assert.equal(opened, 0)
  await line.ask('c1', told)
  const joining = line.join('c1', 'x', 'u', 't', told)
  await line.changeMicrophone() // while it joins: as soon as it has
  await joining
  await new Promise((r) => setTimeout(r))
  line.mute(true)
  await line.changeMicrophone()
  line.changeSpeaker('s1')
  broken = true
  await line.changeMicrophone() // keeps the one it has
  line.leave()
  assert.deepEqual(log, ['mute false', 'use 2', 'mute false', 'off 1', 'mute true', 'use 3', 'mute true', 'off 2', 'speaker s1', 'leave', 'off 3'])
})
