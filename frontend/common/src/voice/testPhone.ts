// The Telephony test server's browser half (forge 63c-3): it reaches
// nobody. Its tones let a tester hear where the call stands.

import type { Joined } from './points.ts'
import { tones } from './tones.ts'

export function joinTest(): Joined {
  return { mute: () => {}, ...tones(true) }
}
