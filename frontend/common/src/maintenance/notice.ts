// What a maintenance notice says, and when (forge 23d-7b): pure, so that
// the wording and the times are tested without a browser.

export interface Notice {
  id: string
  reason: 'backup' | 'deploy' | 'upgrade'
  startsAt: string
  expectedSeconds: number
  message?: string
}

// maintenance.notice's result: the server's time, and the notice if any
export interface NoticeResult {
  now: string
  notice: Notice | null
}

// How long after its expected end a silent server is still put down to the
// maintenance, as the server's own Grace
const graceMs = 5 * 60_000

// soon: before the pause; final: its last minute, shown again when closed;
// started: the time has come; away: the server is silent because of it
export type Phase = 'none' | 'soon' | 'final' | 'started' | 'away'

// phaseOf is where a notice stands at now (server time, in ms), given that
// the server is silent or not
export function phaseOf(notice: Notice | null | undefined, now: number, silent: boolean): Phase {
  if (!notice) return 'none'
  const start = Date.parse(notice.startsAt)
  if (Number.isNaN(start) || now > start + notice.expectedSeconds * 1000 + graceMs) return 'none'
  if (now < start) return start - now <= 60_000 ? 'final' : 'soon'
  return silent ? 'away' : 'started'
}

// lasting is how long the pause takes, in words
export function lasting(notice: Notice): string {
  return notice.expectedSeconds < 60 ? 'for a few seconds' : 'for a few minutes'
}

// textOf is the banner's sentence; clock is the start in the viewer's zone.
// When comes before how long: "for a few minutes in 40 seconds" was read as
// "in a few minutes" (forge 099-158).
export function textOf(notice: Notice, phase: Phase, now: number, clock: string): string {
  const saved = notice.message ? ` ${notice.message}` : ''
  if (phase === 'started') return `Axiom is going down for maintenance ${lasting(notice)}.${saved}`
  if (phase === 'final') {
    const left = Math.max(1, Math.ceil((Date.parse(notice.startsAt) - now) / 1000))
    return `Axiom goes down for maintenance in ${left} second${left === 1 ? '' : 's'}, ${lasting(notice)}.${saved}`
  }
  return `Axiom goes down for maintenance at ${clock}, ${lasting(notice)}.${saved}`
}

// clockOf is a time of day in a zone, such as 12:17 PM
export function clockOf(at: string, zone: string, locale?: string): string {
  return new Intl.DateTimeFormat(locale, { hour: 'numeric', minute: '2-digit', timeZone: zone }).format(new Date(at))
}
