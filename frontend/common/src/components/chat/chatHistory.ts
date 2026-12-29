// What the chat history and the chat's scroll work out from a list of
// conversations (forge 15m), kept free of React for `yarn test`

import type { Conversation } from '../../services/Conversation.ts'
import { dayKey } from '../../time/format.ts'

export const untitled = 'Untitled chat'

export interface HistoryGroup {
  label: string
  conversations: Conversation[]
}

const day = 24 * 3600 * 1000
const daysAgo = (key: string, today: string) => Math.round((Date.parse(`${today}T00:00:00Z`) - Date.parse(`${key}T00:00:00Z`)) / day)

function labelOf(value: string, now: Date, zone?: string, locale?: string): string {
  const ago = daysAgo(dayKey(value, zone), dayKey(now, zone))
  if (ago <= 0) return 'Today'
  if (ago === 1) return 'Yesterday'
  if (ago < 8) return 'Previous 7 days'
  if (ago < 31) return 'Previous 30 days'
  return new Date(value).toLocaleDateString(locale, { month: 'long', year: 'numeric', timeZone: zone })
}

// historyGroups splits a list, the latest round first, by when each was
// last used, at the viewer's midnight
export function historyGroups(conversations: readonly Conversation[], o: { now?: Date; zone?: string; locale?: string } = {}): HistoryGroup[] {
  const groups: HistoryGroup[] = []
  for (const c of conversations) {
    const label = labelOf(c.lastRoundAt, o.now ?? new Date(), o.zone, o.locale)
    const last = groups.at(-1)
    if (last?.label === label) last.conversations.push(c)
    else groups.push({ label, conversations: [c] })
  }
  return groups
}

interface Thread {
  conversation?: Conversation
}

// prependThreads puts earlier conversations above the scroll, but those it
// already shows
export function prependThreads<T extends Thread>(earlier: readonly T[], all: readonly T[]): T[] {
  const shown = new Set(all.map((t) => t.conversation?.id))
  return [...earlier.filter((t) => !shown.has(t.conversation?.id)), ...all]
}

// withoutGone takes out the conversations asked for that the list no longer
// has: they were deleted (forge 15n). When the last one goes, empty takes
// its place, so the next message starts a chat instead of going on in the
// one above.
export function withoutGone<T extends Thread>(all: readonly T[], asked: readonly string[], listed: readonly Conversation[], empty: () => T): T[] {
  const has = new Set(listed.map((c) => c.id))
  const gone = (t: T) => !!t.conversation && asked.includes(t.conversation.id) && !has.has(t.conversation.id)
  const left = all.filter((t) => !gone(t))
  const last = all.at(-1)
  return !last || gone(last) ? [...left, empty()] : left
}

interface HasStatus {
  id: string
  status: number // 0 while the reply is being written
}

// mergeRounds brings a conversation's rounds up to what the server has, when
// it went on in another tab or window (forge 099-115): a reply that has
// ended here keeps what only this tab knows of it, and so do local notes
export function mergeRounds<T extends HasStatus>(shown: readonly T[], stored: readonly T[]): T[] {
  const byId = new Map(stored.map((r) => [r.id, r]))
  const have = new Set(shown.map((r) => r.id))
  return [...shown.map((r) => (r.status === 0 ? (byId.get(r.id) ?? r) : r)), ...stored.filter((r) => !have.has(r.id))]
}

// mergeListed gives the scroll's conversations the names and places a list
// has for them, leaving their settings and mode, which this tab may have
// changed since
export function mergeListed<T extends Thread>(all: readonly T[], listed: readonly Conversation[]): T[] {
  const byId = new Map(listed.map((c) => [c.id, c]))
  return all.map((t) => {
    const c = t.conversation && byId.get(t.conversation.id)
    if (!c) return t
    const { title, lastRoundAt, workspace, shownIn, branched } = c
    return { ...t, conversation: { ...t.conversation, title, lastRoundAt, workspace, shownIn, branched } }
  })
}
