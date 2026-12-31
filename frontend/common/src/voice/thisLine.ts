// This browser window's line (forge 63c-3): Line with the browser's own
// microphone and the contributed carriers.

import { log } from '../logging/index.ts'
import { extensions } from '../workbench/extensions/index.ts'
import { Line } from './line.ts'
import { phones } from './points.ts'

const lineLog = log.In('voice').Tags('line')

const ask = (e: BeforeUnloadEvent) => e.preventDefault()

export const line = new Line({
  microphone: async () => {
    // A page not served over HTTPS has no microphone at all
    if (!navigator.mediaDevices) throw Object.assign(new Error('no media devices'), { name: 'NotAllowedError' })
    return navigator.mediaDevices.getUserMedia({ audio: { echoCancellation: true, noiseSuppression: true, autoGainControl: true } })
  },
  join: async (provider, how) => {
    const phone = extensions.get(phones).find((p) => p.id === provider)
    try {
      if (!phone) throw lineLog.With('provider', provider).Errorf('no way to join a call of %s', provider)
      return await phone.join(how)
    } catch (err) {
      lineLog.With('provider', provider).fromError(err).warn('cannot join the call')
      throw err
    }
  },
  guard: (on) => (on ? window.addEventListener('beforeunload', ask) : window.removeEventListener('beforeunload', ask)),
})
