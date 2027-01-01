// Phone calls in the browser (forge 63c-3): the voice.line primitive and
// the Telephony test server's half; Twilio's (63c-4); voice.ring (63c-6b); voice.devices (099-174). A carrier adds its own to voice.phone.

import { lazy } from 'react'
import { renderers } from '../ui/points.ts'
import { extensions } from '../workbench/extensions/index.ts'
import { phones } from './points.ts'

const source = 'voice'

extensions.contribute(renderers, { id: 'voice.line', source, component: lazy(() => import('./VoiceLine.tsx')) })
extensions.contribute(renderers, { id: 'voice.ring', source, component: lazy(() => import('./VoiceRing.tsx')) })
extensions.contribute(renderers, { id: 'voice.devices', source, component: lazy(() => import('./VoiceDevices.tsx')) })
extensions.contribute(phones, { id: 'voicetest.phone', source, join: async () => (await import('./testPhone.ts')).joinTest() })
extensions.contribute(phones, {
  id: 'voice.twilio',
  source,
  join: async (how) => {
    const [{ joinTwilio }, { Device }, { tones }] = await Promise.all([import('./twilioPhone.ts'), import('@twilio/voice-sdk'), import('./tones.ts')])
    return joinTwilio(how, (token, options) => new Device(token, options), () => tones(false))
  },
})
