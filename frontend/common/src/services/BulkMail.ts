// Axiom's own bulk mail (forge 62c-3): every tenant's limit and use, for who
// looks after it (the live query bulkMail.tenants). What a tenant sees of its
// own is bulkMail.mine, which the Go to market app's Sending tab draws.

import { live } from '../live/LiveConnection.ts'
import { useQuery } from '../live/useQuery.ts'

export interface BulkMailTenant {
  tenant: string
  name: string
  access: 'plan' | 'yes' | 'no'
  allowed: boolean // what comes of access
  monthly: number | null // its own limit; null for everyone's
  limit: number // the one it is held to
  used: number // this month
  week: { sent: number; bounced: number; complained: number }
  paused: boolean
  pausedBy: string // axiom, amazon, or a person's name
  pausedWhy: string
  pausedAt: string | null
  domains: string[]
  asked: string[] // not proven yet
}

export interface BulkMailOverview {
  here: boolean // false without the Infrastructure tenant
  ready: boolean // there is an Amazon SES account
  approved: boolean // Amazon lets it write to anybody
  problem: string
  monthly: number // everyone's limit
  tenants: BulkMailTenant[]
}

export const useBulkMailTenants = () => useQuery<BulkMailOverview>('bulkMail.tenants')

async function ask(call: string, args: object): Promise<string> {
  let summary = ''
  await live.call(`bulkMail.${call}`, args, (_, data) => { summary = (data as { summary?: string }).summary ?? '' })
  return summary
}

export const BulkMail = {
  // without a tenant, monthly is everyone's
  change: (to: { tenant?: string; monthly?: number; asEveryone?: boolean; access?: string }) => ask('change', to),
  pause: (tenant: string, why: string) => ask('pause', { tenant, why }),
  resume: (tenant: string) => ask('resume', { tenant }),
  removeDomain: (tenant: string, domain: string) => ask('removeDomain', { tenant, domain }),
}
