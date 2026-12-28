// A Word file to read (forge 84c-3): what the server read in it, drawn as
// the rich-text editor draws a document. From a citation it opens at the
// passage, marked, with the sentence that says what was claimed marked more
// when it is clear which that is.

import { useCallback, useEffect, useMemo, useRef, useState } from 'react'
import { alpha, Alert, Box, CircularProgress, Snackbar, Stack } from '@mui/material'
import { useEditor } from '@tiptap/react'
import { openOutside } from '../../components/markdown/links.ts'
import { log } from '../../logging/index.ts'
import type { ReadDocumentResponse } from '../../services/Volume.ts'
import { useFormFactor } from '../../ui/formFactor.ts'
import { currentRegistry } from '../../workbench/currentRegistry.ts'
import { openWorkbenchLink } from '../../workbench/links.ts'
import { headings, textBlocks } from '../richtext/blocks.ts'
import { contentSx } from '../richtext/contentSx.ts'
import { baseExtensions } from '../richtext/extensions.ts'
import { findInBlocks, nextMatch, type Range } from '../richtext/find.ts'
import { FindHighlight, findKey } from '../richtext/findHighlight.ts'
import { StableEditorContent } from '../richtext/StableEditorContent.tsx'
import { defaultStyles } from '../richtext/styles.ts'
import Contents from './Contents.tsx'
import { copyLink } from './copyLink.tsx'
import FileToolbar from './FileToolbar.tsx'
import FindBar, { type Found } from './FindBar.tsx'
import { strength } from './PageView.tsx'
import { markedKey, PassageMarks, type Marked } from './passageMarks.ts'
import { onPlace, takePlace, type Passage } from './places.ts'
import { whereSaid } from './said.ts'
import Unopened from './Unopened.tsx'
import { picked, said, type FileViewProps } from './view.ts'

const MOST = 500 // places found that are marked

function WordView({ source, name, place: id, others = [], link, actions = [], onSelect }: FileViewProps) {
  const phone = useFormFactor() === 'phone'
  const [read, setRead] = useState<ReadDocumentResponse>()
  const [problem, setProblem] = useState<string>()
  const [finding, setFinding] = useState(0) // 0 closed; each press of Find is one more
  const [found, setFound] = useState<Found<Range>>()
  const [contents, setContents] = useState(false)
  const [here, setHere] = useState(-1)
  const [note, setNote] = useState<string>()
  const [scroller, setScroller] = useState<HTMLDivElement | null>(null)

  const open = useCallback(() => {
    source.readDocument()
      .then((r) => {
        setProblem(undefined)
        setFound(undefined)
        setRead(r)
      })
      .catch((err: unknown) => {
        log.In('kb').fromError(err).With('path', id).warn('cannot open the file')
        setProblem(said(err))
      })
  }, [source, id])
  useEffect(open, [open])

  const editor = useEditor({
    extensions: [...baseExtensions(), FindHighlight, PassageMarks],
    editable: false,
    content: read?.doc,
    editorProps: { attributes: { 'aria-label': name, role: 'document' } },
  }, [read])
  const outline = useMemo(() => (editor && read ? headings(editor.state.doc).filter((h) => h.text.trim()) : []), [editor, read])

  // A place of the document, brought a quarter down the screen
  const show = useCallback((pos: number) => {
    if (!editor || editor.isDestroyed || !scroller) return
    scroller.scrollTop += editor.view.coordsAtPos(pos).top - scroller.getBoundingClientRect().top - scroller.clientHeight / 4
  }, [editor, scroller])
  const marked = useCallback((m: Marked) => {
    if (!editor || editor.isDestroyed) return
    editor.view.dispatch(editor.state.tr.setMeta(markedKey, m))
  }, [editor])

  // The passage asked for last, again when the file turns out to be another
  // by now and is read again
  const again = useRef<Passage>(undefined)
  const version = read?.version
  const mark = useCallback((passage: Passage) => {
    if (!editor) return
    const [startLine, endLine] = passage.lines
    source.mark({ startLine, endLine, starts: passage.starts ?? '', claim: passage.claim ?? '' })
      .then((r) => {
        if (editor.isDestroyed) return
        if (r.version !== version) {
          setNote('This file was replaced, and is shown as it is now.')
          again.current = passage
          return open()
        }
        const blocks = r.blocks ?? []
        const sentence = r.says ? whereSaid(editor.state.doc, blocks, r.says) : undefined
        marked({ blocks, sentence })
        if (!blocks.length) return setNote('The passage cited is no longer in this file.')
        let first = 0
        editor.state.doc.forEach((_, offset, index) => {
          if (index === blocks[0]) first = offset + 1
        })
        show(sentence?.from ?? first)
      })
      .catch((err: unknown) => log.In('kb').fromError(err).warn('cannot find the cited passage'))
  }, [source, editor, version, open, marked, show])

  const ready = !!read && !!editor && !!scroller
  useEffect(() => {
    if (!ready) return
    const go = () => {
      const place = takePlace(id)
      if (!place) return
      marked({ blocks: [] })
      if (place.passage) mark(place.passage)
    }
    // Once the document is drawn, so that where it lies is known
    const frame = requestAnimationFrame(() => {
      const passage = again.current
      again.current = undefined
      if (passage) mark(passage)
      go()
    })
    const stop = onPlace(go)
    return () => {
      cancelAnimationFrame(frame)
      stop()
    }
  }, [ready, id, mark, marked])

  const search = useCallback(async (query: string) => {
    const places = editor ? findInBlocks(textBlocks(editor.state.doc), query) : []
    return { places: places.slice(0, MOST), more: places.length > MOST }
  }, [editor])
  const look = (f?: Found<Range>) => {
    setFound(f)
    if (!editor || editor.isDestroyed) return
    editor.view.dispatch(editor.state.tr.setMeta(findKey, { matches: f?.places ?? [], current: f?.at ?? -1 }))
    const at = f?.places[f.at]
    if (at) show(at.from)
  }
  // The first place at or after what is at the top of the screen
  const first = (places: Range[]) => {
    const box = scroller?.getBoundingClientRect()
    const top = box && editor?.view.posAtCoords({ left: box.left + box.width / 2, top: box.top + 8 })
    return nextMatch(places, top?.pos ?? 0)
  }
  const closeFind = () => {
    setFinding(0)
    look(undefined)
    scroller?.focus()
  }

  const follow = () => {
    if (!contents || !editor || !scroller) return
    const top = scroller.getBoundingClientRect().top + scroller.clientHeight / 4 + 2
    setHere(outline.findLastIndex((h) => editor.view.coordsAtPos(h.pos + 1).top <= top))
  }
  const readSelection = () => {
    if (!onSelect || !editor) return
    const s = window.getSelection()
    const within = s && scroller?.contains(s.anchorNode) && scroller.contains(s.focusNode)
    onSelect(picked(within ? s.toString() : '', editor.state.doc.textBetween(0, editor.state.doc.content.size, ' ', ' ')))
  }

  if (problem && !read) return <Unopened problem={problem} onAgain={() => { setProblem(undefined); open() }} actions={actions} />
  return (
    <Stack
      sx={{ height: 1, minHeight: 0, position: 'relative' }}
      onKeyDown={(e) => {
        if (e.key.toLowerCase() !== 'f' || !(e.ctrlKey || e.metaKey) || e.altKey || e.shiftKey) return
        e.preventDefault()
        setFinding((n) => n + 1)
      }}
    >
      <FileToolbar
        phone={phone}
        others={others}
        onContents={outline.length ? () => setContents((c) => !c) : undefined}
        onFind={() => setFinding((n) => n + 1)}
        items={link ? [copyLink('Copy link', () => link(), setNote), ...actions] : actions}
      />
      {read?.tracked && <Alert severity="info" square>Somebody suggested changes in this file. It is shown without them.</Alert>}
      <Stack direction="row" sx={{ flex: 1, minHeight: 0, position: 'relative' }}>
        <Contents phone={phone} open={contents} items={outline.map((h) => ({ title: h.text, level: h.level }))} here={here}
          onClose={() => setContents(false)} onPick={(i) => show(outline[i].pos + 1)} />
        <Box
          ref={setScroller}
          tabIndex={0}
          role="region"
          aria-label={`Text of ${name}`}
          onScroll={follow}
          onMouseUp={readSelection}
          onKeyUp={readSelection}
          onTouchEnd={() => setTimeout(readSelection, 300)}
          // A link opens what it names, never in place of Axiom
          onClick={(e) => {
            const href = (e.target as Element).closest?.('a[href]')?.getAttribute('href')
            if (!href) return
            e.preventDefault()
            const registry = currentRegistry()
            if (!openOutside(href) && registry) void openWorkbenchLink(registry, href)
          }}
          sx={(theme) => ({
            flex: 1, minWidth: 0, overflow: 'auto', outlineOffset: -2, ...contentSx(theme, defaultStyles),
            '& .file-passage': { bgcolor: alpha(theme.palette.warning.main, strength.passage * 0.7), boxShadow: `-8px 0 0 ${alpha(theme.palette.warning.main, strength.passage * 0.7)}, -11px 0 0 ${theme.palette.warning.main}` },
            '& .file-sentence': { bgcolor: alpha(theme.palette.warning.main, strength.sentence * 0.7), borderRadius: 0.5 },
            '& .rt-find': { bgcolor: 'warning.light', color: 'common.black' },
            '& .rt-find-current': { bgcolor: 'warning.main' },
          })}
        >
          {!read ? (
            <Stack sx={{ alignItems: 'center', p: 4 }}><CircularProgress size={28} aria-label="Opening the file" /></Stack>
          ) : (
            <Box sx={{ maxWidth: 820, mx: 'auto', px: phone ? 2.5 : 4, py: phone ? 1 : 3 }}><StableEditorContent editor={editor} /></Box>
          )}
        </Box>
        {finding > 0 && <FindBar search={search} focus={finding} first={first} found={found} onFound={look} onClose={closeFind} />}
      </Stack>
      <Snackbar open={!!note} message={note} autoHideDuration={6000} onClose={(_, why) => why !== 'clickaway' && setNote(undefined)} sx={{ position: 'absolute' }} />
    </Stack>
  )
}

export default WordView
