// What a citation was given for: the words of the reply just before its
// [n], as far back as the sentence or the citation before it. The file it
// opens uses them to mark the sentence that says so (forge 84c-1).

const MAX = 400
const cite = /⟦\d{1,3}⟧/g

// text is as MarkdownText shows it, each citation as ⟦n⟧, and at is where
// the citation begins
export function claimBefore(text: string, at: number): string {
  let block = text.slice(Math.max(0, at - 4 * MAX), at)
  block = block.slice(Math.max(block.lastIndexOf('\n\n') + 1, block.search(/\n[ \t]*(?:[-*+]|\d+[.)]|>|#+)[ \t][^\n]*$/) + 1, 0))
  block = block.replace(/(?:\s*⟦\d{1,3}⟧)+\s*$/, '') // the citations beside this one were given for the same
  const ends = [0]
  for (const m of block.matchAll(/[.!?]["')\]”’*_]*(?:⟦\d{1,3}⟧)*\s+(?=[^a-z\s])/g)) ends.push(m.index + m[0].length)
  const sentence = plain(block.slice(ends.at(-1)))
  // A sentence with a citation inside: what came after that one, when it says something
  const since = plain(block.slice(Math.max(ends.at(-1) ?? 0, block.lastIndexOf('⟧') + 1)))
  return (since.split(' ').length > 3 ? since : sentence).slice(-MAX)
}

// A short answer says little of what it answers: "Ninety days [1]." is
// looked for with the question's words too (forge 84d-1).
export function claimFor(question: string, claim: string | undefined): string | undefined {
  if (!claim || claim.split(/\s+/).length > 7) return claim
  return `${plain(question).slice(0, MAX / 2)} ${claim}`.trim()
}

function plain(text: string): string {
  return text
    .replace(cite, ' ')
    .replace(/^[ \t]*(?:[-*+]|\d+[.)]|>+|#+)[ \t]+/gm, '')
    .replace(/!?\[([^\]]*)\]\([^)]*\)/g, '$1')
    .replace(/[*`~]+|(?<!\w)_+|_+(?!\w)/g, '')
    .replace(/\s+/g, ' ')
    .trim()
}

// The claim of a citation in a table: its row
export function claimOfRow(chip: Element): string | undefined {
  const row = chip.closest('tr')
  if (!row) return undefined
  const copy = row.cloneNode(true) as Element
  for (const c of copy.querySelectorAll('.cm-citation')) c.remove()
  return Array.from(copy.children, (c) => c.textContent?.trim()).filter(Boolean).join(' ').slice(0, MAX)
}
