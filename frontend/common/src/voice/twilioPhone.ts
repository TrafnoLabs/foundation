// Twilio's browser half (forge 63c-4): this window signs in at Twilio under
// the call's name and picks up by itself when the server rings it. It never
// calls anybody: its token does not allow it. Twilio's library is given to
// it, so `node --test` runs its tests without one.

import type { Joined, Joining } from './points.ts'
import type { Tones } from './tones.ts'

interface TwilioCall {
  accept(): void
  mute(on?: boolean): void
  on(event: 'error', heard: (err: unknown) => void): unknown
}

interface TwilioDevice {
  audio: { incoming(on?: boolean): boolean; disconnect(on?: boolean): boolean } | null
  register(): Promise<void>
  destroy(): void
  on(event: 'incoming', heard: (call: TwilioCall) => void): unknown
  on(event: 'error', heard: (err: unknown) => void): unknown
}

interface Options {
  getUserMedia: () => Promise<MediaStream>
  logLevel: 'error'
}

const gone = 'The sound of the call was lost. Check your connection, then call again.'
const patience = 15_000 // ms for Twilio to take the sign-in

export async function joinTwilio(how: Joining, open: (token: string, options: Options) => TwilioDevice, ring: () => Tones): Promise<Joined> {
  let call: TwilioCall | undefined
  let muted = false
  // Twilio stops the microphone it was given when a call ends; this one is
  // the line's, so it gets a copy
  const device = open(how.token, { getUserMedia: () => Promise.resolve(how.microphone.clone()), logLevel: 'error' })
  let late: ReturnType<typeof setTimeout> | undefined
  try {
    await new Promise<void>((resolve, reject) => {
      late = setTimeout(() => reject(new Error('Twilio did not answer')), patience)
      // Once joined this changes nothing: a sign-in that runs out does not
      // end the call, whose own errors are heard below
      device.on('error', reject)
      device.on('incoming', (c) => {
        if (call) return // one call a window
        call = c
        c.on('error', () => how.lost(gone))
        c.accept()
        c.mute(muted)
      })
      device.register().then(resolve, reject)
    })
  } catch (err) {
    device.destroy()
    throw err
  } finally {
    clearTimeout(late)
  }
  // Its own ringing and hanging up are not played: the person is calling out
  device.audio?.incoming(false)
  device.audio?.disconnect(false)
  const tones = ring()
  return {
    mute(on) {
      muted = on
      call?.mute(on)
    },
    heard: tones.heard, // the line is silent while the number rings
    leave() {
      tones.leave()
      device.destroy()
    },
  }
}
