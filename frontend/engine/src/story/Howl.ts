// A howl in the distance, made with Web Audio
// like the whistle: a low tone rising and falling, through a little noise
let ctx: AudioContext | null = null

export function howl(volume = 0.1): void {
  try {
    ctx ??= new AudioContext()
    if (ctx.state === 'suspended') void ctx.resume()
    const t0 = ctx.currentTime + 0.05
    const osc = ctx.createOscillator()
    const gain = ctx.createGain()
    osc.type = 'sawtooth'
    osc.frequency.setValueAtTime(220, t0)
    osc.frequency.linearRampToValueAtTime(410, t0 + 0.9)
    osc.frequency.linearRampToValueAtTime(380, t0 + 1.8)
    osc.frequency.linearRampToValueAtTime(190, t0 + 2.6)
    const filter = ctx.createBiquadFilter()
    filter.type = 'lowpass'
    filter.frequency.value = 900
    gain.gain.setValueAtTime(0, t0)
    gain.gain.linearRampToValueAtTime(volume, t0 + 0.4)
    gain.gain.setValueAtTime(volume, t0 + 1.9)
    gain.gain.linearRampToValueAtTime(0, t0 + 2.7)
    osc.connect(filter).connect(gain).connect(ctx.destination)
    osc.start(t0)
    osc.stop(t0 + 2.8)
  } catch {
    // no audio here
  }
}

