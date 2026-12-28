import type { FileReading } from '../../services/Volume.ts'

// What a PDF's or Word file's row says of how reading it stands (forge
// 84b-3): the words, what they mean on hover, and whether reading it again
// may help
export interface ReadingSaid {
  label: string
  hint: string
  tone: 'quiet' | 'good' | 'warn'
  again?: boolean
  scan?: string // what the button that has a model read its scanned pages says
  stop?: boolean // a model is reading them
}

export function readingSaid({ state, message, pages, unread, scan }: FileReading): ReadingSaid {
  if (scan?.active && state !== 'waiting' && state !== 'reading') {
    return {
      label: `Reading page ${Math.min(scan.done + 1, scan.of)} of ${scan.of}`,
      hint: 'An AI model is reading its scanned pages. Chat can find each soon after it is read.',
      tone: 'quiet',
      stop: true,
    }
  }
  const gaveUp = scan?.message ? ` The last try ended early: ${scan.message}.` : ''
  switch (state) {
    case 'waiting':
      return { label: 'Waiting', hint: 'It will be read soon, and chat can find it then.', tone: 'quiet' }
    case 'reading':
      return { label: 'Reading', hint: 'Its text is being read. Chat can find it when that is done.', tone: 'quiet' }
    case 'ready':
      return { label: 'Ready', hint: `Chat can find and quote it${pages ? `, all ${pages === 1 ? 'of its one page' : `${pages} pages`}` : ''}.`, tone: 'good' }
    case 'partly':
      return { label: 'Partly read', hint: `Chat can find and quote it, but no text could be read on page ${unread}.${gaveUp}`, tone: 'warn', again: true, scan: 'Read the rest…' }
    case 'scan':
      return { label: 'Scanned, not searchable yet', hint: 'Its pages are pictures without text, so chat cannot find it.' + gaveUp, tone: 'warn', scan: 'Read the scan…' }
    case 'empty':
      return { label: 'No text', hint: 'There is no text in it for chat to find.', tone: 'quiet' }
    case 'locked':
      return { label: 'Locked with a password', hint: 'Replace it with a copy that opens without a password, and chat can find it.', tone: 'warn' }
    default:
      return { label: 'Could not be read', hint: message ? `Chat cannot find it: ${message}.` : 'Chat cannot find it. The file may be damaged.', tone: 'warn', again: true }
  }
}
