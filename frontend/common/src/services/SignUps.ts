// Places in the free trial (forge 88k-2): who has one (the live query
// signup.places), giving one, which mails its link, and taking one back.

import { live } from '../live/LiveConnection.ts'
import { useQuery } from '../live/useQuery.ts'
import { Config } from './Config.ts'

export interface TrialPlace {
  id: string
  kind: 'offered' | 'card' | 'running' // card: they are giving their card now
  email: string
  name: string
  bundle: string // '' while they may choose
  until: string // when it comes free by itself
  at: string
  by?: string
  mailed?: boolean
}

export interface TrialPlaces {
  stopped?: boolean // whatever the rest says (forge 88k-5)
  trials: string // closed or open
  places: number // how many trials may run at once
  subscribe: boolean
  offerDays: number
  mail: boolean // the server can send the links
  held: TrialPlace[]
  bundles: { id: string; name: string }[] // those with a trial
  problem?: string // why no card can be taken, so the page says it is closed
  stuck?: StuckSignUp[]
  reports?: ReportedPage[]
  figures?: SignUpFigures
}

// A public page a visitor reported, which nobody looked at yet (forge 88k-5c).
export interface ReportedPage {
  id: string
  tenantId: string
  tenant: string
  page: string // its path
  kind: string // the reason they chose, in words
  why: string // a stranger's own words
  at: string
}

// How signing up goes (forge 88k-5c).
export interface SignUpFigures {
  days: { day: string; trials: number; subscribed: number }[] // of the last 30, those with any, newest first; UTC
  running: number
  waiting: number // on the trial's waiting list
  today: number // new workspaces of the last 24 hours
  dayCap: number
  atCard: { email: string; name: string; bundle: string; at: string }[] // stopped where the card is asked for
}

// Somebody who gave a card (forge 88k-3) and still waits for a workspace.
export interface StuckSignUp {
  email: string
  since: string
  problem: string
  back: boolean // it is being taken back, with the money
}

export const useTrialPlaces = () => useQuery<TrialPlaces>('signup.places')

async function ask(call: string, args: object): Promise<string> {
  let summary = ''
  await live.call(`signup.${call}`, args, (_, data) => { summary = (data as { summary?: string }).summary ?? '' })
  return summary
}

export const SignUps = {
  give: (to: { email: string; name?: string; bundle?: string }) => ask('give', to),
  // Stops sign-ups, whatever is open, or allows them again (forge 88k-5): a
  // setting, so whoever may change it may do this
  stop: async (stopped: boolean) => {
    const at = await Config.get({ section: 'signup', scope: 'app' })
    const got = await Config.set({ section: 'signup', scope: 'app', patch: { stopped }, revision: at.revision })
    if (got.errors?.length) throw new Error(got.errors[0].message)
  },
  // Takes a reported page off the list; it does nothing to the page
  reportSeen: (id: string) => ask('reportSeen', { id }),
  takeBack: (id: string) => ask('takeBack', { id }),
}
