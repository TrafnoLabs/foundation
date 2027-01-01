// This browser window's line (forge 63c-3): Line with the browser's own
// microphone and the contributed carriers.

import { log } from '../logging/index.ts'
import { extensions } from '../workbench/extensions/index.ts'
import { openMicrophone } from './devices.ts'
import { Line } from './line.ts'
import { phones } from './points.ts'
import { devices } from './thisDevices.ts'

const lineLog = log.In('voice').Tags('line')

const ask = (e: BeforeUnloadEvent) => e.preventDefault()

let learning = false // new ids of the same devices, not another choice

export const line = new Line({
  microphone: async () => {
    const stream = await openMicrophone(navigator.mediaDevices, devices.get().microphone)
    learning = true
    devices.learn(await navigator.mediaDevices.enumerateDevices().catch(() => []))
    learning = false
    return stream
  },
  join: async (provider, how) => {
    const phone = extensions.get(phones).find((p) => p.id === provider)
    try {
      if (!phone) throw lineLog.With('provider', provider).Errorf('no way to join a call of %s', provider)
      return await phone.join({ ...how, speaker: devices.get().speaker?.id })
    } catch (err) {
      lineLog.With('provider', provider).fromError(err).warn('cannot join the call')
      throw err
    }
  },
  guard: (on) => (on ? window.addEventListener('beforeunload', ask) : window.removeEventListener('beforeunload', ask)),
})

// Another microphone or speaker chosen during a call is used at once
let before = devices.get()
devices.subscribe(() => {
  const now = devices.get()
  if (!learning && now.microphone?.id !== before.microphone?.id) void line.changeMicrophone()
  if (now.speaker?.id !== before.speaker?.id) line.changeSpeaker(now.speaker?.id)
  before = now
})
