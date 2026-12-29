// A tenant's seats and what one more costs, in words (forge 79b-1).

import type { SeatPrice } from '../../services/AppCatalog.ts'
import type { TenantSeats } from '../../services/Tenants.ts'

const seats = (n: number) => (n === 1 ? 'seat' : 'seats')

// What a business is told of personal tenants, and all it is told (forge 79b-2)
export const personalLine = 'Each paid seat includes a personal tenant of that person’s own. It is theirs: nothing here says who has one or what is in it.'

// How many of a tenant's seats are taken
export function takenLine({ total, taken }: TenantSeats): string {
  if (!total) return 'The subscription that pays for the people here has ended. Everybody who is in stays, and nobody new comes in until it is paid again.'
  if (taken > total) return `${taken} members and ${total} ${seats(total)}. Everybody stays; nobody new comes in until there is a seat for them.`
  if (taken === total) return total === 1 ? 'The one seat is taken.' : `All ${total} seats are taken.`
  return `${taken} of ${total} seats taken.`
}

function money(rate: number, currency: string): string {
  const code = (currency || 'usd').toUpperCase()
  try {
    return new Intl.NumberFormat(undefined, { style: 'currency', currency: code }).format(rate)
  } catch {
    return `${rate.toFixed(2)} ${code}`
  }
}

// What one more costs and when it is paid; day writes a time as its day
export function priceLine(p: SeatPrice, day: (at: string) => string): string {
  const each = (off: number) => `${money((Number(p.rate) * (100 - off)) / 100, p.currency ?? '')} a ${p.interval}`
  const off = p.discountOff ?? 0
  const price = off ? `${each(off)} ${p.discountUntil ? `until ${day(p.discountUntil)}, then ${each(0)}` : `with your ${off}% off`}` : each(0)
  if (p.link) return `One more seat costs ${price}. It is a subscription of its own, which you pay on the next page.`
  if (p.trial) return `One more seat costs ${price}, once your trial ends.`
  return `One more seat costs ${price}. The rest of this ${p.interval} is added to your next bill.`
}
