// Which field a handler asked to put the cursor in (the focus action, forge
// 099-051): its editor may not be on the page yet, so the request waits for
// it for a while. One request at a time, the last one. With insert, that text
// goes in at the cursor (forge 7r-1).

const waitMs = 10_000

type Take = (insert?: string) => void

let wanted: { key: string; insert?: string; until: number } | undefined
const editors = new Map<string, Set<Take>>()

export const fieldKey = (entity: string, id: string, field: string) => `${entity}/${id}/${field}`

export function focusField(key: string, now = Date.now(), insert?: string) {
  const shown = editors.get(key)
  if (shown?.size) {
    wanted = undefined
    // The one shown last, when two tabs show it
    ;[...shown].at(-1)!(insert)
  } else wanted = { key, insert, until: now + waitMs }
}

// onFocusField has focus called when the field is asked for, at once if it
// already was. Called once the editor can be typed in; gives its removal.
export function onFocusField(key: string, focus: Take, now = Date.now()): () => void {
  const shown = editors.get(key) ?? new Set()
  shown.add(focus)
  editors.set(key, shown)
  if (wanted?.key === key) {
    const { insert, until } = wanted
    wanted = undefined
    if (now < until) focus(insert)
  }
  return () => {
    shown.delete(focus)
    if (!shown.size && editors.get(key) === shown) editors.delete(key)
  }
}

// insertion is where text goes in and what goes in: at the person's cursor or
// over their selection, or at the end when they put it nowhere. Text of
// several lines starts on a paragraph of its own.
export function insertion(doc: string, at: { from: number; to: number } | undefined, text: string): { from: number; to: number; insert: string } {
  const { from, to } = at ?? { from: doc.length, to: doc.length }
  const before = doc.slice(0, from)
  if (!text.includes('\n') || before.trim() === '' || before.endsWith('\n\n')) return { from, to, insert: text }
  return { from, to, insert: (before.endsWith('\n') ? '\n' : '\n\n') + text }
}
