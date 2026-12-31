// What of a text was looked for (forge 81a-8): the text in parts, those that
// are one of the words apart from what is between them.

export interface Part {
  text: string
  marked: boolean
}

const wordChar = /[\p{L}\p{N}]/u

export function markParts(text: string, words: unknown): Part[] {
  const wanted = (Array.isArray(words) ? words : []).filter((w): w is string => typeof w === 'string' && w !== '').sort((a, b) => b.length - a.length)
  const out: Part[] = []
  let plain = ''
  const flush = () => {
    if (plain) out.push({ text: plain, marked: false })
    plain = ''
  }
  for (let i = 0; i < text.length; ) {
    // A word is marked where it stands by itself, never inside another
    const found = wanted.find((w) => text.startsWith(w, i) && !(wordChar.test(w[0]) && wordChar.test(text[i - 1] ?? '')) && !(wordChar.test(w[w.length - 1]) && wordChar.test(text[i + w.length] ?? '')))
      ?? wanted.find((w) => !/\s/.test(w) && /[\u3040-\u30ff\u3400-\u9fff\u0e00-\u0e7f]/.test(w) && text.startsWith(w, i)) // written without spaces
    if (found) {
      flush()
      out.push({ text: found, marked: true })
      i += found.length
    } else {
      plain += text[i++]
    }
  }
  flush()
  return out
}
