// Places in the free trial (forge 88k-2): who has one (the live query
// signup.places), giving one, which mails its link, and taking one back.

import { live } from '../live/LiveConnection.ts'
import { useQuery } from '../live/useQuery.ts'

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
  trials: string // closed or open
  places: number // how many trials may run at once
  subscribe: boolean
  offerDays: number
  mail: boolean // the server can send the links
  held: TrialPlace[]
  bundles: { id: string; name: string }[] // those with a trial
}

export const useTrialPlaces = () => useQuery<TrialPlaces>('signup.places')

async function ask(call: string, args: object): Promise<string> {
  let summary = ''
  await live.call(`signup.${call}`, args, (_, data) => { summary = (data as { summary?: string }).summary ?? '' })
  return summary
}

export const SignUps = {
  give: (to: { email: string; name?: string; bundle?: string }) => ask('give', to),
  takeBack: (id: string) => ask('takeBack', { id }),
}
