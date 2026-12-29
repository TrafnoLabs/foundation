// Adding PDF and Word files to a Volume (forge 84b-2), apart from React so it
// is tested with node --test: what a file will be called, and whether that
// name is taken, known before it is sent. The server decides both again.

export interface Named {
  name: string
  type: string
}

const MAX_NAME = 200 // bytes, as volumeservice.CleanName
const RESERVED = /^(con|prn|aux|nul|com[1-9]|lpt[1-9])$/i
const bytes = new TextEncoder()

export const OLD_WORD = 'This is an old Word file: open it in Word, save it as .docx, and add that.'
export const OTHER_KIND = 'Only PDF and Word files are kept here: save it as a PDF or as .docx and add that.'

// kindOf is a file's type by its ending, or why it is not taken
export function kindOf(name: string): { type?: string; refused?: string } {
  const end = name.toLowerCase()
  if (end.endsWith('.pdf')) return { type: 'pdf' }
  if (end.endsWith('.docx')) return { type: 'word' }
  if (/\.(doc|dot|docm)$/.test(end)) return { refused: OLD_WORD }
  return { refused: OTHER_KIND }
}

// cleanName mirrors volumeservice.CleanName, tested with the same table
export function cleanName(name: string): Named | undefined {
  const { type } = kindOf(name)
  if (!type || /[/\\]/.test(name) || name.startsWith('.')) return undefined
  const base = cleanBase(name.slice(0, name.lastIndexOf('.')))
  return base === undefined ? undefined : { name: base, type }
}

// cleanBase is a name without its ending, as a Volume may hold it
export function cleanBase(text: string): string | undefined {
  const runes = [...text.trim()]
  let base = ''
  runes.forEach((r, i) => {
    // eslint-disable-next-line no-control-regex
    if (/[\u0000-\u001f\u007f\ufffd]/.test(r)) return
    if (!':*?"<>|.'.includes(r)) base += r
    else if (i + 1 < runes.length && runes[i + 1] !== ' ') base += '-'
  })
  base = base.trim()
  while (bytes.encode(base).length > MAX_NAME) base = [...base].slice(0, -1).join('').trim()
  return !base || RESERVED.test(base) ? undefined : base
}

// taken tells whether a folder already holds a file of that name
export function taken(name: string, listed: readonly Named[]): boolean {
  const clean = cleanName(name)
  return !!clean && listed.some((f) => f.name === clean.name && f.type === clean.type)
}

// refusal is why a file is not taken at all, known without sending it
export function refusal(file: { name: string; size: number }, maxFile: number | undefined): string | undefined {
  const { refused } = kindOf(file.name)
  if (refused) return refused
  if (file.size === 0) return 'The file is empty.'
  if (maxFile && file.size > maxFile) return `The file is larger than the ${Math.floor(maxFile / (1 << 20))} MB a Library takes.`
  if (!cleanName(file.name)) return 'This cannot be a file’s name here: rename it and add it again.'
  return undefined
}
