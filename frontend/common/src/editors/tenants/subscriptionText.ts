// How a tenant's subscription stands, in words (forge 88j-2, 88j-3).

import type { AppSeats, Paid } from '../../services/AppCatalog.ts'
import { stampText } from '../../time/format.ts'

const day = (p: Paid, zone?: string) => stampText(p.until, 'date', { zone })

// What an application's subscription means for it, on one line
export function paidLine(p: Paid, zone?: string): string {
  switch (p.standing) {
    case 'grace':
      return `The ${p.with} subscription is not paid: it works until ${day(p, zone)}`
    case 'stopped':
      return `The ${p.with} subscription is not paid: it can be read and exported, not changed`
    default:
      if (!p.until) return `Included in the ${p.with} subscription`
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
export function stoppedLine(p: Paid, zone?: string): string {
  return p.standing === 'stopped'
    ? `The ${p.with} subscription is not paid. What was made with it can be read and exported, but not changed, until it is. Nothing is deleted.`
    : `The ${p.with} subscription is not paid. Everything works until ${day(p, zone)}; after that it can be read and exported, but not changed.`
}
