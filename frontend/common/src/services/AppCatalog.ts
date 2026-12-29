// Client for the application catalog (backend/features/apps/rest/
// appcataloghandlers, forge 88a): offering, installing and uninstalling.
// The lists are live: useQuery<{ apps: TenantApp[] }>('apps.tenant',
// { tenant }) and useQuery<{ apps: AppOffer[] }>('apps.offers').

import { http, type ResponseStatus } from './http/client.ts'

export type AppKind = 'app' | 'demo' | 'bundle' | 'library' | 'tenant'
export type Audience = 'none' | 'all' | 'selected'

// The bundle the Personal plan holds (catalog.PersonalPlan)
export const personalPlan = 'personalbundle'

export interface TenantApp {
  app: string
  name: string
  description: string
  icon?: string
  kind: AppKind
  state: 'installed' | 'available' | 'notOffered'
  offered: boolean
  offeredAll: boolean
  offeredWith?: string // the bundle offered to the tenant that holds it
  contains: string[] // a bundle's apps, by name
  included: boolean // comes with the server or other apps
  installs: string[] // what installing it would install too
  neededBy: string[] // the installed apps that need it
  update: boolean
  version: number
  grants: number // role grants uninstalling it removes
  byHand: boolean // offered by a person, whatever is paid for
  personal?: boolean // in the Personal plan, which is paid for in this personal tenant (forge 79b-2)
  paid?: Paid // the subscription that includes it, or did
  seats?: AppSeats // for one that only the people named for it may use
}

// The people named for an application, the first named first (forge 88j-5)
export interface AppSeats {
  limit: number // how many the subscriptions include; 0 is as many as there are
  users: { userId: string; covered: boolean }[] // not covered: more than they include
}

// A subscription as it includes an application (forge 88j-2): paid until
// the end of the period, in its grace (works as before until then), or
// stopped then (read and exported only)
export interface Paid {
  with: string
  standing?: 'paid' | 'grace' | 'stopped'
  until?: string // RFC 3339
  ends: boolean // ends then rather than being paid again
  trial?: boolean // its free trial, or was canceled in it
}

export interface AppOffer {
  app: string
  name: string
  description: string
  icon?: string
  kind: AppKind
  audience: Audience
  tenants: string[]
  paying: string[] // the tenants that have it by a subscription
  named: boolean // it, or an application it holds, is only for the people a tenant names
}

// What the seller's Billing sells of the deployment's applications, for a
// Super Administrator: useQuery<AppSales>('apps.sales')
export interface AppSales {
  seller: string // a tenant's id, or ''
  problem?: string
  items: SaleItem[]
  subscriptions: AppSubscription[]
  discounts: AppDiscount[]
  named: AppNamed[]
  currency: string // such as usd
  manages: boolean // its Billing can change subscriptions and give discounts (forge 88m)
}

// How long whoever has a discount has it (forge 88m-3): for its months, until
// it ends for everyone, or for as long as they subscribe
export type DiscountLasts = 'months' | 'untilEnd' | 'forever'

// A percentage off monthly bills, given between two times (forge 88m-2)
export interface AppDiscount {
  id: string
  name: string
  percent: number
  lasts: DiscountLasts
  months: number // when it lasts months
  items: string[] // the items it is for; none for every monthly one
  offered: boolean // taken off by itself for new subscribers
  from: string // when it begins and is over, RFC 3339, '' for no bound
  until: string
  active: boolean
}

// How many people a tenant named for an application it subscribes to
export interface AppNamed {
  tenantId: string
  app: string
  name: string
  named: number
  limit: number // 0 is as many as there are
}

export interface SaleItem {
  item: string
  name: string
  price: string
  app: string
  seats: number // the people it includes; 0 is as many as there are
  extra: boolean // it only adds people, one for each it is taken for
  members: boolean // its people are the tenant's members, each taking a seat (forge 79b-1)
  interval: string // month or year
  rate: string // such as 12.00
  ended: boolean // no longer sold
  // For the public sign-up page (forge 88k-2)
  plan: boolean // each person's own plan, charged beside a bundle
  signUp: boolean // on the page
  trial: boolean // can be tried there first
  preset: string // the kind of tenant its workspace starts as
}

// What is said of an item beside the application it pays for
export type SaleTerms = Pick<SaleItem, 'seats' | 'extra' | 'members' | 'plan' | 'signUp' | 'trial' | 'preset'>

// Who pays for the Personal plan in one personal tenant of the caller's
// (forge 79b-3)
export interface PersonalPlan {
  tenantId: string
  covered: boolean // somebody in it is paid for
  by: '' | 'self' | 'other' | 'waits' | 'elsewhere' // who pays for the caller
  subscription?: { until?: string; ends: boolean; unneeded: boolean; unpaid: boolean; people: number; rate: string; interval: string }
  offers: boolean // the caller offers to pay for everybody
  people: { userId: string; name: string; answer: '' | 'yes' | 'no'; billed: boolean }[] // the others, while they offer
  payer?: { userId: string; name: string; pays: boolean; until?: string; ends: boolean } // somebody else offers
  answer: '' | 'yes' | 'no' // the caller's to that
  pays: number // how many the caller would pay for
  finishing: boolean // paid for, and not all in place yet
  freeUntil?: string // until when everything works though nobody pays for the caller
  held: boolean // that is over: they read and export only
  goes?: string // the day it is deleted
}

export interface PersonalItem {
  item: string
  rate: string
  interval: string
}

export interface PersonalPlans {
  items: PersonalItem[] // empty when it is not sold
  currency: string
  tenants: PersonalPlan[]
  new: boolean // the caller may pay for one still to be made
  finishing: boolean // one paid for is being made
}

// What one more seat for a member costs a tenant (forge 79b-1)
export interface SeatPrice {
  limited: boolean // false: it takes as many people as it likes
  seats: number // that it has now
  can: boolean
  why?: string // it cannot be added
  unpaid?: string // the subscription to pay first
  item?: string
  link?: boolean // a subscription of its own, paid on a page of its own
  rate?: string // each interval, before the discount
  interval?: string // month or year
  currency?: string
  discountOff?: number // percent
  discountUntil?: string // none with a discount: as long as it is subscribed
  trial?: boolean // nothing is paid until it ends
}

export interface AppSubscription {
  subscription: string
  customer: string
  item: string
  app: string
  tenantId: string // '' until it is given one
  status: string // Billing's: trialing, active, pastDue, canceled…
  paid: Paid
  itemId: string
  customerId: string
  quantity: number
  extra: boolean // it only adds that many people to another subscription
  people: number // how many it includes; 0 is as many as there are
  rate: string // for one of it, such as 29.00
  interval: string // month or year
  monthly: number // cents it brings a month now, its discount taken off
  discount: string // the discount's id, while it has one
  discountName: string
  discountOff: number // percent
  discountUntil: string // '' with a discount: kept while subscribed
  nextDiscount: string // one that has not begun, given when it does
  next: string // what it changes to when its period ends, by name
}

// The tenant's subscriptions that are not paid, and the applications they
// alone include: useQuery<AppStanding>('apps.standing')
export interface AppStanding {
  stopped: StoppedSubscription[]
  mayPay: boolean
  trial?: AppTrial // while it is trying Axiom (forge 88k-5b)
  goes?: string // the day the workspace is deleted, since its trial ended unpaid (forge 88k-4b)
  left: string[] // applications only read and exported since it changed to a bundle without them (forge 88k-4c)
  has: Subscribed[] // what it subscribes to, for who may pay
  currency: string
}

export interface Charge {
  name: string
  amount: string
  interval: string
}

// A subscription as its tenant reads it (forge 88k-4c)
export interface Subscribed {
  subscription: string
  name: string
  item: string
  app: string
  bundle: boolean // it opens applications, rather than being charged beside one that does
  amount: string // each interval, its quantity and discount in it
  interval: string
  quantity: number
  until: string // billed next, or over; '' when not known
  ends: boolean
  trial: boolean
  unpaid: boolean
  next?: Charge // what it changes to then
  change: boolean // it can be changed now
  end: boolean // it can be canceled, or kept, by itself
}

// Something a subscription can change to
export interface AppBundle {
  item: string
  app: string
  name: string
  description: string
  holds: string[]
  amount: string
  interval: string
  now: boolean // it begins at once
}

// What changing to one of them does
export interface BundleChange {
  name: string
  now: boolean
  trial: boolean
  today: string // charged now
  currency: string
  then: Charge // billed from at on
  at: string
  loses: string[] // applications only read and exported then
  gains: string[]
  discount: string // the discount that goes with it
  card?: { brand: string; last4: string }
  prorate: string // given back with changeBundle
}

export interface StoppedSubscription {
  subscription: string
  paid: Paid
  apps: string[]
  ended: boolean // it is over: subscribed to again (AppCatalog.again) rather than paid
}

// What subscribing again to what ended costs, all of it on one card
export interface AppAgain {
  charges: { name: string; amount: string; interval: string }[]
  total: string
  currency: string
  card?: { brand: string; last4: string } // none: one has to be given first
}

// A free trial: what it will charge, to who may pay it, and what it limits
export interface AppTrial {
  subscription: string // whose card is charged
  until: string
  ends: boolean // canceled: nothing is charged when it is over
  stops: string[] // what of it is canceled while the rest goes on
  charges: { name: string; amount: string; interval: string }[] // empty for who may not pay
  total: string
  currency: string
  limits?: { members: number; guests: number; invites: number; storageMB: number; assignments: number; jobs: number } // 0 is none
}

// What changed in one part of an application, in words
export interface ChangeGroup {
  type: string
  id: string
  part: string
  lines: string[]
  more: number // lines left out
  waiting: boolean // the tenant's own, not published yet: the update brings it into use
}

// One thing the tenant and the new version both changed
export interface UpdateClash {
  app: string
  type: string
  id: string
  path: string
  part: string
  what: string
  before: string
  yours: string
  theirs: string
}

// What an update would do to an application (forge 97a-1)
export interface UpdateReview {
  app: string
  name: string
  yours: ChangeGroup[]
  new: ChangeGroup[]
  clashes: UpdateClash[]
}

// Which stays where both changed one thing
export interface UpdatePick {
  app: string
  type: string
  id: string
  path: string
  yours: boolean
}

// A discount to make; it cannot be changed afterwards
export interface NewDiscount {
  name: string
  percent: number
  lasts: DiscountLasts
  months: number // when it lasts months
  items: string[]
  offered: boolean
  from?: string
  until?: string
}

// Bundles before the applications they hold; otherwise the order stands
export const bundlesFirst = (a: { kind: AppKind }, b: { kind: AppKind }) => Number(b.kind === 'bundle') - Number(a.kind === 'bundle')

export const AppCatalog = {
  async setOffer(app: string, audience: Audience, tenants: string[] = []): Promise<ResponseStatus> {
    return (await http.post<ResponseStatus>('/apps/catalog/set-offer', { app, audience, tenants })).data
  },

  async offerTenant(app: string, tenantId: string, offered: boolean): Promise<ResponseStatus> {
    return (await http.post<ResponseStatus>('/apps/catalog/offer-tenant', { app, tenantId, offered })).data
  },

  // The tenant whose Billing sells applications; '' for nobody
  async setSeller(tenantId: string): Promise<ResponseStatus> {
    return (await http.post<ResponseStatus>('/apps/catalog/set-seller', { tenantId: tenantId || '0' })).data
  },

  // The application or bundle a subscription item pays for, '' for none, and
  // everything else said of it, since the item is saved whole
  async setSale(item: string, app: string, { seats, extra, members, plan, signUp, trial, preset }: SaleTerms): Promise<ResponseStatus> {
    return (await http.post<ResponseStatus>('/apps/catalog/set-sale', { item, app, seats, extra, members, plan, signUp, trial, preset })).data
  },

  async personalPlans(): Promise<ResponseStatus & PersonalPlans> {
    return (await http.get<ResponseStatus & PersonalPlans>('/apps/catalog/personal')).data
  },

  // The page of Stripe's to pay on; tenant 0 is one still to be made
  async payPersonal(tenantId: string, item: string): Promise<ResponseStatus & { url: string }> {
    return (await http.post<ResponseStatus & { url: string }>('/apps/catalog/pay-personal', { tenantId, item })).data
  },

  // Who pays for whom: from is whose offer is answered
  async setPersonalBill(tenantId: string, what: 'all' | 'mine' | 'yes' | 'no' | 'stop' | 'keep', from = '0'): Promise<ResponseStatus> {
    return (await http.post<ResponseStatus>('/apps/catalog/personal-bill', { tenantId, do: what, from })).data
  },

  async seatPrice(tenantId: string): Promise<ResponseStatus & SeatPrice> {
    return (await http.post<ResponseStatus & SeatPrice>('/apps/catalog/seat-price', { tenantId })).data
  },

  // seats is how many there were when the price was read, so one press adds one
  async addSeat(tenantId: string, seats: number): Promise<ResponseStatus & { seats: number; url?: string }> {
    return (await http.post<ResponseStatus & { seats: number; url?: string }>('/apps/catalog/add-seat', { tenantId, seats })).data
  },

  // Names a member of a tenant for an application, or no longer
  async setSeat(app: string, tenantId: string, userId: string, given: boolean): Promise<ResponseStatus> {
    return (await http.post<ResponseStatus>('/apps/catalog/set-seat', { app, tenantId, userId, given })).data
  },

  // The tenant a subscription is for; '' for none
  async joinSubscription(subscription: string, tenantId: string): Promise<ResponseStatus> {
    return (await http.post<ResponseStatus>('/apps/catalog/join-subscription', { subscription, tenantId: tenantId || '0' })).data
  },

  // A page of the payment provider where a tenant's subscription is paid
  // or, with card, where its customer gives another card though it is over
  async payLink(tenantId: string, subscription: string, card = false): Promise<ResponseStatus & { url: string }> {
    return (await http.post<ResponseStatus & { url: string }>('/apps/catalog/pay-link', { tenantId, subscription, card })).data
  },

  async again(tenantId: string, subscription: string): Promise<ResponseStatus & AppAgain> {
    return (await http.post<ResponseStatus & AppAgain>('/apps/catalog/again', { tenantId, subscription })).data
  },

  // Charges the card; refused (409 offer_changed) when it costs another total
  // now. Pressed again after no answer it charges once.
  async startAgain(tenantId: string, subscription: string, total: string): Promise<ResponseStatus> {
    return (await http.post<ResponseStatus>('/apps/catalog/start-again', { tenantId, subscription, total })).data
  },

  // Has the free trial end without a charge, or with keep go on after all
  async cancelTrial(tenantId: string, keep: boolean, reason = '', text = ''): Promise<ResponseStatus> {
    return (await http.post<ResponseStatus>('/apps/catalog/cancel-trial', { tenantId, keep, reason, text })).data
  },

  // Ends the tenant's free trial and charges its first period at once
  async startNow(tenantId: string): Promise<ResponseStatus> {
    return (await http.post<ResponseStatus>('/apps/catalog/start-now', { tenantId })).data
  },

  // What one of the tenant's subscriptions can change to (forge 88k-4c)
  async changes(tenantId: string, subscription: string): Promise<ResponseStatus & { currency: string; bundles: AppBundle[] }> {
    return (await http.post<ResponseStatus & { currency: string; bundles: AppBundle[] }>('/apps/catalog/changes', { tenantId, subscription })).data
  },

  async previewChange(tenantId: string, subscription: string, item: string): Promise<ResponseStatus & BundleChange> {
    return (await http.post<ResponseStatus & BundleChange>('/apps/catalog/preview-change', { tenantId, subscription, item })).data
  },

  // Changes it as it was previewed, charging the card at once for more than
  // is paid; refused (409 offer_changed) when that costs something else now.
  // Naming the item it has takes back a change that waits.
  async changeBundle(tenantId: string, subscription: string, item: string, { today, prorate } = { today: '', prorate: '' }): Promise<ResponseStatus> {
    return (await http.post<ResponseStatus>('/apps/catalog/change-bundle', { tenantId, subscription, item, today, prorate })).data
  },

  // Has it end with what is paid, or with keep go on after all
  async endSubscription(tenantId: string, subscription: string, keep: boolean, reason = '', text = ''): Promise<ResponseStatus> {
    return (await http.post<ResponseStatus>('/apps/catalog/end-subscription', { tenantId, subscription, keep, reason, text })).data
  },

  // A page where the tenant's customer subscribes to another item, and what
  // is taken off for being new to it
  async subscribeLink(tenantId: string, item: string, quantity: number): Promise<ResponseStatus & { url: string; discount: string }> {
    return (await http.post<ResponseStatus & { url: string; discount: string }>('/apps/catalog/subscribe-link', { tenantId, item, quantity })).data
  },

  // Changes a subscription in Stripe; what is left out stays. The change is
  // seen in apps.sales once Stripe has told Billing of it.
  async changeSubscription(subscription: string, to: { quantity?: number; ends?: 'yes' | 'no'; discount?: string }): Promise<ResponseStatus & { changed: boolean }> {
    return (await http.post<ResponseStatus & { changed: boolean }>('/apps/catalog/change-subscription', { subscription, ...to })).data
  },

  async saveDiscount(discount: NewDiscount): Promise<ResponseStatus & { id: string }> {
    return (await http.post<ResponseStatus & { id: string }>('/apps/catalog/save-discount', discount)).data
  },

  // Those who have it keep it until it ends
  async stopDiscount(id: string): Promise<ResponseStatus> {
    return (await http.post<ResponseStatus>('/apps/catalog/stop-discount', { id })).data
  },

  async install(app: string, tenantId: string): Promise<ResponseStatus & { installed: string[] }> {
    return (await http.post<ResponseStatus & { installed: string[] }>('/apps/catalog/install', { app, tenantId })).data
  },

  // What an update would do, the application first and then the libraries
  // the tenant changed; it writes nothing
  async reviewUpdate(app: string, tenantId: string): Promise<ResponseStatus & { apps: UpdateReview[] }> {
    return (await http.post<ResponseStatus & { apps: UpdateReview[] }>('/apps/catalog/review-update', { app, tenantId })).data
  },

  // The newest version with the tenant's changes kept; refused (409
  // update_clashes) while something both changed is not picked. With reset,
  // the newest version alone.
  async update(app: string, tenantId: string, { picks = [], reset = false }: { picks?: UpdatePick[]; reset?: boolean } = {}): Promise<ResponseStatus & { installed: string[] }> {
    return (await http.post<ResponseStatus & { installed: string[] }>('/apps/catalog/install', { app, tenantId, update: true, picks, reset })).data
  },

  async uninstall(app: string, tenantId: string, withApps = false): Promise<ResponseStatus & { uninstalled: string[] }> {
    return (await http.post<ResponseStatus & { uninstalled: string[] }>('/apps/catalog/uninstall', { app, tenantId, withApps })).data
  },
}
