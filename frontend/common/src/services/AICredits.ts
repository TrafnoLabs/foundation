// Prepaid AI credits (forge 250b): what a tenant has left (the live query
// ai.credits), and every tenant's for who gives them (ai.creditAccounts).

import { live } from '../live/LiveConnection.ts'
import { useQuery } from '../live/useQuery.ts'

export interface AICreditsView {
  metered: boolean // false where nothing is counted
  own: string[] // the AI providers used with a key of one's own
  free: boolean // no limit
  given: number
  left: number
  month: number // used this month
  grants: { id: string; credits: number; at: string }[] // newest first
  // What the caller has for themselves every month, used first, in a
  // personal tenant where they are paid for (forge 79b-5)
  mine?: { each: number; left: number; next: string } // next: when it begins anew
}

export interface AICreditGrant {
  id: string
  credits: number
  note?: string
  by?: string
  at: string
}

export interface AICreditAccount {
  tenant: string
  name: string
  default: boolean // nothing was ever said about it
  free: boolean
  margin: number // percent
  given: number
  left: number
  month: number
  costLeft: number // the most what is left can cost, in millionths of a dollar
  grants: AICreditGrant[] // oldest first
}

// What a tenant can buy by card (forge 250b-4). metered, sell and problem
// are for who gives credits alone.
export interface AICreditShop {
  offer: { credits: number; dollars: number; most: number } | null // one pack, and how many at once
  may: boolean // the caller may buy for their tenant
  metered: boolean
  sell: boolean // the setting
  problem: string // what keeps credits from being sold
}

export const useAICreditShop = () => useQuery<AICreditShop>('ai.creditShop')
export const useAICredits = (on = true) => useQuery<AICreditsView>(on ? 'ai.credits' : undefined)
export const useAICreditAccounts = () => useQuery<{ metered: boolean; accounts: AICreditAccount[] }>('ai.creditAccounts')

async function ask(call: string, args: object): Promise<string> {
  let summary = ''
  await live.call(`aiCredits.${call}`, args, (_, data) => { summary = (data as { summary?: string }).summary ?? '' })
  return summary
}

export const AICredits = {
  // key names the gift, so sending it again gives it once
  give: (gift: { tenant: string; dollars: number; margin?: number; note?: string; key: string }) => ask('give', gift),
  // The address of the page where it is paid
  buy: async (packs: number) => {
    let url = ''
    await live.call('aiCredits.buy', { packs }, (_, data) => { url = (data as { url?: string }).url ?? url })
    if (!url) throw new Error('No payment page came. Try again.')
    return url
  },
  change: (to: { tenant: string; free?: boolean; margin?: number }) => ask('change', to),
}

// What the providers are called where a person reads their ids
export const providerNames: Record<string, string> = { gemini: 'Google Gemini', anthropic: 'Anthropic', openai: 'OpenAI', azure: 'Azure OpenAI', local: 'your own server' }
