// mui.yearCalendar (forge 83a-2): a whole year of small months, with days
// marked by shape as well as colour. A press sends one day and a drag a run
// of them; the arrow keys move, and with Shift they take a run.

import { memo, useEffect, useMemo, useRef, useState, type KeyboardEvent, type PointerEvent } from 'react'
import { Box, Typography, alpha } from '@mui/material'
import type { RendererProps } from '../../../points.ts'
import { TOUCH, useCompact } from '../../../compact.ts'
import { dayName, daysFrom, firstWeekday, isDay, monthsOf, runOf, step, weekdayNames, type DayKind, type MarkedDay } from './yearDays.ts'

const WORDS: Record<DayKind, string> = { taken: 'taken', paid: 'taken, paid', offered: 'not taken' }

interface DayProps {
  day: string
  mark?: MarkedDay
  held: boolean // in the run being dragged
  today: boolean
  tab: boolean // the one day Tab goes to
  size: number
  readOnly: boolean
  words: Record<DayKind, string>
}

const Day = memo(function Day({ day, mark, held, today, tab, size, readOnly, words }: DayProps) {
  const name = dayName(day, mark, words)
  return (
    <Box component="button" type="button" data-day={day} aria-label={name} title={mark ? name : undefined} aria-pressed={mark ? mark.kind !== 'offered' : false} tabIndex={tab ? 0 : -1}
      sx={(t) => ({
        width: 1, height: size, p: 0, m: 0, font: 'inherit', fontSize: 'caption.fontSize', fontVariantNumeric: 'tabular-nums', color: 'text.primary', bgcolor: 'transparent',
        border: '1.5px solid transparent', borderRadius: 1, cursor: readOnly ? 'default' : 'pointer', touchAction: 'manipulation', userSelect: 'none',
        ...(readOnly ? {} : { '&:hover': { bgcolor: 'action.hover' } }),
        ...(today ? { fontWeight: 700, textDecoration: 'underline', textUnderlineOffset: 3 } : {}),
        ...(mark?.kind === 'offered' ? { borderColor: 'text.secondary', borderStyle: 'dashed' } : {}),
        ...(mark?.kind === 'paid' ? { borderColor: 'primary.main', bgcolor: alpha(t.palette.primary.main, 0.16) } : {}),
        ...(mark?.kind === 'taken' ? { bgcolor: 'primary.main', color: 'primary.contrastText', '&:hover': { bgcolor: 'primary.dark' } } : {}),
        ...(held ? { outline: `2px solid ${t.palette.primary.main}`, outlineOffset: -2 } : {}),
        '&:focus-visible': { outline: `2px solid ${t.palette.text.primary}`, outlineOffset: 1 },
      })}>
      {Number(day.slice(8))}
    </Box>
  )
})

export default function MuiYearCalendar(p: RendererProps) {
  const compact = useCompact()
  const today = isDay(p.props.today) ? p.props.today : ''
  const year = Number(p.props.year) || Number(today.slice(0, 4)) || new Date().getFullYear()
  const readOnly = !p.handles('select')
  const first = useMemo(() => firstWeekday(), [])
  const months = useMemo(() => monthsOf(year, first), [year, first])
  const week = useMemo(() => weekdayNames(first), [first])
  const marks = useMemo(() => daysFrom(p.props.days), [p.props.days])
  const words = useMemo(() => ({ ...WORDS, ...((p.props.words ?? {}) as Partial<Record<DayKind, string>>) }), [p.props.words])

  const [at, setAt] = useState('') // where the arrow keys are
  const [run, setRun] = useState<{ a: string; b: string } | null>(null)
  const dragging = useRef(false)
  const pressed = useRef(false) // a mouse's press, sent when it is let go and not again by its click
  const root = useRef<HTMLDivElement | null>(null)
  const here = at.startsWith(`${year}-`) ? at : today.startsWith(`${year}-`) ? today : `${year}-01-01`
  const held = run ? runOf(run.a, run.b) : null

  const send = (a: string, b: string) => {
    setRun(null)
    if (!readOnly) p.emit('select', { ...runOf(a, b), one: a === b, date: a })
  }
  const dayAt = (el: Element | null) => (el?.closest?.('[data-day]') as HTMLElement | null)?.dataset.day
  // A finger scrolls the page: only a mouse or a pen takes a run
  const down = (e: PointerEvent) => {
    const day = dayAt(e.target as Element)
    if (readOnly || !day || e.button !== 0 || e.pointerType === 'touch') return
    dragging.current = true
    pressed.current = true
    setAt(day)
    setRun({ a: day, b: day })
  }
  const move = (e: PointerEvent) => {
    if (!dragging.current) return
    const day = dayAt(e.target as Element)
    if (day) setRun((r) => (r && r.b !== day ? { ...r, b: day } : r))
  }
  // Let go anywhere, a run is taken as it is shown; Escape drops it
  const latest = useRef({ run, send })
  useEffect(() => {
    latest.current = { run, send }
  })
  useEffect(() => {
    const up = () => {
      if (!dragging.current) return
      dragging.current = false
      const { run: r, send: go } = latest.current
      if (r) go(r.a, r.b)
    }
    window.addEventListener('pointerup', up)
    return () => window.removeEventListener('pointerup', up)
  }, [])
  const key = (e: KeyboardEvent) => {
    if (e.key === 'Escape' && run) {
      dragging.current = false
      setRun(null)
      return
    }
    if (e.key === 'Enter' || e.key === ' ') {
      e.preventDefault()
      send(run?.a ?? here, run?.b ?? here)
      return
    }
    const to = step(here, e.key, year)
    if (to === undefined) return
    e.preventDefault()
    setAt(to)
    setRun(e.shiftKey && !readOnly ? { a: run?.a ?? here, b: to } : null)
    root.current?.querySelector<HTMLElement>(`[data-day="${to}"]`)?.focus()
  }

  const size = compact ? TOUCH : 28
  return (
    <Box ref={root} role="group" aria-label={String(p.props.label ?? year)} onPointerDown={down} onPointerOver={move} onKeyDown={key}
      onClick={(e) => {
        // A tap, or a screen reader's press; a mouse's was sent when it was let go
        const day = dayAt(e.target as Element)
        if (day && !pressed.current) send(day, day)
        pressed.current = false
      }}
      sx={{ display: 'grid', gridTemplateColumns: `repeat(auto-fill, minmax(${compact ? 300 : 210}px, 1fr))`, gap: 3, ...(p.props.sx as object) }}>
      {months.map((m) => (
        <Box key={m.key} role="group" aria-label={`${m.name} ${year}`}>
          <Typography variant="subtitle2" sx={{ mb: 0.5 }}>{m.name}</Typography>
          <Box sx={{ display: 'grid', gridTemplateColumns: 'repeat(7, 1fr)', gap: '2px' }}>
            {week.map((w, i) => (
              <Typography key={i} variant="caption" color="text.secondary" title={w.long} aria-hidden sx={{ textAlign: 'center' }}>{w.short}</Typography>
            ))}
            {m.weeks.flat().map((day, i) =>
              day ? (
                <Day key={day} day={day} mark={marks.get(day)} held={!!held && day >= held.from && day <= held.to} today={day === today} tab={day === here} size={size} readOnly={readOnly} words={words} />
              ) : (
                <span key={i} />
              ),
            )}
          </Box>
        </Box>
      ))}
    </Box>
  )
}
