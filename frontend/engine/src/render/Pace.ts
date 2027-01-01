// Keeps a game moving on a slow machine (forge 395a): when frames come late
// the picture is drawn with fewer pixels and stretched, and with more again
// once there has been time to spare for a while. A machine that could not
// keep up with more is asked again later and later.

const LATE = 23 // ms a frame: under 43 a second
const EASY = 17.8 // ms: as good as 60 a second
const EVERY = 0.8 // seconds between looks

export class Pace {
  share = 1 // of the full resolution, each way
  private readonly least: number
  private sum = 0
  private times: number[] = []
  private easy = 0
  private wait = 5 // seconds of ease before more is tried
  private raised = false

  constructor(least = 0.5) {
    this.least = least
  }

  // Takes a frame's time; true when the share is another now
  frame(ms: number): boolean {
    // a tab that was away says nothing
    if (ms > 2000) return false
    this.sum += ms
    this.times.push(ms)
    if (this.sum < EVERY * 1000 || this.times.length < 3) return false
    // the middle one, for one long frame is a pause while something was made
    const usual = this.times.sort((a, b) => a - b)[this.times.length >> 1]
    this.sum = 0
    this.times = []
    const was = this.share
    if (usual > LATE) {
      if (this.raised) this.wait = Math.min(120, this.wait * 3)
      this.raised = false
      this.easy = 0
      this.share = Math.max(this.least, this.share * Math.max(0.7, Math.sqrt(EASY / usual)))
    } else if (usual < EASY && this.share < 1) {
      this.easy += EVERY
      if (this.easy >= this.wait) {
        this.easy = 0
        this.raised = true
        this.share = Math.min(1, this.share * 1.15)
      }
    } else this.easy = 0
    return this.share !== was
  }
}
