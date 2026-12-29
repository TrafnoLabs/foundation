// Who subscribes to what, worked out from the seller's subscriptions (forge
// 88m-1): by tenant, and by what is sold.

import type { AppDiscount, AppNamed, AppSales, AppSubscription } from '../../services/AppCatalog.ts'

// A tenant that subscribes, or a customer whose subscriptions were given
// no tenant yet
export interface Subscriber {
  key: string
  tenantId: string // '' until it is given one
  name: string
  customer: string // the company in the seller's CRM
  subscriptions: AppSubscription[] // the ones that did not end long ago come first
  extraPeople: number // people paid for beyond what its subscriptions include
  named: AppNamed[]
  monthly: number // cents
  paying: boolean
  trying: boolean
}

// What is sold, and how much of it
export interface SoldItem {
  itemId: string
  name: string
  interval: string
  extra: boolean
  subscribers: number // tenants or customers that have it now
  units: number // how many they have together; for one that adds people, the people
  monthly: number
}

// It still counts: paid, in its trial, or lately stopped
export const current = (x: AppSubscription) => x.paid.standing === 'paid' || x.paid.standing === 'grace'

export function subscribersOf(sales: Pick<AppSales, 'subscriptions' | 'named'>, tenantName: (id: string) => string | undefined): Subscriber[] {
  const by = new Map<string, Subscriber>()
  for (const x of sales.subscriptions) {
    if (!x.paid.standing) continue // it never paid
    const key = x.tenantId || `customer:${x.customerId || x.subscription}`
    let s = by.get(key)
    if (!s) {
      const customer = x.customer || x.subscription
      s = { key, tenantId: x.tenantId, name: x.tenantId ? (tenantName(x.tenantId) ?? `Tenant ${x.tenantId}`) : customer, customer, subscriptions: [], extraPeople: 0, named: sales.named.filter((n) => n.tenantId === x.tenantId), monthly: 0, paying: false, trying: false }
      by.set(key, s)
    }
    s.subscriptions.push(x)
    s.monthly += x.monthly
    if (x.extra && current(x)) s.extraPeople += x.quantity
    if (x.status === 'active') s.paying = true
    if (x.status === 'trialing') s.trying = true
  }
  const out = [...by.values()]
  for (const s of out) s.subscriptions.sort((a, b) => Number(current(b)) - Number(current(a)) || Number(a.extra) - Number(b.extra) || a.item.localeCompare(b.item))
  return out.sort((a, b) => Number(b.subscriptions.some(current)) - Number(a.subscriptions.some(current)) || b.monthly - a.monthly || a.name.localeCompare(b.name))
}

export function soldOf(subscriptions: AppSubscription[]): SoldItem[] {
  const by = new Map<string, SoldItem & { who: Set<string> }>()
  for (const x of subscriptions) {
    if (!current(x)) continue
    let s = by.get(x.itemId)
    if (!s) by.set(x.itemId, (s = { itemId: x.itemId, name: x.item, interval: x.interval, extra: x.extra, subscribers: 0, units: 0, monthly: 0, who: new Set() }))
    s.who.add(x.tenantId || `customer:${x.customerId || x.subscription}`)
    s.units += x.quantity
    s.monthly += x.monthly
  }
  return [...by.values()].map(({ who, ...s }) => ({ ...s, subscribers: who.size })).sort((a, b) => Number(a.extra) - Number(b.extra) || b.monthly - a.monthly || a.name.localeCompare(b.name))
}

// Whether Stripe may change it: it began and has not ended
export const changeable = (x: AppSubscription) => ['active', 'trialing', 'pastDue'].includes(x.status)

// Whether a discount can be given to it: only monthly bills are discounted
export const discountable = (x: AppSubscription, d?: Pick<AppDiscount, 'items'>) =>
  changeable(x) && x.interval === 'month' && (!d || d.items.length === 0 || d.items.includes(x.itemId))

export function money(cents: number, currency: string): string {
  const code = (currency || 'usd').toUpperCase()
  try {
    return new Intl.NumberFormat(undefined, { style: 'currency', currency: code }).format(cents / 100)
  } catch {
    return `${(cents / 100).toFixed(2)} ${code}`
  }
}

const count = (n: number, one: string, many = `${one}s`) => `${n} ${n === 1 ? one : many}`

export const months = (n: number) => count(n, 'month')
export const people = (n: number) => count(n, 'person', 'people')

const offOf = (percent: number) => (percent === 100 ? 'Free' : `${percent}% off`)

// The last moment before one, in which a day ends
export const before = (at: string) => (at ? new Date(new Date(at).getTime() - 1).toISOString() : '')

type Dated = Pick<AppDiscount, 'percent' | 'lasts' | 'months' | 'until'>

// What a discount takes off and for how long, such as "50% off for 2
// months"; day writes a time as its day
export const offLine = (d: Dated, day: (at: string) => string) =>
  `${offOf(d.percent)} ${d.lasts === 'forever' ? 'while subscribed' : d.lasts === 'untilEnd' ? `until ${day(before(d.until))}` : `for ${months(d.months)}`}`

// The discount a subscription has now
export const hasLine = (x: Pick<AppSubscription, 'discountOff' | 'discountUntil'>, day: (at: string) => string) =>
  `${offOf(x.discountOff)} ${x.discountUntil ? `until ${day(before(x.discountUntil))}` : 'while subscribed'}`

// Where a discount is between its two times
export function phaseOf(d: Pick<AppDiscount, 'active' | 'from' | 'until'>, now = new Date()): 'stopped' | 'over' | 'coming' | 'on' {
  if (!d.active) return 'stopped'
  if (d.until && new Date(d.until) <= now) return 'over'
  return d.from && new Date(d.from) > now ? 'coming' : 'on'
}

// What a subscription is for, on one line
export const unitsLine = (x: AppSubscription) => (x.extra ? `${x.quantity} more ${x.quantity === 1 ? 'person' : 'people'}` : x.quantity > 1 ? `${x.item} × ${x.quantity}` : x.item)

// A day chosen in a date field, as its first moment here, or as the first
// moment after it; '' for none
export function dayBound(day: string, end = false): string {
  const m = /^(\d{4})-(\d\d)-(\d\d)$/.exec(day)
  return m ? new Date(Number(m[1]), Number(m[2]) - 1, Number(m[3]) + (end ? 1 : 0)).toISOString() : ''
}
