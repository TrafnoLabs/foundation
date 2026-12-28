// Client for the application catalog (backend/features/apps/rest/
// appcataloghandlers, forge 88a): offering, installing and uninstalling.
// The lists are live: useQuery<{ apps: TenantApp[] }>('apps.tenant',
// { tenant }) and useQuery<{ apps: AppOffer[] }>('apps.offers').

import { http, type ResponseStatus } from './http/client.ts'

export type AppKind = 'app' | 'demo' | 'bundle' | 'library' | 'tenant'
export type Audience = 'none' | 'all' | 'selected'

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
  paid?: Paid // the subscription that includes it, or did
}

// A subscription as it includes an application (forge 88j-2): paid until
// the end of the period, in its grace (works as before until then), or
// stopped then (read and exported only)
export interface Paid {
  with: string
  standing?: 'paid' | 'grace' | 'stopped'
  until?: string // RFC 3339
  ends: boolean // ends then rather than being paid again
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
}

// What the seller's Billing sells of the deployment's applications, for a
// Super Administrator: useQuery<AppSales>('apps.sales')
export interface AppSales {
  seller: string // a tenant's id, or ''
  problem?: string
  items: { item: string; name: string; price: string; app: string }[]
  subscriptions: AppSubscription[]
}

export interface AppSubscription {
  subscription: string
  customer: string
  item: string
  app: string
  tenantId: string // '' until it is given one
  status: string // Billing's: trialing, active, pastDue, canceled…
  paid: Paid
}

// The tenant's subscriptions that are not paid, and the applications they
// alone include: useQuery<AppStanding>('apps.standing')
export interface AppStanding {
  stopped: { subscription: string; paid: Paid; apps: string[] }[]
  mayPay: boolean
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

  // The application or bundle a subscription item pays for; '' for none
  async setSale(item: string, app: string): Promise<ResponseStatus> {
    return (await http.post<ResponseStatus>('/apps/catalog/set-sale', { item, app })).data
  },

  // The tenant a subscription is for; '' for none
  async joinSubscription(subscription: string, tenantId: string): Promise<ResponseStatus> {
    return (await http.post<ResponseStatus>('/apps/catalog/join-subscription', { subscription, tenantId: tenantId || '0' })).data
  },

  // A page of the payment provider where a tenant's subscription is paid
  async payLink(tenantId: string, subscription: string): Promise<ResponseStatus & { url: string }> {
    return (await http.post<ResponseStatus & { url: string }>('/apps/catalog/pay-link', { tenantId, subscription })).data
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
