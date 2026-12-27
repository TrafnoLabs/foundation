// Ctrl-B, Ctrl-I and Enter in a plain text box that holds Markdown (forge
// 68z-1). Pure, so yarn test runs it.

export interface Edit {
  text: string
  start: number // the selection
  end: number
}

const starsLeft = (s: string, at: number) => /\**$/.exec(s.slice(0, at))![0].length
const starsRight = (s: string, at: number) => /^\**/.exec(s.slice(at))![0].length

// toggleMark puts ** (bold) or * (italics) around the selection, or takes it
// away; with nothing selected, around the caret, and at the end of what is
// marked it steps out, so Ctrl-B ends what Ctrl-B began.
export function toggleMark(e: Edit, mark: '**' | '*'): Edit {
  const { text } = e
  let { start, end } = e
  const n = mark.length
  const has = (stars: number) => (n === 2 ? stars >= 2 : stars % 2 === 1)
  if (start === end) {
    const left = starsLeft(text, start)
    const right = starsRight(text, start)
    if (has(right) && has(left)) return { text: text.slice(0, start - n) + text.slice(start + n), start: start - n, end: start - n }
    if (has(right) && left === 0 && opened(text.slice(0, start), mark)) return { text, start: start + n, end: start + n }
    return { text: text.slice(0, start) + mark + mark + text.slice(start), start: start + n, end: start + n }
  }
  // Marks and spaces at the edges of the selection are not what is marked
  while (start < end && /\s/.test(text[start])) start++
  while (end > start && /\s/.test(text[end - 1])) end--
  if (start === end) return e
  const inLeft = starsRight(text.slice(0, end), start)
  const inRight = starsLeft(text.slice(start), end - start)
  if (inLeft + inRight < end - start) {
    start += inLeft
    end -= inRight
  }
  if (has(starsLeft(text, start)) && has(starsRight(text, end))) {
    return { text: text.slice(0, start - n) + text.slice(start, end) + text.slice(end + n), start: start - n, end: end - n }
  }
  return { text: text.slice(0, start) + mark + text.slice(start, end) + mark + text.slice(end), start: start + n, end: end + n }
}

// opened tells whether a mark opened on the caret's line is not yet closed
function opened(before: string, mark: '**' | '*'): boolean {
  const runs = before.slice(before.lastIndexOf('\n') + 1).match(/\*+/g) ?? []
  return runs.filter((r) => (mark === '**' ? r.length >= 2 : r.length % 2 === 1)).length % 2 === 1
}

// inFence tells whether the caret is in code that ``` began and nothing has
// ended yet, where Enter is a new line rather than a sent message
export function inFence(text: string, caret: number): boolean {
  let fence = ''
  for (const line of text.slice(0, caret).split('\n')) {
    const m = /^ {0,3}(`{3,}|~{3,})(.*)$/.exec(line)
    if (!m) continue
    if (!fence) {
      if (m[1][0] === '~' || !m[2].includes('`')) fence = m[1]
    } else if (m[1].startsWith(fence) && !m[2].trim()) fence = ''
  }
  return fence !== ''
}

// placed puts pasted Markdown where the selection was: a few words among the
// words there, a list, a heading or several paragraphs on lines of their own
export function placed(text: string, start: number, end: number, markdown: string): { text: string; caret: number } {
  let before = text.slice(0, start)
  let after = text.slice(end)
  if (/\n/.test(markdown) || /^(#{1,6} |> |[-*] |\d+[.)] |```|\|)/.test(markdown)) {
    if (before.trim()) before = before.replace(/[^\S\n]*\n{0,2}$/, '\n\n')
    if (after.trim()) after = after.replace(/^\n{0,2}/, '\n\n')
  }
  return { text: before + markdown + after, caret: before.length + markdown.length }
}
