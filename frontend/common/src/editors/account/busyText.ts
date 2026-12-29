import type { BusyBusiness, BusyCalendar } from '../../services/BusyTimes.ts'
import { listed } from './personal.ts'

// Whose times a business sees, by the names of the calendars still there
export function shownBy(b: BusyBusiness, calendars: BusyCalendar[]): string {
  const names = calendars.filter((c) => b.calendars.includes(c.id)).map((c) => c.name)
  if (!names.length) return 'It does not see when you are busy here.'
  return `It sees when you are busy by ${listed(names)}.`
}
