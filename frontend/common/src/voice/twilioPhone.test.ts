import assert from 'node:assert/strict'
import { test } from 'node:test'
import { joinTwilio } from './twilioPhone.ts'

type Heard = (v: unknown) => void

function setup(refuse?: Error) {
  const log: string[] = []
  const device: Record<string, Heard> = {}
  const call: Record<string, Heard> = {}
  const microphone = { clone: () => 'a copy' } as unknown as MediaStream
  const join = () =>
    joinTwilio(
      { client: 'u1-ab', token: 'tok', microphone, lost: (r) => log.push(`lost ${r}`) },
      (token, options) => {
        void options.getUserMedia().then((s) => log.push(`open ${token} with ${String(s)}`))
        return {
          audio: { incoming: (on) => log.push(`incoming ${on}`) > 0, disconnect: (on) => log.push(`disconnect ${on}`) > 0, setInputDevice: (id) => (id === 'bad' ? Promise.reject(new Error('no')) : Promise.resolve(void log.push(`input ${id}`))), speakerDevices: { set: (id) => (log.push(`speaker ${id}`), Promise.reject(new Error('not connected'))) } },
          register: () => (refuse ? Promise.reject(refuse) : Promise.resolve()),
          destroy: () => log.push('destroy'),
          on: (event: string, heard: Heard) => (device[event] = heard),
        }
      },
      () => ({ heard: (s) => log.push(`tone ${s}`), leave: () => log.push('quiet') }),
    )
  const rings = () => device.incoming({ accept: () => log.push('accept'), mute: (on: boolean) => log.push(`mute ${on}`), on: (e: string, h: Heard) => (call[e] = h) })
  return { log, join, rings, device, call }
}

test('a window signs in, picks up once by itself, and keeps its mute', async () => {
  const { log, join, rings } = setup()
  const joined = await join()
  joined.mute(true) // before Twilio rings it
  joined.heard?.('ringing')
  rings()
  rings() // a second call is not taken
  joined.mute(false)
  joined.leave()
  assert.deepEqual(log, ['open tok with a copy', 'incoming false', 'disconnect false', 'tone ringing', 'accept', 'mute true', 'mute false', 'quiet', 'destroy'])
})

test('a refused sign-in is an error, and leaves nothing open', async () => {
  const { log, join } = setup(new Error('no'))
  await assert.rejects(join())
  assert.equal(log.at(-1), 'destroy')
})

test('the sound is lost by the call’s own error, not by a sign-in that ran out', async () => {
  const { log, join, rings, device, call } = setup()
  await join()
  rings()
  device.error(new Error('token expired'))
  assert.ok(!log.some((l) => l.startsWith('lost')))
  call.error(new Error('gone'))
  assert.ok(log.at(-1)?.startsWith('lost The sound'))
})

test('another microphone and speaker during a call', async () => {
  const { log, join } = setup()
  const joined = await join()
  const mic = (id: string) => ({ clone: () => id, getAudioTracks: () => [{ getSettings: () => ({ deviceId: id }) }] }) as unknown as MediaStream
  await joined.microphone?.(mic('usb'))
  await assert.rejects(joined.microphone?.(mic('bad')) ?? Promise.resolve())
  joined.speaker?.('s1')
  joined.speaker?.(undefined)
  assert.deepEqual(log.slice(3), ['input usb', 'speaker s1', 'speaker default'])
})
