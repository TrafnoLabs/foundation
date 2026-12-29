// What a mail account's move or removal is called (forge 7t), apart from
// how it is drawn, so that it can be tested.

export interface Move {
  account: string
  address: string
  from: string
  to?: string // empty for a removal
  toName: string
  state: 'moving' | 'removing' | 'back' | 'moved' | 'removed' | 'stopped' | 'failed'
  step?: 'copy' | 'finish' | 'remove'
  done: number
  total: number
  canStop?: boolean
  problem?: string
  ended?: string
}

export interface Look {
  address: string
  problem?: string // why it cannot be moved now
  stays?: string // why it cannot be removed now
  tenants: { id: string; name: string; problem?: string }[]
  messages: number
  others: number
  alone?: boolean
}

export const isOver = (m: Move): boolean => ['moved', 'removed', 'stopped', 'failed'].includes(m.state)

// confirms tells whether what was typed is the address, as the server does.
export const confirms = (typed: string, address: string): boolean => address !== '' && typed.trim().toLowerCase() === address.trim().toLowerCase()

export const counted = (n: number, one: string, many = `${one}s`): string => `${n.toLocaleString('en-US')} ${n === 1 ? one : many}`

export const goesAlong = (look: Look): string => (look.messages === 0 ? 'The account; it has no messages in Axiom.' : `${counted(look.messages, 'message')} with their attachments.`)

// inWords says how a move is doing; here tells that it came to this tenant.
export function inWords(m: Move, here = false): string {
  const to = m.toName ? ` to ${m.toName}` : ''
  const removal = !m.to
  switch (m.state) {
    case 'moving':
      if (m.step === 'finish') return `Moving ${m.address}${to}: bringing over what arrived meanwhile.`
      if (m.step === 'remove') return `${m.address} is in ${m.toName || 'the other tenant'} now. Deleting it here.`
      return `Moving ${m.address}${to}: copying its mail.`
    case 'removing':
      return `Removing ${m.address}.`
    case 'back':
      return removal ? `Stopping. ${m.address} stays.` : `Putting ${m.address} back as it was.`
    case 'moved':
      return here ? `${m.address} was moved here.` : `${m.address} was moved${to}.`
    case 'removed':
      return `${m.address} was removed from Axiom.`
    case 'stopped':
      return removal ? `${m.address} was not removed: you stopped it.` : `${m.address} was not moved: you stopped it, and it is as it was.`
    default:
      return removal ? `${m.address} was not removed.` : `${m.address} was not moved${to}.`
  }
}
