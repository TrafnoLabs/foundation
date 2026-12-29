// What Account › Tenants says of the caller's tenants (forge 79a-1). Kept
// free of React and the services so `node --test` runs its tests.

import type { Question, Side } from '../../services/Tenants.ts'

// "Ana", "Ana and Ben", "Ana, Ben and Cal"
export function listed(names: readonly string[]): string {
  return names.length < 2 ? (names[0] ?? '') : `${names.slice(0, -1).join(', ')} and ${names[names.length - 1]}`
}

// What somebody whose seat a business pays for is told, once (forge 79b-2)
export const offered = {
  title: 'Your seat includes a personal tenant of your own',
  text: 'For your own notes, ideas, mail, calendar and tasks, apart from your work. It is yours: the business that pays for your seat cannot see it, nor whether you have one. It costs you nothing while they pay for you.',
}

// A question's words, with what a yes does
export function asked(q: Question, most: number): { title: string; text: string; yes: string } {
  const others = q.people.length ? ` ${listed(q.people)} ${q.people.length > 1 ? 'are' : 'is'} in it.` : ''
  switch (q.kind) {
    case 'turn':
      return {
        title: `${q.from} wants to make ${q.tenant} their personal tenant`,
        text: `You stay in it, and everything in it and what each of you may do stays as it is. From then on nobody comes in without saying yes themselves, and at most ${most} people are in it. You can leave whenever you like.`,
        yes: 'Yes, I agree',
      }
    case 'own':
      return {
        title: `${q.from} asks you to take over ${q.tenant}`,
        text: `It becomes your personal tenant, with everything in it, and you its Owner.${others} ${q.from} stays in it until they leave.`,
        yes: 'Yes, take it over',
      }
    case 'help':
      return {
        title: `${q.from} asks to let ${q.helper === q.from ? 'them' : (q.helper ?? 'somebody')} help in ${q.tenant}`,
        text: `${q.note ? `They say: “${q.note}” ` : ''}For ${length(q.hours ?? 0)}, ${q.helper ?? 'they'} would see who is in it, its apps and how they are built, its logs and its background jobs, but no records, documents or chats. It ends by itself, and any of you can end it sooner here. Nobody comes in if you say no.`,
        yes: `Yes, for ${length(q.hours ?? 0)}`,
      }
    default:
      return {
        title: `${q.from} asks you into their personal tenant ${q.tenant}`,
        text: `${others.trim()} What you make there is seen by them, as in any tenant. You can leave whenever you like.`.trim(),
        yes: 'Yes, join',
      }
  }
}

// "3 days", "1 day", "5 hours"
export function length(hours: number): string {
  const [n, unit] = hours >= 24 && hours % 24 === 0 ? [hours / 24, 'day'] : [hours, 'hour']
  return `${n} ${unit}${n === 1 ? '' : 's'}`
}

// Whether a tenant's Owner is offered to make it their personal one: not when
// they have one, nor for a tenant of the server's own. What else stops it is
// said when they press it.
export function mayTurn(side: Side): boolean {
  return !!side.owner && !side.personal && !side.problems.some((p) => p.code === 'has_one' || p.code === 'reserved')
}

// How many more people may be asked into a personal tenant
export function room(side: Side, most: number): number {
  if (side.closesAt) return 0
  return Math.max(0, most - side.people.length - side.questions.filter((q) => q.kind === 'join' && q.state === 'waiting').length)
}

// Whom what was typed names: an address has an @, which no username has
export function whom(typed: string): { username: string } | { email: string } {
  return typed.includes('@') ? { email: typed } : { username: typed }
}

// What closing a personal tenant does, before it is pressed (forge 79a-4)
export function closing(side: Side, others: readonly string[]): { title: string; text: string; action: string } {
  const after = 'You can bring it back for 60 days after that; then everything in it is removed for good.'
  if (!others.length) return { title: `Close ${side.name}?`, action: 'Close it', text: `It closes at once. ${after}` }
  const many = others.length > 1
  return {
    title: `Close ${side.name} in 14 days?`,
    action: `Close it and tell ${listed(others)}`,
    text: `${listed(others)} ${many ? 'are' : 'is'} in it too and ${many ? 'are' : 'is'} told now. Until then they can take their things or leave, you can still hand it over, and you can change your mind. On that day ${many ? 'each of them gets' : 'they get'} a copy of what they made, and it closes. ${after}`,
  }
}

// Why the caller cannot leave a tenant now, or undefined
export function whyStay(side: Side, current: string): string | undefined {
  return side.cannotLeave || (side.id === current ? 'Switch to another tenant first' : undefined)
}
