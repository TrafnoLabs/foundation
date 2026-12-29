// What a text field's button acts on: what is selected in the field, else what
// this user has added to it since it was saved, else its last paragraph.
export function wordsOf(saved: string, written: string, selected: string): string {
  if (selected.trim()) return selected.trim()
  const left = saved.split('\n').map((l) => l.trim())
  const added = written.split('\n').filter((l) => {
    const at = left.indexOf(l.trim())
    if (at < 0) return true
    left.splice(at, 1) // a line written a second time is an added one
    return false
  }).join('\n').trim()
  if (added) return added
  return written.trim().split(/\n\s*\n/).pop() ?? ''
}
