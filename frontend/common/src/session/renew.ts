// What a renewed session needs (documentation/MultiTenant.md › The browser's
// session). Renewing answers only when the session ends, not whose it is. So
// while the browser does not know the person yet, as when a request made while
// the page opens is the first to find the sign-in expired, the whole session
// is read instead; a session known without its person was drawn as
// single-user mode, which is only what the server says it is.

import type { SessionState } from './session.ts'

// Whether there is a session afterwards
export async function renew(now: SessionState, load: () => Promise<SessionState>, rotate: () => Promise<boolean>): Promise<boolean> {
  if (now.status === 'singleUser') return false
  if (!now.account) return (await load()).status === 'signedIn'
  return rotate()
}
