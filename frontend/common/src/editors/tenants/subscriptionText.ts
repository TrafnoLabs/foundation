// How a tenant's subscription stands, in words (forge 88j-2, 88j-3).

import type { AppSeats, AppTrial, Paid } from '../../services/AppCatalog.ts'
import { stampText } from '../../time/format.ts'
import { money } from './subscribers.ts'

const day = (p: Paid, zone?: string) => stampText(p.until, 'date', { zone })

// What an application's subscription means for it, on one line
export function paidLine(p: Paid, zone?: string): string {
  switch (p.standing) {
    case 'grace':
      return `The ${p.with} subscription is not paid: it works until ${day(p, zone)}`
    case 'stopped':
      if (p.trial) return `The free trial of ${p.with} is over: it can be read and exported, not changed`
      return `The ${p.with} subscription is not paid: it can be read and exported, not changed`
    default:
      if (!p.until) return `Included in the ${p.with} subscription`
      if (p.trial) return `Included in the free trial of ${p.with}, until ${day(p, zone)}`
      return p.ends ? `Included in the ${p.with} subscription, which ends ${day(p, zone)}` : `Included in the ${p.with} subscription, paid until ${day(p, zone)}`
  }
}

// How many people an application is for, on one line (forge 88j-5)
export function seatsLine(s: AppSeats): string {
  const n = s.users.length
  if (!n) return 'Nobody is named for it yet, so nobody can use it'
  const who = n === 1 ? '1 person' : `${n} people`
  if (!s.limit) return `For ${who} named here`
  const over = s.users.filter((u) => !u.covered).length
  return `For ${n - over} of the ${s.limit} people its subscription includes${over ? `; ${over} more cannot use it` : ''}`
}

// What a subscription that is not paid means for its applications
export function stoppedLine(p: Paid, zone?: string, ended = false): string {
  if (p.trial) return `The free trial of ${p.with} is over. What was made in it can be read and exported, but not changed, until you subscribe.`
  if (ended) return `The ${p.with} subscription has ended. What was made with it can be read and exported, but not changed, until you subscribe again. Nothing is deleted.`
  return p.standing === 'stopped'
    ? `The ${p.with} subscription is not paid. What was made with it can be read and exported, but not changed, until it is. Nothing is deleted.`
    : `The ${p.with} subscription is not paid. Everything works until ${day(p, zone)}; after that it can be read and exported, but not changed.`
}

const price = (amount: string, currency: string) => money(Math.round(Number(amount) * 100), currency)

type Priced = Pick<AppTrial, 'charges' | 'total' | 'currency'>

// The day a workspace is deleted for its trial's end, the same all over the world
export const goesLine = (goes: string | undefined): string => (goes ? ` This workspace is deleted on ${stampText(goes, 'date', { zone: 'UTC' })}, with everything in it, unless you subscribe.` : '')

// What a trial charges when it is over, such as "$17.00 a month"; empty for
// who may not pay it, and without a period where its parts have different ones
export function trialPrice(t: Priced): string {
  if (!t.charges.length) return ''
  const every = new Set(t.charges.map((c) => c.interval))
  return price(t.total, t.currency) + (every.size === 1 ? ` a ${[...every][0]}` : '')
}

// What each part of it costs
export const chargeLines = (t: Priced): string[] => t.charges.map((c) => `${c.name}: ${price(c.amount, t.currency)} a ${c.interval}`)

// How a free trial stands (forge 88k-5b)
export function trialLine(t: AppTrial, zone?: string): string {
  const until = `Free trial until ${stampText(t.until, 'date', { zone })}.`
  if (t.ends) return `${until} It is canceled, so nothing is charged. After that, what was made here can be read and exported, but not changed.`
  const cost = trialPrice(t)
  const stops = t.stops.length ? ` ${t.stops.join(' and ')} is canceled and ends then.` : ''
  return (cost ? `${until} Then the card is charged ${cost}.` : until) + stops
}

// Why somebody may cancel their trial, as the emailed page asks it too
export const reasons: { id: string; label: string }[] = [
  { id: 'price', label: 'Too expensive' },
  { id: 'missing', label: 'Something was missing' },
  { id: 'hard', label: 'Too hard to use' },
  { id: 'unused', label: 'Did not use it enough' },
  { id: 'other', label: 'Another reason' },
]

// What the main menu says in a trial's last week, else nothing
export function trialSoon(t: AppTrial | undefined, now: number): string {
  if (!t) return ''
  const left = Date.parse(t.until) - now
  const day = 86_400_000
  if (!(left > 0) || left > 7 * day) return ''
  if (left < day) return 'Trial ends within a day'
  const days = Math.round(left / day)
  return `Trial ends in ${days} day${days === 1 ? '' : 's'}`
}

const size = (mb: number) => (mb % 1024 === 0 ? `${mb / 1024} GB` : `${mb} MB`)

// What a trial limits, on one line
export function limitsLine(t: AppTrial): string {
  const l = t.limits
  if (!l) return ''
  const has = [
    l.members && `${l.members} people`,
    l.guests && `${l.guests} guests`,
    l.invites && `${l.invites} invitations a day`,
    l.storageMB && `${size(l.storageMB)} of files`,
  ].filter(Boolean)
  return `${has.length ? `A trial has room for ${has.join(', ')}. ` : ''}It does less work at once in the background, and sends no email through Axiom's own mail service. Once it is paid for, these limits are gone.`
}
