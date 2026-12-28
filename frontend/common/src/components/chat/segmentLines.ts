// Which lines of a file a citation names, for beside its title. What opens
// at a link of its own, a PDF and a Word file have no lines a reader sees: a
// PDF's title says its page (forge 84a-1, 84b-3).
export function segmentLines({ path, link, startLine, endLine }: { path?: string; link?: string; startLine?: number; endLine?: number }): string {
  if (!startLine || link || /\.(pdf|docx)$/i.test(path ?? '')) return ''
  return endLine && endLine !== startLine ? `L${startLine}–L${endLine}` : `L${startLine}`
}
