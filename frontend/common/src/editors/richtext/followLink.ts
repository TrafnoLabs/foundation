// Where a link in a document leads (forge 099-174): to a heading of the same
// document (#opening-hours, the anchor Markdown gives it), to a place in
// Axiom, or outside.

import type { EditorView } from '@tiptap/pm/view'
import { openOutside, webAddress } from '../../components/markdown/links.ts'
import { headingAnchors, headingAt } from '../markdown/links.ts'
import { headings, type Heading } from './blocks.ts'

export type OnLink = (href: string, text: string) => boolean | Promise<boolean>

type Doc = EditorView['state']['doc']

// The document's headings that a link can name, each with its link
export function linkableHeadings(doc: Doc): (Heading & { href: string })[] {
  const list = headings(doc)
  const anchors = headingAnchors(list.map((h) => h.text))
  return list.map((h, i) => ({ ...h, href: `#${anchors[i]}` })).filter((h) => h.href !== '#')
}

// The heading a link of the document names
export function linkedHeading(doc: Doc, href: string): Heading | undefined {
  if (!href.startsWith('#')) return undefined
  const list = headings(doc)
  const at = headingAt(list.map((h) => h.text), href)
  return at === undefined ? undefined : list[at]
}

// The address for what somebody typed as one: acme.com is a web page
export function typedAddress(typed: string): string {
  const url = typed.trim()
  return /^(#|[a-z][a-z0-9+.-]*:(?!\d))/i.test(url) ? url : webAddress(url) ?? url
}

// Brings a heading into view
export function showHeading(view: EditorView, heading: Heading) {
  const at = view.domAtPos(heading.pos + 1).node
  ;(at instanceof Element ? at : at.parentElement)?.scrollIntoView({ block: 'center' })
}

// Follows a link of the document in view. problem hears why one leads nowhere
export async function followLink(view: EditorView, href: string, text: string, { onLink, onHeading, problem }: {
  onLink?: OnLink
  onHeading?(heading: Heading): void
  problem?(why: string): void
}) {
  if (href.startsWith('#')) {
    const heading = linkedHeading(view.state.doc, href)
    if (!heading) return problem?.('This document has no heading that the link names. It may have been renamed or deleted.')
    onHeading?.(heading)
    return showHeading(view, heading)
  }
  if (await onLink?.(href, text)) return
  if (!openOutside(typedAddress(href))) problem?.('This link leads nowhere that can be opened.')
}
