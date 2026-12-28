// The People app in the browser (forge 26l-3a): the signed-in person's
// profile, away periods and availability, read as live queries of the
// people library app (Foundation's People.md), and the zone they see
// times in.

import { useEffect, useRef, useState } from 'react'
import { useLiveTenant, useQuery } from '../live/useQuery.ts'
import { live } from '../live/LiveConnection.ts'
import { useSession } from '../session/session.ts'
import { browserTimeZone, setViewerZone, useViewerZone } from '../time/zone.ts'
import { log } from '../logging/Logger.ts'
import type { FileRef } from '../services/Records.ts'
import { Tenants, type Member } from '../services/Tenants.ts'
import type { PresentUser } from '../live/usePresence.ts'
import type { StatusArgs, WorkingHours } from './status.ts'
import { addDays } from './status.ts'
import type { Holiday, HolidayDay } from './holidays.ts'
import { dayKey } from '../time/format.ts'

const peopleLog = log.In('people')

export const EntityProfile = 'peopleProfile'
export const EntityAway = 'peopleAway'
export const EntityHoliday = 'peopleHoliday'

// holidayResource is where the right to keep a tenant's holidays is checked
export const holidayResource = (tenant: string) => `tenant:${tenant}/app:people/entity:${EntityHoliday}`

export interface Status extends StatusArgs {
  setAt?: string
}

export interface Profile {
  _id: string
  user?: string
  zone?: string
  workingHours?: WorkingHours
  pronouns?: string
  title?: string
  phone?: string
  avatar?: FileRef
  status?: Status
}

export interface AwayPeriod {
  _id: string
  user: string
  start: string
  end: string
  allDay?: boolean
  message?: string
  source?: 'manual' | 'hr'
  cover?: string
}

// A person's state, as people.availability gives it
export type State = 'available' | 'dnd' | 'off' | 'busy' | 'away'

export interface Availability {
  user: string
  state: State
  label: string
  until: string
  localTime: string
  zone: string
  zoneSet: boolean
  offsetMinutes: number
  away?: { id: string; start: string; end: string; allDay: boolean; message: string; cover: string } | null
  status?: { kind: string; emoji: string; text: string; until: string } | null
  meeting?: { until: string; title: string } | null
  calendarKnown: boolean
}

// useMe is the signed-in person's user id; empty in single-user mode
export function useMe(): string {
  return useSession().account?.user.id ?? ''
}

// useMyProfile is the signed-in person's profile; undefined while it
// loads, null when they have none yet (their first change makes it)
export function useMyProfile(): { profile?: Profile | null; loading: boolean; missing: boolean } {
  const me = useMe()
  const q = useQuery<Profile | null>(me ? 'records.get' : undefined, { entity: EntityProfile, id: me })
  return { profile: q.loading ? undefined : (q.data ?? null), loading: q.loading && !q.error, missing: !!q.error }
}

// useMyAways is the person's away periods that have not ended, soonest first
export function useMyAways(): AwayPeriod[] {
  const me = useMe()
  const q = useQuery<{ records: AwayPeriod[] }>(me ? 'records.find' : undefined, {
    entity: EntityAway,
    filter: { field: 'user', op: 'eq', value: me },
    sort: [{ field: 'start' }],
    limit: 100,
  })
  const now = Date.now()
  return (q.data?.records ?? []).filter((a) => Date.parse(a.end) > now)
}

// useAvailability is people.availability for some people (at most 50),
// kept current as the clock and their records change; empty without the
// People app, and in a page of another tenant (a guest's channel), where it
// may not be asked
export function useAvailability(users: string[]): Record<string, Availability> {
  const elsewhere = !!useLiveTenant()
  const ids = elsewhere ? [] : [...new Set(users.filter(Boolean))].slice(0, 50)
  const q = useQuery<{ people: Availability[] }>(ids.length ? 'people.availability' : undefined, { users: ids })
  const out: Record<string, Availability> = {}
  for (const p of q.data?.people ?? []) out[p.user] = p
  return out
}

// useHolidays is the tenant's holidays (forge 26l-5) and every day off from
// today on, for two years; failed without a People app that keeps them
export function useHolidays(): { holidays: Holiday[]; days: HolidayDay[]; loading: boolean; failed: boolean } {
  const zone = useViewerZone()
  const today = dayKey(new Date(), zone)
  const q = useQuery<{ days: HolidayDay[]; holidays: Holiday[] }>('people.holidays', { from: today, to: addDays(today, 730) })
  return { holidays: q.data?.holidays ?? [], days: q.data?.days ?? [], loading: q.loading && !q.error, failed: !!q.error }
}

// sendPeople sends one of the people app's commands for the signed-in
// person (their own profile's target is their user id)
export function sendPeople(command: string, target: string, args: unknown) {
  return live.command(command, target, args)
}

// usePeopleSync keeps the viewer's zone at their profile's and, on a
// first sign-in, gives the profile this computer's zone (people.zone.set
// refuses to replace one already set elsewhere)
export function usePeopleSync() {
  const me = useMe()
  const { profile, missing } = useMyProfile()
  const asked = useRef('')
  // Present in the tenant's people.online while signed in, for cards'
  // Active now
  useEffect(() => {
    if (!me) return
    const held = live.holdPresence(OnlineObject)
    return () => held.release()
  }, [me])
  useEffect(() => {
    if (profile === undefined || missing) return
    setViewerZone(profile?.zone)
    if (!me || profile?.zone || asked.current === me) return
    asked.current = me
    live.command('people.zone.set', me, { zone: browserTimeZone() }).catch((err) => peopleLog.fromError(err).debug('the zone was not set'))
  }, [me, profile, missing])
}

// The object every signed-in window is present in, so a card can say a
// person is active now (presence keys last 30 seconds)
export const OnlineObject = 'people.online'

// useOnline is the ids of the people with a window open now; none in a page
// of another tenant (a guest's channel), whose server refuses to say
export function useOnline(enabled = true): Set<string> {
  const elsewhere = !!useLiveTenant()
  const q = useQuery<PresentUser[]>(enabled && !elsewhere ? 'live.presence' : undefined, { object: OnlineObject })
  return new Set((q.data ?? []).filter((u) => !u.actor).map((u) => String(u.userId)))
}

// The tenant's members, fetched once per tenant and shared
const membersOf = new Map<string, Promise<Member[]>>()

// useMembers is the tenant's members by name; empty when the person may
// not list them
export function useMembers(): Member[] {
  const tenant = useSession().account?.tenantId
  const [members, setMembers] = useState<Member[]>([])
  useEffect(() => {
    if (!tenant) return
    let p = membersOf.get(tenant)
    if (!p) {
      p = Tenants.members(tenant).then((r) => r.users ?? []).catch(() => [])
      membersOf.set(tenant, p)
    }
    let alive = true
    void p.then((m) => alive && setMembers(m))
    return () => {
      alive = false
    }
  }, [tenant])
  return members
}
