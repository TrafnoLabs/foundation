// Which addresses a link in someone's text may open: a web page, a mail, a
// phone number, or a place in Axiom; never javascript:, data: or a scheme
// nobody asked about (forge 68z-1).

export function safeHref(href: string): string | undefined {
  const url = href.trim()
  // A browser drops control characters inside a scheme, so "java\nscript:" is one
  // oxlint-disable-next-line no-control-regex
  if (/[\u0000-\u0020\u007f]/.test(url)) return undefined
  return /^(https?:\/\/[^/]|mailto:|tel:|workbench:)/i.test(url) ? url : undefined
}

// The web address a url field's value stands for (forge 099-086): itself, or
// with https:// in front when somebody typed only acme.com/about; undefined
// for anything else, which is then shown as plain text with nothing to press
export function webAddress(value: unknown): string | undefined {
  const text = typeof value === 'string' ? value.trim() : ''
  if (/^https?:\/\//i.test(text)) return safeHref(text)
  return /^[a-z0-9-]+(\.[a-z0-9-]+)+(:\d+)?([/?#]|$)/i.test(text) ? safeHref(`https://${text}`) : undefined
}

// openOutside opens a safe address outside Axiom in a tab of its own that
// knows nothing of this one; false when it is no such address
export function openOutside(href: string): boolean {
  const url = safeHref(href)
  if (!url || /^workbench:/i.test(url)) return false
  window.open(url, '_blank', 'noopener,noreferrer')
  return true
}
