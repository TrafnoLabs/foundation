import { live } from '../live/LiveConnection.ts'

// Showing a business when somebody is busy (forge 79c-2): the times of
// calendars in their personal tenant, and nothing else about them.
export interface BusyCalendar {
  id: string
  name: string
}

export interface BusyBusiness {
  id: string
  name: string
  problem: string // why it cannot be shown now, '' when it can
  calendars: string[] // whose times it is shown; none is off
}

export interface BusySide {
  id: string // the personal tenant
  calendars: BusyCalendar[]
  businesses: BusyBusiness[]
}

export const BusyTimes = {
  look: async () => {
    let tenants: BusySide[] = []
    await live.call('busyTimes.look', {}, (_, data) => { tenants = (data as { tenants?: BusySide[] }).tenants ?? tenants })
    return tenants
  },
  // No calendars takes the times back
  share: async (from: string, to: string, calendars: string[]) => {
    await live.call('busyTimes.share', { from, to, calendars }, () => {})
  },
}
