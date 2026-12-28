import { memo, useEffect, useMemo, useState } from 'react'
import { alpha, Box, Button, Stack, Typography } from '@mui/material'
import { log } from '../../logging/index.ts'
import type { Box as Place, PageLine } from '../../services/Volume.ts'
import { wordsOf, type PagePlace } from './layout.ts'

// A place marked on a page: of the passage cited, its sentence that says
// what was claimed, or of what was looked for
export interface PageMark {
  box: Place
  as: 'passage' | 'sentence' | 'found' | 'current'
}

// How much each is marked, of the theme's warning colour
export const strength = { passage: 0.22, sentence: 0.6, found: 0.4, current: 0.9 }

const percent = (n: number) => `${n / 100}%`

// How wide a word is in the letters of the invisible text, at 100 px
let ruler: CanvasRenderingContext2D | null
const widths = new Map<string, number>()
function widthOf(word: string): number {
  let w = widths.get(word)
  if (w === undefined) {
    ruler ??= document.createElement('canvas').getContext('2d')
    if (ruler) ruler.font = '100px sans-serif'
    w = ruler?.measureText(word).width || 50 * word.length
    if (widths.size > 20_000) widths.clear()
    widths.set(word, w)
  }
  return w
}

// A page's words, unseen over its picture, each stretched to where it is: to
// select, copy and hear
const Words = memo(function Words({ lines, width, height }: { lines: readonly PageLine[]; width: number; height: number }) {
  const placed = useMemo(() => lines.map(wordsOf), [lines])
  return placed.map((line, i) => (
    <span key={i}>
      {line.map((w, k) => {
        const [left, top, right, bottom] = w.box
        const size = Math.max(1, ((bottom - top) / 10_000) * height)
        const stretch = (((right - left) / 10_000) * width) / ((widthOf(w.text) * size) / 100)
        return (
          <span key={k} style={{ left: percent(left), top: percent(top), fontSize: size, transform: `scaleX(${stretch})` }}>
            {w.text}{' '}
          </span>
        )
      })}
      <br />
    </span>
  ))
})

// One page of a PDF: its picture, the marks on it, and its words over both
function PageView({ number, place, picture, lines, marks, unread, scan, load }: {
  number: number // from 1
  place: PagePlace
  picture: string // its address
  lines?: readonly PageLine[]
  marks: readonly PageMark[]
  unread: boolean // no text could be read on it
  scan: boolean // a model read its picture
  load: (page: number) => void // asks for its words
}) {
  const [failed, setFailed] = useState<string>() // the picture that did not come
  const [again, setAgain] = useState(0)
  useEffect(() => {
    if (!lines) load(number)
  }, [lines, load, number])
  const { width, height } = place
  return (
    <Box
      component="section"
      aria-label={`Page ${number}`}
      data-page={number}
      sx={{ position: 'absolute', top: place.top, left: '50%', ml: `${-width / 2}px`, width, height, bgcolor: 'common.white', boxShadow: 2, overflow: 'hidden' }}
    >
      {failed === picture ? (
        <Stack spacing={1} sx={{ height: 1, alignItems: 'center', justifyContent: 'center', color: 'common.black' }}>
          <Typography variant="body2" color="inherit">This page could not be drawn.</Typography>
          <Button size="small" variant="outlined" onClick={() => { setFailed(undefined); setAgain((n) => n + 1) }}>Try again</Button>
        </Stack>
      ) : (
        <img
          key={again}
          src={picture}
          alt={unread ? `Page ${number}, whose text could not be read` : scan ? `Page ${number}, a scan` : ''}
          draggable={false}
          onError={() => {
            log.In('kb').With('page', number).warn('cannot draw a page')
            setFailed(picture)
          }}
          style={{ display: 'block', width: '100%', height: '100%' }}
        />
      )}
      {marks.map(({ box: [left, top, right, bottom], as }, i) => (
        <Box
          key={i}
          data-mark={as}
          sx={{
            position: 'absolute',
            left: percent(left - 20),
            top: percent(top - 15),
            width: percent(right - left + 40),
            height: percent(bottom - top + 30),
            borderRadius: '2px',
            mixBlendMode: 'multiply', // the paper is white in every theme
            bgcolor: (t) => alpha(t.palette.warning[as === 'current' ? 'main' : 'light'], strength[as]),
          }}
        />
      ))}
      <Box
        data-words
        sx={{
          position: 'absolute',
          inset: 0,
          color: 'transparent',
          lineHeight: 1,
          fontFamily: 'sans-serif',
          cursor: 'text',
          '& span > span': { position: 'absolute', whiteSpace: 'pre', transformOrigin: '0 0' },
          '& ::selection': { color: 'transparent', backgroundColor: (t) => alpha(t.palette.info.main, 0.35) },
        }}
      >
        {lines && <Words lines={lines} width={width} height={height} />}
      </Box>
    </Box>
  )
}

export default memo(PageView)
