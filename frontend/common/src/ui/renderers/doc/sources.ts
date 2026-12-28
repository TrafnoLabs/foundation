// The cited segments a page is given (chat.sources, mui.markdown's
// citations), read defensively and by number.

export interface Source {
  number: number
  sourceId?: string
  key?: string
  title: string
  snippet?: string
  location: { volumeId?: string; path?: string; startLine?: number; endLine?: number; page?: number; entryId?: string; owner?: string; link?: string }
}

const str = (v: unknown) => (v === undefined || v === null ? '' : String(v))
const num = (v: unknown) => (typeof v === 'number' ? v : Number(v) || 0)

export function sourcesOf(v: unknown): Source[] {
  if (!Array.isArray(v)) return []
  return v
    .filter((s): s is Record<string, unknown> => !!s && typeof s === 'object')
    .map((s) => {
      const loc = (s.location && typeof s.location === 'object' ? s.location : {}) as Record<string, unknown>
      return {
        number: num(s.number),
        sourceId: str(s.sourceId),
        key: str(s.key),
        title: str(s.title) || str(loc.path) || 'Untitled',
        snippet: str(s.snippet),
        location: {
          volumeId: str(loc.volumeId) || undefined,
          path: str(loc.path) || undefined,
          startLine: num(loc.startLine) || undefined,
          endLine: num(loc.endLine) || undefined,
          page: num(loc.page) || undefined,
          entryId: str(loc.entryId) && str(loc.entryId) !== '0' ? str(loc.entryId) : undefined,
          owner: str(loc.owner) || undefined,
          link: str(loc.link) || undefined,
        },
      }
    })
    .sort((a, b) => a.number - b.number)
}
