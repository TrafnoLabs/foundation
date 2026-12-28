// Where a row, a column or a sheet stands: a text that sorts between its
// neighbours', so two people inserting at one place at once both keep what
// they inserted. A run inserted together begins with a few letters of its
// own, so that two runs at one place stand one after the other and do not
// mix. Text is compared as code units, never by a language's rules.

const digits = '0123456789ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz'
const base = digits.length

const at = (s: string, i: number) => (i < s.length ? digits.indexOf(s[i]) : 0)

// A text after a (or the start) and before b (or the end) which b does not
// begin with, so that anything written after it still sorts before b
export function between(a: string, b?: string): string {
  let out = ''
  let open = b === undefined
  for (let i = 0; ; i++) {
    const low = at(a, i)
    const high = open ? base : at(b!, i)
    if (high - low > 1) return out + digits[low + Math.floor((high - low) / 2)]
    out += digits[low]
    if (high > low) open = true
    if (i > 10_000) throw new Error('no room between two positions')
  }
}

// n positions in order after a and before b
export function run(n: number, a: string, b?: string, random: () => number = Math.random): string[] {
  let lead = between(a, b)
  for (let i = 0; i < 3; i++) lead += digits[Math.floor(random() * base)]
  let width = 1
  while (base ** width < n + 1) width++
  const out: string[] = []
  for (let i = 1; i <= n; i++) {
    let tail = ''
    for (let v = i, w = 0; w < width; w++, v = Math.floor(v / base)) tail = digits[v % base] + tail
    // the last digit is never 0, or nothing would fit before it
    out.push(lead + tail + 'V')
  }
  return out
}

export function byRank(a: { rank: string; id: string }, b: { rank: string; id: string }): number {
  if (a.rank !== b.rank) return a.rank < b.rank ? -1 : 1
  return a.id < b.id ? -1 : a.id > b.id ? 1 : 0
}
