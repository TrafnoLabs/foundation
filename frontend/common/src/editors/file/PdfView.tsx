// A PDF to read (forge 84c-1): its pages one under another, as
// the server draws them, with their words over them to select and copy. From
// a citation it opens at the page, with the passage marked, and the sentence
// that says what was claimed marked more when it is clear which that is.

import { useCallback, useEffect, useLayoutEffect, useMemo, useRef, useState } from 'react'
import { Alert, Box, CircularProgress, Snackbar, Stack } from '@mui/material'
import { log } from '../../logging/index.ts'
import type { Mark, OpenPagesResponse, PageLine } from '../../services/Volume.ts'
import { useFormFactor } from '../../ui/formFactor.ts'
import Contents from './Contents.tsx'
import { copyLink } from './copyLink.tsx'
import FileToolbar from './FileToolbar.tsx'
import FindBar, { type Found } from './FindBar.tsx'
import { anchorOf, layoutOf, pageRead, pagesNear, topOf, type Layout } from './layout.ts'
import PageView, { type PageMark } from './PageView.tsx'
import { onPlace, takePlace, type Passage } from './places.ts'
import Unopened from './Unopened.tsx'
import { picked, said, type FileViewProps } from './view.ts'

const WIDEST = 900 // of a page fitted to the width
const MARGIN = 16
const WIDTHS = [800, 1400, 2200] // of the pictures there are, as volumeservice.PageWidths

const none: PageMark[] = []

function PdfView({ source, name, place: id, others = [], link, actions = [], onPage, onSelect }: FileViewProps) {
  const phone = useFormFactor() === 'phone'
  const [opened, setOpened] = useState<OpenPagesResponse>()
  const [problem, setProblem] = useState<string>()
  const [words, setWords] = useState<ReadonlyMap<number, PageLine[]>>(new Map())
  const [size, setSize] = useState({ width: 0, height: 0 })
  const [top, setTop] = useState(0)
  const [zoom, setZoom] = useState(1)
  const [cited, setCited] = useState<{ passage: Mark[]; sentence: Mark[] }>()
  const [finding, setFinding] = useState(0) // 0 closed; each press of Find is one more
  const [found, setFound] = useState<Found<Mark[]>>()
  const [contents, setContents] = useState(false)
  const [note, setNote] = useState<string>()
  const [scroller, setScroller] = useState<HTMLDivElement | null>(null)

  // The file, opened again when it was replaced while it is shown
  const version = useRef<string>(undefined)
  const asked = useRef(new Set<number>())
  const open = useCallback(() => {
    source.open()
      .then((r) => {
        version.current = r.version
        asked.current = new Set()
        setWords(new Map())
        setProblem(undefined)
        setOpened(r)
      })
      .catch((err: unknown) => {
        log.In('kb').fromError(err).With('path', id).warn('cannot open the file')
        setProblem(said(err))
      })
  }, [source, id])
  useEffect(open, [open])

  const loadWords = useCallback((page: number) => {
    if (asked.current.has(page)) return
    asked.current.add(page)
    const of = version.current
    source.readPage(page)
      .then((r) => {
        if (version.current !== of) return
        if (r.version === of) return setWords((w) => new Map(w).set(page, r.lines))
        setCited(undefined)
        setFound(undefined)
        setNote('This file was replaced, and is shown as it is now.')
        open()
      })
      .catch((err: unknown) => {
        asked.current.delete(page)
        log.In('kb').fromError(err).With('page', page).warn('cannot read the words of a page')
      })
  }, [source, open])

  // The room there is, and where the pages lie in it
  useLayoutEffect(() => {
    if (!scroller) return
    const watch = new ResizeObserver(() => setSize({ width: scroller.clientWidth, height: scroller.clientHeight }))
    watch.observe(scroller)
    return () => watch.disconnect()
  }, [scroller])
  const sizes = opened?.sizes
  const fit = Math.min(WIDEST, size.width - 2 * (phone ? 0 : MARGIN))
  const layout = useMemo(() => (sizes && fit > 0 ? layoutOf(sizes, fit, zoom) : undefined), [sizes, fit, zoom])
  const before = useRef<Layout>(undefined)
  useLayoutEffect(() => {
    const was = before.current
    before.current = layout
    if (!scroller || !layout || !was || was === layout || was.pages.length !== layout.pages.length) return
    scroller.scrollTop = topOf(layout, anchorOf(was, scroller.scrollTop))
    scroller.scrollLeft = (scroller.scrollWidth - scroller.clientWidth) / 2
  }, [layout, scroller])

  // Going to a page, or to a place on it, a quarter down the screen
  const show = useCallback((mark: { page: number; box?: Mark['box'] }) => {
    const p = layout?.pages[mark.page - 1]
    if (!p || !scroller) return
    scroller.scrollTop = mark.box ? p.top + (mark.box[1] / 10_000) * p.height - scroller.clientHeight / 4 : p.top - 4
    if (mark.box && layout.width > scroller.clientWidth) scroller.scrollLeft = (scroller.scrollWidth - p.width) / 2 + (mark.box[0] / 10_000) * p.width - MARGIN
  }, [layout, scroller])
  const showing = useRef(show)
  useEffect(() => {
    showing.current = show
  })

  const mark = useCallback((passage: Passage) => {
    const [startLine, endLine] = passage.lines
    source.mark({ startLine, endLine, starts: passage.starts ?? '', claim: passage.claim ?? '' })
      .then((r) => {
        setCited({ passage: r.passage, sentence: r.sentence })
        if (r.page) showing.current((r.sentence[0] ?? r.passage[0]) || { page: r.page })
        else setNote('The passage cited is no longer in this file.')
      })
      .catch((err: unknown) => log.In('kb').fromError(err).warn('cannot find the cited passage'))
  }, [source])

  const ready = !!layout
  useEffect(() => {
    if (!ready) return
    const go = () => {
      const place = takePlace(id)
      if (!place) return
      setCited(undefined)
      if (place.page) showing.current({ page: place.page })
      if (place.passage) mark(place.passage)
    }
    go()
    return onPlace(go)
  }, [ready, id, mark])

  const look = (f?: Found<Mark[]>) => {
    setFound(f)
    const at = f?.places[f.at]?.[0]
    if (at) show(at)
  }
  const closeFind = () => {
    setFinding(0)
    setFound(undefined)
    scroller?.focus()
  }

  const marks = useMemo(() => {
    const by = new Map<number, PageMark[]>()
    const add = (all: readonly Mark[], as: PageMark['as']) => {
      for (const { page, box } of all) by.set(page, [...(by.get(page) ?? []), { box, as }])
    }
    add(cited?.passage ?? [], 'passage')
    add(cited?.sentence ?? [], 'sentence')
    found?.places.forEach((p, i) => add(p, i === found.at ? 'current' : 'found'))
    return by
  }, [cited, found])

  const unread = useMemo(() => new Set(opened?.unread ?? []), [opened])
  const scans = useMemo(() => new Set(opened?.scans ?? []), [opened])
  const pages = opened?.sizes.length ?? 0
  const page = layout ? pageRead(layout, top, size.height) : 1
  const [from, to] = layout ? pagesNear(layout, top, size.height) : [0, -1]
  const scan = pages > 0 && unread.size >= pages

  useEffect(() => {
    if (pages) onPage?.(page, pages)
  }, [onPage, page, pages])
  const readSelection = () => {
    if (!onSelect) return
    const s = window.getSelection()
    const within = s && scroller?.contains(s.anchorNode) && scroller.contains(s.focusNode)
    onSelect(picked(within ? s.toString() : '', [page - 1, page, page + 1].flatMap((n) => words.get(n) ?? []).map((l) => l.text).join(' ')))
  }
  const search = useCallback(async (query: string, signal: AbortSignal) => {
    const { found, more } = await source.find(query, signal)
    return { places: found, more }
  }, [source])

  if (problem && !opened) return <Unopened problem={problem} onAgain={() => { setProblem(undefined); open() }} actions={actions} />

  const outline = opened?.outline ?? []
  const here = outline.findLastIndex((o) => o.page <= page)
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
        paging={{ page, pages, zoom, onPage: (p) => show({ page: p }), onZoom: setZoom }}
        others={others}
        onContents={outline.length ? () => setContents((c) => !c) : undefined}
        onFind={() => setFinding((n) => n + 1)}
        items={link ? [copyLink('Copy link to this page', () => link(page), setNote), ...actions] : actions}
      />
      {scan && <Alert severity="info" square>This file is a scan: its pages are pictures, so it has no words to find, select or cite. Whoever keeps it can have an AI model read it, from its row in the Library.</Alert>}
      {scans.size > 0 && (
        <Alert severity="info" square>
          {`${scans.size >= pages ? 'This file is a scan' : `${scans.size === 1 ? 'A page' : `${scans.size} pages`} of this file ${scans.size === 1 ? 'is a scan' : 'are scans'}`}: chat quotes what an AI model read there, so check a word or a number that matters.`}
        </Alert>
      )}
      <Stack direction="row" sx={{ flex: 1, minHeight: 0, position: 'relative' }}>
        <Contents
          phone={phone}
          open={contents}
          items={outline.map((o) => ({ title: o.title, level: o.level, at: o.page }))}
          here={here}
          onClose={() => setContents(false)}
          onPick={(i) => show({ page: outline[i].page })}
        />
        <Box
          ref={setScroller}
          tabIndex={0}
          role="region"
          aria-label={`Pages of ${name}`}
          onScroll={(e) => setTop(e.currentTarget.scrollTop)}
          onMouseUp={readSelection}
          onKeyUp={readSelection}
          onTouchEnd={() => setTimeout(readSelection, 300)}
          sx={{ flex: 1, minWidth: 0, overflow: 'auto', bgcolor: 'action.hover', outlineOffset: -2 }}
        >
          {!opened && <Stack sx={{ alignItems: 'center', p: 4 }}><CircularProgress size={28} aria-label="Opening the file" /></Stack>}
          {layout && (
            <Box sx={{ position: 'relative', height: layout.height, minWidth: layout.width, width: 1 }}>
              {layout.pages.slice(from, to + 1).map((place, i) => {
                const n = from + i + 1
                const width = WIDTHS.find((w) => w >= place.width * window.devicePixelRatio) ?? WIDTHS[WIDTHS.length - 1]
                return (
                  <PageView
                    key={n}
                    number={n}
                    place={place}
                    picture={`${source.pictureUrl(n, width)}&v=${opened?.version.slice(0, 16)}`}
                    lines={words.get(n)}
                    marks={marks.get(n) ?? none}
                    unread={unread.has(n)}
                    scan={scans.has(n)}
                    load={loadWords}
                  />
                )
              })}
            </Box>
          )}
        </Box>
        {finding > 0 && <FindBar search={search} focus={finding} first={(p) => p.findIndex((m) => m[0]?.page >= page)} found={found} onFound={look} onClose={closeFind} />}
      </Stack>
      <Snackbar open={!!note} message={note} autoHideDuration={6000} onClose={(_, why) => why !== 'clickaway' && setNote(undefined)} sx={{ position: 'absolute' }} />
    </Stack>
  )
}

export default PdfView
