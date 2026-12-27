// The box a message is written in (forge 68z-1): plain by default, taking
// Markdown as it is typed, Ctrl-B and Ctrl-I, @ for people and : for emoji;
// a button opens it into a formatting editor (RichMessageBox) that shows
// the text as readers will see it. Both write the same Markdown, so
// switching loses nothing.

import { lazy, Suspense, useRef, useState, type ClipboardEvent, type KeyboardEvent, type RefObject } from 'react'
import { IconButton, Paper, Popper, Stack, TextField, Tooltip } from '@mui/material'
import OpenInFullIcon from '@mui/icons-material/OpenInFull'
import { warmEmoji } from '../../emoji/emoji.ts'
import { EmojiMenu } from '../../emoji/EmojiMenu.tsx'
import { EmojiButton } from '../../emoji/EmojiPicker.tsx'
import { useShortcodes } from '../../emoji/useShortcodes.ts'
import { complete, suggestMentions, tokenAt, type Mentionable, type Token } from '../../ui/renderers/doc/composerText.ts'
import { inFence, placed, toggleMark } from '../markdown/markdownKeys.ts'
import { MentionMenu } from './MentionMenu.tsx'
import { pastedMarkdown } from './pasted.ts'

const RichMessageBox = lazy(() => import('./RichMessageBox.tsx'))

export interface MessageBoxProps {
  value: string // Markdown
  onChange: (value: string) => void
  // Enter (Ctrl+Enter where rows are given, and in the formatting editor)
  onSubmit?: () => void
  onBlur?: () => void
  people?: readonly Mentionable[]
  label: string
  showLabel?: boolean // over the box, rather than for screen readers alone
  placeholder?: string
  rows?: number // a box for longer text, where Enter is a new line
  disabled?: boolean
  compact?: boolean
  startOpen?: boolean // in the formatting editor
}

export function MessageBox(p: MessageBoxProps) {
  const [open, setOpen] = useState(p.startOpen === true)
  const [switched, setSwitched] = useState(false) // by the person, who then goes on typing
  const swap = (to: boolean) => {
    setSwitched(true)
    setOpen(to)
  }
  const plain = <PlainBox {...p} focus={switched && !open} onExpand={() => swap(true)} />
  if (!open) return plain
  return (
    <Suspense fallback={plain}>
      <RichMessageBox {...p} focus={switched} onCollapse={() => swap(false)} />
    </Suspense>
  )
}

function PlainBox({ value, onChange, onSubmit, onBlur, people = [], label, showLabel, placeholder, rows, disabled, compact, focus, onExpand }: MessageBoxProps & { focus: boolean; onExpand: () => void }) {
  const input = useRef<HTMLTextAreaElement>(null)
  const box = useRef<HTMLDivElement>(null)
  const [token, setToken] = useState<Token>()
  const [active, setActive] = useState(0)
  const emoji = useShortcodes({ text: value, setText: onChange, input })
  const choices = token ? suggestMentions(people, token.query) : []

  const choose = (i: number) => {
    if (!token || !choices[i]) return
    const next = complete(value, token, `@${choices[i].name}`)
    onChange(next.text)
    setToken(undefined)
    requestAnimationFrame(() => {
      input.current?.focus()
      input.current?.setSelectionRange(next.caret, next.caret)
    })
  }

  const onKeyDown = (e: KeyboardEvent) => {
    if (e.nativeEvent.isComposing || emoji.key(e)) return
    if (choices.length > 0 && ['ArrowDown', 'ArrowUp', 'Enter', 'Tab', 'Escape'].includes(e.key)) {
      e.preventDefault()
      if (e.key === 'ArrowDown') setActive((a) => (a + 1) % choices.length)
      else if (e.key === 'ArrowUp') setActive((a) => (a + choices.length - 1) % choices.length)
      else if (e.key === 'Escape') setToken(undefined)
      else choose(Math.min(active, choices.length - 1))
      return
    }
    const el = input.current
    const modified = e.ctrlKey || e.metaKey
    const key = e.key.toLowerCase()
    if (el && modified && !e.altKey && !e.shiftKey && (key === 'b' || key === 'i')) {
      e.preventDefault()
      // Once React is done with the key: a change made inside its handler is
      // put back and made again, which moves the caret
      queueMicrotask(() => {
        const next = toggleMark({ text: el.value, start: el.selectionStart, end: el.selectionEnd }, key === 'b' ? '**' : '*')
        const select = () => el.setSelectionRange(next.start, next.end)
        if (replaceText(el, next.text)) return select()
        onChange(next.text)
        requestAnimationFrame(select) // once React has written it
      })
      return
    }
    if (e.key !== 'Enter' || e.shiftKey || !onSubmit) return
    if (!modified && (rows || (el && inFence(el.value, el.selectionStart)))) return // a new line
    e.preventDefault()
    setToken(undefined)
    emoji.close()
    onSubmit()
  }

  // What was copied from a page keeps its formatting, as Markdown (forge
  // 099-083); inside a block of code it is only its words
  const onPaste = (e: ClipboardEvent) => {
    const el = input.current
    if (!el || inFence(el.value, el.selectionStart)) return
    const markdown = pastedMarkdown(e.clipboardData)
    if (!markdown) return
    e.preventDefault()
    const { text, caret } = placed(el.value, el.selectionStart, el.selectionEnd, markdown)
    const select = () => el.setSelectionRange(caret, caret)
    if (replaceText(el, text)) return select()
    onChange(text)
    requestAnimationFrame(select)
  }

  return (
    <Stack ref={box} direction="row" spacing={compact ? 0 : 0.5} sx={{ alignItems: 'flex-end', flex: 1, minWidth: 0 }}>
      <Menus anchor={box} people={choices} active={active} onChoose={choose} emoji={emoji} />
      <TextField
        fullWidth multiline size="small" autoFocus={focus} disabled={disabled} placeholder={placeholder}
        label={showLabel ? label : undefined} minRows={rows} maxRows={Math.max(10, (rows ?? 0) * 2)}
        value={value} inputRef={input}
        onChange={(e) => {
          const el = e.target as HTMLTextAreaElement
          const at = el.selectionStart ?? el.value.length
          if (emoji.typed(el.value, at)) return
          onChange(el.value)
          setToken(people.length > 0 ? tokenAt(el.value, at) : undefined)
          setActive(0)
        }}
        onSelect={(e) => {
          const el = e.target as HTMLTextAreaElement
          const at = el.selectionStart ?? el.value.length
          setToken(people.length > 0 ? tokenAt(el.value, at) : undefined)
          emoji.moved(el.value, at)
        }}
        onFocus={(e) => {
          warmEmoji()
          if (focus) e.target.setSelectionRange(e.target.value.length, e.target.value.length)
        }}
        onBlur={() => {
          setToken(undefined)
          emoji.close()
          onBlur?.()
        }}
        onKeyDown={onKeyDown}
        onPaste={onPaste}
        slotProps={showLabel ? undefined : { htmlInput: { 'aria-label': label } }}
      />
      {/* A phone's keyboard has its own emoji */}
      {!compact && <EmojiButton disabled={disabled} onPick={emoji.insert} />}
      <Tooltip title="Formatting editor">
        <span>
          <IconButton aria-label="Open the formatting editor" disabled={disabled} onMouseDown={(e) => e.preventDefault()} onClick={onExpand} sx={compact ? { width: 44, height: 44 } : undefined}>
            <OpenInFullIcon fontSize="small" />
          </IconButton>
        </span>
      </Tooltip>
    </Stack>
  )
}

function Menus({ anchor, people, active, onChoose, emoji }: { anchor: RefObject<HTMLElement | null>; people: Mentionable[]; active: number; onChoose: (i: number) => void; emoji: ReturnType<typeof useShortcodes> }) {
  if (people.length === 0 && emoji.items.length === 0) return null
  return (
    <Popper open anchorEl={() => anchor.current!} placement="top-start" sx={{ zIndex: 'tooltip' }}>
      <Paper elevation={4} sx={{ mb: 0.5, minWidth: 260, maxHeight: 280, overflow: 'auto' }}>
        {people.length > 0 ? <MentionMenu people={people} active={active} onChoose={onChoose} /> : <EmojiMenu items={emoji.items} active={emoji.active} onChoose={emoji.choose} />}
      </Paper>
    </Popper>
  )
}

// replaceText changes a text box as typing would, so its own undo (Ctrl-Z)
// takes it back; false in a browser that cannot
function replaceText(el: HTMLTextAreaElement, text: string): boolean {
  const old = el.value
  if (old === text) return true
  let from = 0
  while (from < old.length && old[from] === text[from]) from++
  let tail = 0
  while (tail < old.length - from && tail < text.length - from && old[old.length - 1 - tail] === text[text.length - 1 - tail]) tail++
  el.setSelectionRange(from, old.length - tail)
  const insert = text.slice(from, text.length - tail)
  const done = insert ? document.execCommand('insertText', false, insert) : document.execCommand('delete')
  return done && el.value === text
}
