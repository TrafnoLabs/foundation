// What a window plays of a call by itself (forge 63c-3): a quiet ringing
// tone while the number rings, and two short notes when it is answered.

import type { CallState } from './points.ts'
import { speakerOf } from './thisDevices.ts'

export interface Tones {
  heard(state: CallState): void
  leave(): void
}

const loud = 0.03

export function tones(notes: boolean): Tones {
  const audio = new AudioContext()
  const out = speakerOf(audio)
  let ringing: ReturnType<typeof setInterval> | undefined
  const note = (hz: number[], after: number, seconds: number) => {
    const at = audio.currentTime + after
    const gain = audio.createGain()
    gain.gain.setValueAtTime(loud, at)
    gain.gain.setValueAtTime(0, at + seconds)
    gain.connect(out)
    for (const f of hz) {
      const o = audio.createOscillator()
      o.frequency.value = f
      o.connect(gain)
      o.start(at)
      o.stop(at + seconds)
    }
  }
  const quiet = () => {
    clearInterval(ringing)
    ringing = undefined
  }
  const ring = () => note([440, 480], 0, 1.5)
  return {
    heard(state: CallState) {
      if (state === 'ringing' && !ringing) {
        ring()
        ringing = setInterval(ring, 4500)
      }
      if (state === 'answered' || state === 'ended') {
        quiet()
        if (notes && state === 'answered') {
          note([660], 0, 0.12)
          note([880], 0.15, 0.12)
        }
      }
    },
    leave() {
      quiet()
      void audio.close()
    },
  }
}
