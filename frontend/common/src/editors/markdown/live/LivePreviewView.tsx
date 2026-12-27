import { useEffect, useRef, useState, useSyncExternalStore } from 'react'
import { defaultKeymap, indentWithTab } from '@codemirror/commands'
import { markdown, markdownLanguage } from '@codemirror/lang-markdown'
import { languages } from '@codemirror/language-data'
import { Compartment, EditorSelection, EditorState } from '@codemirror/state'
import { EditorView, keymap } from '@codemirror/view'
import { Box, useTheme } from '@mui/material'
import { yCollab, yUndoManagerKeymap } from 'y-codemirror.next'
import * as Y from 'yjs'
import type { CollabSession } from '../collab/CollabSession.ts'
import { useCollabState } from '../collab/useCollabSession.ts'
import { hasReveal, subscribeReveals, takeReveal } from '../reveal.ts'
import { emojiShortcodes } from '../../../emoji/codemirror.ts'
import { openOutside } from '../../../components/markdown/links.ts'
import { guideLines } from '../guides.ts'
import { hiddenLines } from './hiddenLines.ts'
import { livePreview } from './livePreview.ts'
import type { PictureOf } from './pictures.ts'
import { onTableSelection } from './tables.ts'
import { obsidianTheme } from './obsidianTheme.ts'
import { Tag, WikiLink } from './obsidianSyntax.ts'

interface Props {
  session: CollabSession
  onLink?: (href: string) => boolean
  picture?: PictureOf
  hidden?: readonly string[]
}

// Obsidian-style Live Preview in CodeMirror 6, bound to the session's shared
// text. onLink hears a followed link first (a plain click where the file is
// read only, else Ctrl/Cmd-click), and returns true when it opened it. picture
// finds the pictures beside the file; hidden are guides whose lines of an
// index page are left out.
function LivePreviewView({ session, onLink, picture, hidden }: Props) {
  const theme = useTheme()
  const state = useCollabState(session)
  const parent = useRef<HTMLDivElement>(null)
  const [compartments] = useState(() => ({ theme: new Compartment(), readOnly: new Compartment(), hidden: new Compartment() }))
  const [view, setView] = useState<EditorView>()
  const closed = state.status === 'closed' || state.readOnly
  const links = useRef({ onLink, picture, closed })
  useEffect(() => {
    links.current = { onLink, picture, closed }
  })

  useEffect(() => {
    if (!parent.current) return
    const created = new EditorView({
      parent: parent.current,
      state: EditorState.create({
        doc: session.ytext.toString(),
        extensions: [
          emojiShortcodes(),
          keymap.of([...yUndoManagerKeymap, ...defaultKeymap, indentWithTab]),
          markdown({ base: markdownLanguage, codeLanguages: languages, extensions: [WikiLink, Tag] }),
          yCollab(session.ytext, session.awareness, { undoManager: new Y.UndoManager(session.ytext) }),
          livePreview({
            onLink: (href, modified) => {
              if (!modified && !links.current.closed) return false
              if (links.current.onLink?.(href)) return true
              if (modified) return false // livePreview opens it
              openOutside(href)
              return true
            },
            picture: (url) => links.current.picture?.(url),
          }),
          EditorView.lineWrapping,
          EditorView.updateListener.of((u) => {
            if (!u.selectionSet && !u.docChanged) return
            const { from, to, empty } = u.state.selection.main
            session.setSelection(empty ? undefined : [u.state.doc.lineAt(from).number, u.state.doc.lineAt(to).number])
          }),
          onTableSelection((from, to) => {
            const { doc } = created.state
            session.setSelection([doc.lineAt(from).number, doc.lineAt(to).number])
          }),
          compartments.theme.of([]),
          compartments.readOnly.of([]),
          compartments.hidden.of([]),
        ],
      }),
    })
    setView(created)
    return () => {
      created.destroy()
      setView(undefined)
    }
  }, [session, compartments])

  useEffect(() => {
    view?.dispatch({ effects: compartments.theme.reconfigure(obsidianTheme(theme)) })
  }, [view, theme, compartments])

  // A citation asked for some lines: select them once the document is here
  const revealWaiting = useSyncExternalStore(subscribeReveals, () => hasReveal(session.fileId))
  useEffect(() => {
    if (!view || !state.loaded || !revealWaiting) return
    const reveal = takeReveal(session.fileId)
    if (!reveal) return
    const doc = view.state.doc
    const from = doc.line(Math.min(reveal.from, doc.lines)).from
    const to = doc.line(Math.min(reveal.to, doc.lines)).to
    view.dispatch({ selection: EditorSelection.range(from, to), effects: EditorView.scrollIntoView(from, { y: 'center' }) })
    view.focus()
  }, [view, state.loaded, revealWaiting, session])

  useEffect(() => {
    view?.dispatch({
      effects: compartments.readOnly.reconfigure(closed ? [EditorState.readOnly.of(true), EditorView.editable.of(false)] : []),
    })
  }, [view, closed, compartments])

  useEffect(() => {
    view?.dispatch({ effects: compartments.hidden.reconfigure(hidden?.length ? hiddenLines((lines) => guideLines(lines, hidden)) : []) })
  }, [view, hidden, compartments])

  return <Box ref={parent} sx={{ height: '100%' }} />
}

export default LivePreviewView
