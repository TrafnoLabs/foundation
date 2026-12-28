// The box a cell is typed in, on the grid or in the formula bar: the same
// text in both, with the cells a formula names in the colours they are
// outlined in, and the functions that begin as the word being typed.

import { useLayoutEffect, useMemo, useRef, useState, type ClipboardEvent, type CSSProperties, type KeyboardEvent, type RefObject } from 'react'
import { Box, Paper, Typography } from '@mui/material'
import type { SheetController } from '../../sheets/controller.ts'
import { functions } from '../../sheets/functions.ts'
import type { Colours } from './paint.ts'

export interface CellInputProps {
  c: SheetController
  colours: Colours
  where: 'cell' | 'bar'
  input: RefObject<HTMLTextAreaElement | null>
  text: string
  typing: boolean // shown as being typed in, with its colours and hints
  style: CSSProperties // the text's: the box and what is drawn under it share it
  label: string
  // The hints' place, beside the box
  hints?: CSSProperties
  onKey?(e: KeyboardEvent<HTMLTextAreaElement>): boolean
  onFocus?(): void
  onBlur?(): void
  onCopy?(e: ClipboardEvent<HTMLTextAreaElement>): void
  onCut?(e: ClipboardEvent<HTMLTextAreaElement>): void
  onPaste?(e: ClipboardEvent<HTMLTextAreaElement>): void
}

const names = [...functions.keys()].sort()

export function CellInput({ c, colours, where, input, text, typing, style, label, hints, onKey, onFocus, onBlur, onCopy, onCut, onPaste }: CellInputProps) {
  const composing = useRef(false)
  const [chosen, setChosen] = useState(0)
  const [quiet, setQuiet] = useState('') // the word whose hints were put away
  const editing = typing ? c.editing : undefined

  // The caret is where the sheet says, after a cell or a function is put in
  useLayoutEffect(() => {
    const el = input.current
    if (!el || !editing || composing.current || document.activeElement !== el) return
    const [from, to] = editing.caret
    if (el.selectionStart !== from || el.selectionEnd !== to) el.setSelectionRange(from, to)
  })

  // offered once, beside the box the keyboard is in
  const hinted = typing && c.editing?.where === where
  const word = hinted ? c.word : undefined
  const offered = useMemo(() => (word ? names.filter((n) => n.startsWith(word.text)).slice(0, 8) : []), [word?.text]) // eslint-disable-line react-hooks/exhaustive-deps
  const open = offered.length > 0 && word?.text !== quiet
  const at = Math.min(chosen, offered.length - 1)
  const inside = hinted && !open ? c.inside : undefined
  const about = inside ? functions.get(inside)?.about : undefined

  const refs = typing ? c.refs() : []
  const parts: { text: string; colour?: string }[] = []
  let i = 0
  for (const r of refs) {
    parts.push({ text: text.slice(i, r.start) }, { text: text.slice(r.start, r.end), colour: colours.series[r.colour % colours.series.length] })
    i = r.end
  }
  parts.push({ text: text.slice(i) })

  const keyDown = (e: KeyboardEvent<HTMLTextAreaElement>) => {
    if (e.nativeEvent.isComposing || composing.current) return
    if (open) {
      if (e.key === 'ArrowDown' || e.key === 'ArrowUp') {
        setChosen((at + (e.key === 'ArrowDown' ? 1 : offered.length - 1)) % offered.length)
        return e.preventDefault()
      }
      if (e.key === 'Tab' || (e.key === 'Enter' && !e.shiftKey)) {
        c.useFunction(offered[at])
        setChosen(0)
        return e.preventDefault()
      }
      if (e.key === 'Escape') {
        setQuiet(word!.text)
        e.stopPropagation()
        return e.preventDefault()
      }
    }
    if (onKey?.(e)) return
    if (c.key({ key: e.key, shift: e.shiftKey, ctrl: e.ctrlKey || e.metaKey, alt: e.altKey })) {
      e.preventDefault()
      e.stopPropagation()
    }
  }

  const same: CSSProperties = { ...style, whiteSpace: 'pre-wrap', overflowWrap: 'break-word', boxSizing: 'border-box', margin: 0, border: 0 }
  return (
    <>
      {typing && (
        <Box aria-hidden sx={{ position: 'absolute', inset: 0, overflow: 'hidden', pointerEvents: 'none' }}>
          <div style={same}>
            {parts.map((p, n) => <span key={n} style={p.colour ? { color: p.colour } : undefined}>{p.text}</span>)}
            {text.endsWith('\n') && ' '}
          </div>
        </Box>
      )}
      <textarea ref={input} value={text} aria-label={label} spellCheck={false} autoComplete="off" autoCapitalize="off" autoCorrect="off" readOnly={c.readOnly && where === 'bar'}
        data-sheet-input={where}
        onKeyDown={keyDown} onFocus={onFocus} onBlur={onBlur} onCopy={onCopy} onCut={onCut} onPaste={onPaste}
        onCompositionStart={() => (composing.current = true)}
        onCompositionEnd={() => (composing.current = false)}
        onChange={(e) => {
          if (c.readOnly) return
          if (word?.text !== quiet) setChosen(0)
          c.typed(e.target.value, [e.target.selectionStart, e.target.selectionEnd])
        }}
        onSelect={(e) => {
          const el = e.currentTarget
          const now = c.editing
          if (!typing || !now || composing.current || el.value !== now.text) return
          if (now.caret[0] !== el.selectionStart || now.caret[1] !== el.selectionEnd) c.typed(now.text, [el.selectionStart, el.selectionEnd])
        }}
        style={{
          ...same, position: 'absolute', inset: 0, width: '100%', height: '100%', resize: 'none', outline: 'none', background: 'transparent', overflow: 'hidden',
          color: typing ? 'transparent' : style.color, caretColor: typing ? colours.text : where === 'cell' ? 'transparent' : undefined,
        }} />
      {(open || about) && (
        <Paper elevation={6} sx={{ position: 'absolute', zIndex: 5, width: 340, maxWidth: '90vw', py: 0.5, ...hints }} onMouseDown={(e) => e.preventDefault()} data-sheet-hints>
          {open
            ? offered.map((n, k) => (
              <Box key={n} onClick={() => (c.useFunction(n), setChosen(0))} sx={{ px: 1.25, py: 0.5, cursor: 'pointer', bgcolor: k === at ? 'action.selected' : undefined, '&:hover': { bgcolor: 'action.hover' } }}>
                <Typography variant="body2" sx={{ fontWeight: 600 }}>{n}</Typography>
                {k === at && <Typography variant="caption" color="text.secondary">{functions.get(n)!.about}</Typography>}
              </Box>
            ))
            : <Typography variant="body2" sx={{ px: 1.25, py: 0.25 }}><b>{inside}</b>{about}</Typography>}
        </Paper>
      )}
    </>
  )
}
