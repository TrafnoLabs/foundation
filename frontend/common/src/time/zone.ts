// The viewer's time zone (forge 26l-1): the browser's until a profile
// gives one (26l-2 calls setViewerZone), read by every stamp and day
// divider through useViewerZone, so they all change together.

import { useSyncExternalStore } from 'react'
import { minuteNow, subscribeMinute } from './minute.ts'

const browserZone = (() => {
  try {
    return Intl.DateTimeFormat().resolvedOptions().timeZone || 'UTC'
  } catch {
    return 'UTC'
  }
})()

let zone = browserZone
const listeners = new Set<() => void>()

// browserTimeZone is this computer's zone
export function browserTimeZone(): string {
  return browserZone
}

// viewerZone is the zone times are shown in
export function viewerZone(): string {
  return zone
}

// setViewerZone shows times in another zone; empty goes back to the
// browser's
export function setViewerZone(next: string | undefined) {
  const z = next || browserZone
  if (z === zone) return
  zone = z
  listeners.forEach((l) => l())
}

function subscribe(l: () => void) {
  listeners.add(l)
  return () => listeners.delete(l)
}

export function useViewerZone(): string {
  return useSyncExternalStore(subscribe, viewerZone)
}

// useMinute is the time, moving once a minute
export function useMinute(): number {
  return useSyncExternalStore(subscribeMinute, minuteNow)
}
