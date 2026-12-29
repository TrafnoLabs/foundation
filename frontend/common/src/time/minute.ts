// One minute ticker for every stamp that reads the clock (relative times,
// Today turning into Yesterday), so a long list keeps one timer. Kept free
// of React for `yarn test`; useMinute (zone.ts) reads it.

const minute = 60_000

let now = Date.now()
const ticks = new Set<() => void>()
let timer: ReturnType<typeof setInterval> | undefined

export function subscribeMinute(l: () => void) {
  ticks.add(l)
  if (!timer) {
    timer = setInterval(() => {
      now = Date.now()
      ticks.forEach((t) => t())
    }, minute)
  }
  return () => {
    ticks.delete(l)
    if (ticks.size === 0 && timer) {
      clearInterval(timer)
      timer = undefined
    }
  }
}

// minuteNow is the time, moving once a minute. The timer stops while nothing
// shows a time, and is late in a computer that slept, so a time kept for a
// minute or more is taken again: a new stamp otherwise said that something
// just made was hours ahead (forge 099-110).
export function minuteNow(): number {
  const real = Date.now()
  if (Math.abs(real - now) >= minute) now = real
  return now
}
