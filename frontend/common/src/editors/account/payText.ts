// Who pays for a personal tenant, in words (forge 79b-3). Kept free of React
// and the services so `node --test` runs its tests.

import type { PersonalItem, PersonalPlan } from '../../services/AppCatalog.ts'

// For who has none yet and nobody pays for
export const own = {
  title: 'A personal tenant of your own',
  text: (most: number) => `For your own notes, ideas, mail, calendar and tasks, apart from any business you work in. Up to ${most} people may be in it, whom you ask yourself. You can stop whenever you like, and keep it until the end of what you paid for.`,
}

export function money(rate: number, currency: string): string {
  const code = (currency || 'usd').toUpperCase()
  try {
    return new Intl.NumberFormat(undefined, { style: 'currency', currency: code }).format(rate)
  } catch {
    return `${rate.toFixed(2)} ${code}`
  }
}

// "$10.00 a month for 2 people"
export function cost({ rate, interval }: Pick<PersonalItem, 'rate' | 'interval'>, people: number, currency: string): string {
  return `${money(Number(rate) * people, currency)} a ${interval}${people > 1 ? ` for ${people} people` : ''}`
}

// How it stands for the caller; day writes a time as its day
export function standing(p: PersonalPlan, currency: string, day: (at: string) => string): string {
  const s = p.subscription
  const until = s?.until ? ` on ${day(s.until)}` : ''
  switch (p.by) {
    case 'elsewhere':
      return s?.ends ? `You need not pay here any more, so your subscription ends${until}. It goes on by itself if you do again.` : 'You pay nothing here: you are covered elsewhere.'
    case 'other':
      return p.payer?.ends ? `${p.payer.name} pays for you until ${p.payer.until ? day(p.payer.until) : 'their subscription ends'}. After that you can pay for yourself.` : `${p.payer?.name ?? 'Somebody'} pays for you.`
    case 'waits':
      return `You are on ${p.payer?.name ?? 'somebody'}’s bill once they pay.`
    case 'self': {
      if (!s) return ''
      if (s.unpaid) return 'Your last bill was not paid. Pay it to go on.'
      if (s.ends) {
        if (p.answer === 'yes' && p.payer) return `Your own subscription ends${until}, and ${p.payer.name} pays for you from then on.`
        if (s.unneeded) return `Nobody needs your subscription now, so it ends${until}. It goes on by itself when somebody does.`
        return `Your subscription ends${until}.`
      }
      return `You pay ${s.rate ? cost(s, s.people, currency) : 'for it'}.${s.until ? ` The next bill is${until}.` : ''}`
    }
    default:
      if (p.held) return 'Nobody pays for you, so you can read and export what is in its applications, but not change it. Pay, and everything works again as you left it.'
      if (p.freeUntil) return `Nobody pays for you. Everything works until ${day(p.freeUntil)}. After that you can read and export what is in its applications, but not change it.`
      return p.covered ? 'You pay nothing now.' : 'Nobody pays for it yet. Its applications come with the Personal plan.'
  }
}

// What becomes of it when nobody in it has been paid for in a year
export function leaving(p: PersonalPlan, day: (at: string) => string): string {
  return p.goes ? `It is deleted on ${day(p.goes)}, with everything in it, unless somebody in it is paid for before then.` : ''
}

// What somebody on the caller's offer said
export function answered({ answer, billed }: PersonalPlan['people'][number], paying: boolean): string {
  if (answer === 'no') return 'pays for themselves'
  if (answer !== 'yes') return 'has not answered yet'
  if (!billed) return 'said yes, and costs you nothing now'
  return paying ? 'on your bill' : 'said yes, on your bill once you pay'
}

// Whether the caller is shown the prices: when nobody pays for them, or they
// offered to pay for others and have not yet
export function mayPay(p: PersonalPlan): boolean {
  return !p.subscription && !p.finishing && p.pays > 0 && (p.by === '' || p.offers)
}
