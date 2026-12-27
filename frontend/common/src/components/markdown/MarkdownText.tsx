import { useEffect, useRef, useState } from 'react'
import { markdown, markdownLanguage } from '@codemirror/lang-markdown'
import { languages } from '@codemirror/language-data'
import { Compartment, EditorState, Prec, StateEffect, StateField } from '@codemirror/state'
import { Decoration, EditorView, type DecorationSet } from '@codemirror/view'
import { alpha, Box, useTheme } from '@mui/material'
import { headingLine } from '../../editors/markdown/links.ts'
import { livePreview } from '../../editors/markdown/live/livePreview.ts'
import { type PictureOf, refreshPictures } from '../../editors/markdown/live/pictures.ts'
import { tableMarks, tablePos } from '../../editors/markdown/live/tables.ts'
import { Tag, WikiLink } from '../../editors/markdown/live/obsidianSyntax.ts'
import { obsidianTheme } from '../../editors/markdown/live/obsidianTheme.ts'
import { citationChips, markCitations, type Citations } from './citations.ts'
import { findPassage } from './passage.ts'

// Read-only markdown rendered by Live Preview's renderer, so code blocks,
// links and callouts look as they do in the Markdown editor. Text that grows
// (a streaming reply) is appended rather than replaced. With citations, a
// valid [n] is a chip that calls onCite(n). onLink hears a click on a link
// first, and returns true when it followed it. highlight marks a passage
// (its exact text; the occurrence nearest line wins) and scrolls to it
// (forge 68t-1); onSelectText hears the Markdown of what is selected, with
// the words around it, or '' when the selection is cleared. picture says
// where a relative picture of the text is (forge 170j-11); without it, or when
// it knows none, the picture's description stands in its place. A link to a
// heading of the text goes there; start hears each new text, and gives the
// line (from 1) it is shown from, if any (forge 170j-13).
export interface SelectedText {
  text: string
  context: string
}

const setPassage = StateEffect.define<{ from: number; to: number } | null>()
const passageMark = Decoration.mark({ class: 'cm-quoted-passage' })
const passageField = StateField.define<DecorationSet>({
  create: () => Decoration.none,
  update(deco, tr) {
    deco = deco.map(tr.changes)
    for (const e of tr.effects) if (e.is(setPassage)) deco = e.value && e.value.to > e.value.from ? Decoration.set([passageMark.range(e.value.from, e.value.to)]) : Decoration.none
    return deco
  },
  provide: (f) => [EditorView.decorations.from(f), tableMarks.of((state) => state.field(f))],
})

function decoded(anchor: string): string {
  try {
    return decodeURIComponent(anchor)
  } catch {
    return anchor
  }
}

// A line at the top of what scrolls it; the first with what is above the text
function showFrom(view: EditorView, line: number) {
  const { from } = view.state.doc.line(Math.min(line, view.state.doc.lines))
  view.dispatch({ effects: EditorView.scrollIntoView(from, { y: 'start', yMargin: line === 1 ? 240 : 16 }) })
}

function MarkdownText({ text, citations, onLink, highlight, onSelectText, picture, start }: {
  text: string
  citations?: Citations
  onLink?: (url: string) => boolean
  highlight?: { text: string; line?: number }
  onSelectText?: (s: SelectedText) => void
  picture?: PictureOf
  start?: (text: string) => number | undefined
}) {
  const theme = useTheme()
  const parent = useRef<HTMLDivElement>(null)
  const [themeCompartment] = useState(() => new Compartment())
  const [view, setView] = useState<EditorView>()
  const cites = useRef(citations)
  const links = useRef(onLink)
  const pictures = useRef(picture)
  const starts = useRef(start)
  useEffect(() => {
    cites.current = citations
    links.current = onLink
    pictures.current = picture
    starts.current = start
  })

  useEffect(() => {
    if (!parent.current) return
    const follow = (url: string): boolean => {
      if (links.current?.(url)) return true
      const line = url.startsWith('#') ? headingLine(created.state.doc.toString(), decoded(url.slice(1))) : undefined
      if (line) showFrom(created, line)
      return line !== undefined
    }
    const created: EditorView = new EditorView({
      parent: parent.current,
      state: EditorState.create({
        extensions: [
          markdown({ base: markdownLanguage, codeLanguages: languages, extensions: [WikiLink, Tag] }),
          livePreview({ revealSelection: false, onLink: follow, picture: (url) => pictures.current?.(url) }),
          EditorView.lineWrapping,
          EditorState.readOnly.of(true),
          EditorView.editable.of(false),
          themeCompartment.of([]),
          citationChips(() => cites.current ?? { titles: [], onCite: () => {} }),
          passageField,
          // Sized by its text and laid out by the transcript, unlike the editor
          Prec.highest(
            EditorView.theme({
              '&': { height: 'auto', backgroundColor: 'transparent' },
              '.cm-content': { maxWidth: 'none', margin: 0, padding: 0 },
              '.cm-line': { padding: 0 },
              '.cm-lp-table': { padding: '0.5em 0' },
              '.cm-quoted-passage': { backgroundColor: 'var(--quote-bg)', borderRadius: '2px' },
            }),
          ),
        ],
      }),
    })
    setView(created)
    return () => {
      created.destroy()
      setView(undefined)
    }
  }, [themeCompartment])

  useEffect(() => {
    view?.dispatch({ effects: themeCompartment.reconfigure(obsidianTheme(theme)) })
  }, [view, theme, themeCompartment])

  const shown = citations ? markCitations(text, citations.titles.length) : text
  useEffect(() => {
    if (!view) return
    const text = shown
    const current = view.state.doc.toString()
    if (current === text) return
    view.dispatch(
      text.startsWith(current)
        ? { changes: { from: current.length, insert: text.slice(current.length) } }
        : { changes: { from: 0, to: current.length, insert: text } },
    )
    const line = starts.current?.(text)
    if (line) showFrom(view, line)
  }, [view, shown])

  useEffect(() => {
    view?.dispatch({ effects: refreshPictures.of(null) })
  }, [view, picture])

  const passage = highlight?.text ?? ''
  const passageLine = highlight?.line
  useEffect(() => {
    if (!view) return
    const at = findPassage(view.state.doc.toString(), passage, passageLine)
    view.dispatch({ effects: at ? [setPassage.of(at), EditorView.scrollIntoView(at.from, { y: 'center' })] : [setPassage.of(null)] })
  }, [view, passage, passageLine, shown])

  // The selection, read from the page's (the view is not editable)
  const selecting = useRef(onSelectText)
  useEffect(() => {
    selecting.current = onSelectText
  })
  const lastSelected = useRef('')
  const readSelection = () => {
    if (!view || !selecting.current) return
    const sel = window.getSelection()
    let picked = ''
    let context = ''
    if (sel && sel.rangeCount > 0 && !sel.isCollapsed && view.dom.contains(sel.anchorNode) && view.dom.contains(sel.focusNode)) {
      try {
        const at = (node: Node, offset: number) => tablePos(view, node, offset) ?? view.posAtDOM(node, offset)
        const a = at(sel.anchorNode!, sel.anchorOffset)
        const b = at(sel.focusNode!, sel.focusOffset)
        const from = Math.min(a, b)
        const to = Math.max(a, b)
        const doc = view.state.doc
        picked = doc.sliceString(from, to).trim()
        context = doc.sliceString(Math.max(0, from - 120), from) + ' … ' + doc.sliceString(to, Math.min(doc.length, to + 120))
      } catch {
        picked = ''
      }
    }
    if (picked === lastSelected.current) return
    lastSelected.current = picked
    selecting.current({ text: picked, context: picked ? context : '' })
  }

  return (
    <Box
      ref={parent}
      onMouseUp={onSelectText ? readSelection : undefined}
      onKeyUp={onSelectText ? readSelection : undefined}
      onTouchEnd={onSelectText ? () => setTimeout(readSelection, 300) : undefined}
      sx={{
        '--quote-bg': alpha(theme.palette.warning.main, 0.3),
        '& .cm-editor.cm-focused': { outline: 'none' },
        '--cite-color': theme.palette.primary.main,
        '--cite-bg': alpha(theme.palette.primary.main, 0.12),
      }}
    />
  )
}

export default MarkdownText
