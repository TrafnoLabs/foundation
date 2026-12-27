// What a paste brings, as Markdown when it was copied with formatting
// (forge 099-083); undefined when its bare text says as much. The document
// made to read it is never shown: nothing in it runs or is fetched.

import { markdownOfHtml } from '../markdown/pastedHtml.ts'

const MAX = 2_000_000 // characters of HTML, past which the bare text will do

export function pastedMarkdown(data: DataTransfer): string | undefined {
  const html = data.getData('text/html')
  if (!html || html.length > MAX) return undefined
  return markdownOfHtml(new DOMParser().parseFromString(html, 'text/html').body)
}
