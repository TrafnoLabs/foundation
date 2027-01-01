// This browser's microphone and speaker (forge 099-174): Devices with the
// browser's own storage, and sound played on the speaker chosen.

import { Devices } from './devices.ts'

export const devices = new Devices(() => window.localStorage)
window.addEventListener('storage', (e) => devices.heard(e.key))

// Not every browser lets a page choose where its sound goes
export const canChooseSpeaker = 'setSinkId' in HTMLMediaElement.prototype

// Where a page's own sounds go to be heard on the speaker chosen. It is
// silent once the context is closed.
export function speakerOf(audio: AudioContext): AudioNode {
  const chosen = devices.get().speaker
  if (!chosen || !canChooseSpeaker) return audio.destination
  const out = audio.createMediaStreamDestination()
  const el = new Audio()
  el.srcObject = out.stream
  el.setSinkId(chosen.id)
    .catch(() => {}) // not connected now: the computer's own
    .then(() => el.play())
    .catch(() => {})
  return out
}
