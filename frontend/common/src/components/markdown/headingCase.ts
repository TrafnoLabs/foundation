// A heading typed all in capitals is shown in mixed case (forge 099-139):
// capitals are hard to read in a script such as Great Vibes. Only what is
// drawn changes, never the text. A heading with a small letter in it is the
// writer's own choice, and stays as it was typed. Free of React, so yarn test
// runs it.

export interface Range {
  from: number
  to: number
}

const small = new Set('a an and as at but by for from in into nor of on or per the to via vs with'.split(' '))

// Abbreviations with a vowel; one without needs no listing
const kept = new Set('AI API APIS AWS CEO CFO CIO COO CTO CPU EU EULA FAQ FAQS GPU GUI HR IDE ID IDS IP IPO IOS ISO JSON KPI KPIS LLC MCP NDA OAUTH OK PO POS QA RAM ROI SAAS SAML SEO SKU SKUS SLA SOC SSO SQL UAT UI UK URI URL URLS USA USB USD UTC UTM UX VAT YAML YC'.split(' '))

function abbreviation(word: string): boolean {
  if (/\p{N}/u.test(word) || kept.has(word)) return true
  if (!/^[A-Z]{2,}$/.test(word)) return false
  return !/[AEIOUY]/.test(word) || /^[IVX]+$/.test(word) // CRM, and part IV
}

// The letters of a heading's text to draw as small ones; none when it is not
// all in capitals
export function loweredRanges(text: string): Range[] {
  if (/\p{Ll}/u.test(text)) return []
  const out: Range[] = []
  let begins = true // the first word, and one after a colon or a full stop
  let end = 0
  for (const m of text.matchAll(/[\p{L}\p{N}][\p{L}\p{M}\p{N}'’]*/gu)) {
    const word = m[0]
    if (/[:.!?]\s+$/.test(text.slice(end, m.index))) begins = true
    end = m.index + word.length
    if (!abbreviation(word)) {
      const first = !begins && small.has(word.toLowerCase()) ? 0 : (word.codePointAt(0) ?? 0) > 0xffff ? 2 : 1
      if (first < word.length && /\p{Lu}/u.test(word.slice(first))) out.push({ from: m.index + first, to: end })
    }
    begins = false
  }
  return out
}

// The same for a text in pieces, such as a heading with a bold word in it
export function mixedCase(pieces: string[]): string[] {
  const ranges = loweredRanges(pieces.join(''))
  if (ranges.length === 0) return pieces
  let at = 0
  return pieces.map((piece) => {
    const start = at
    at += piece.length
    let out = ''
    let done = 0
    for (const r of ranges) {
      const from = Math.max(r.from - start, done)
      const to = Math.min(r.to - start, piece.length)
      if (from >= to) continue
      out += piece.slice(done, from) + piece.slice(from, to).toLowerCase()
      done = to
    }
    return out + piece.slice(done)
  })
}
