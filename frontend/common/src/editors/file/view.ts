// What a PDF's and a Word file's view are given and tell (forge 84c-3): the
// workbench's tab and a space's library show the same two views.

import type { ReactNode } from 'react'
import type { PresentUser } from '../../live/index.ts'
import type { FilePages } from '../../services/filePages.ts'

export interface ToolbarItem {
  title: string
  icon: ReactNode
  does: () => void
  off?: boolean
  stays?: boolean // offered for a file that cannot be shown too
}

export interface FileViewProps {
  source: FilePages
  name: string // with its extension
  place: string // what places.ts knows it by
  others?: PresentUser[] // who else has it open
  link?: (page?: number) => string // to it, or to a page of it, to copy
  actions?: readonly ToolbarItem[] // beside the view's own
  onPage?: (page: number, pages: number) => void // of a PDF, the one being read
  onSelect?: (picked: { text: string; context: string }) => void // '' when nothing is any more
}

// The words of what is selected on a page, and those around it in text
export function picked(selected: string, text: string): { text: string; context: string } {
  const flat = (s: string) => s.replace(/\s+/g, ' ').trim()
  const [words, all] = [flat(selected), flat(text)]
  const at = words ? all.indexOf(words) : -1
  return { text: words, context: at < 0 ? '' : `${all.slice(Math.max(0, at - 120), at)} … ${all.slice(at + words.length, at + words.length + 120)}` }
}

export function said(err: unknown): string {
  return err instanceof Error && err.message ? err.message : 'The file cannot be opened.'
}
