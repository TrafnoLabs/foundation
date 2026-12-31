// The ringing of a call that comes in (forge 63c-6b): two short warbles and a
// rest, until it is answered, left alone or over. One window of the browser
// rings, however many are open.

const lock = 'voice.ring'

// ring rings until the function it gives is called.
export function ring(): () => void {
  let audio: AudioContext | undefined
  let again: ReturnType<typeof setInterval> | undefined
  let release: (() => void) | undefined
  let over = false

  const once = (ctx: AudioContext) => {
    for (const [after, hz] of [
      [0, 880],
      [0.12, 698],
      [0.24, 880],
      [0.36, 698],
      [0.9, 880],
      [1.02, 698],
      [1.14, 880],
      [1.26, 698],
    ] as const) {
      const at = ctx.currentTime + after
      const gain = ctx.createGain()
      gain.gain.setValueAtTime(0, at)
      gain.gain.linearRampToValueAtTime(0.06, at + 0.01)
      gain.gain.setValueAtTime(0.06, at + 0.1)
      gain.gain.linearRampToValueAtTime(0, at + 0.12)
      const o = ctx.createOscillator()
      o.frequency.value = hz
      o.connect(gain).connect(ctx.destination)
      o.start(at)
      o.stop(at + 0.12)
    }
  }
  const start = () => {
    if (over) return
    const ctx = (audio = new AudioContext())
    once(ctx)
    again = setInterval(() => once(ctx), 3500)
  }
  // Held for as long as this window rings; the next window's turn comes when
  // this one is closed
  if ('locks' in navigator)
    void navigator.locks.request(lock, () => {
      if (over) return
      start()
      return new Promise<void>((done) => (release = done))
    })
  else start()

  return () => {
    over = true
    clearInterval(again)
    void audio?.close()
    release?.()
  }
}
