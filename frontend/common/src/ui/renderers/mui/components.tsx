// The MUI family of server-described components (mui.*), one renderer per
// primitive of backend/features/ui/components. Inputs whose value is bound
// to local state keep typing in the browser; their change events still go
// to the server when the tree maps them.

import {
  Alert,
  AlertTitle,
  Autocomplete,
  Avatar,
  Badge,
  BottomNavigation,
  BottomNavigationAction,
  Box,
  Button,
  Card,
  CardActionArea,
  CardActions,
  CardContent,
  CardHeader,
  Checkbox,
  Chip,
  Dialog,
  DialogActions,
  DialogContent,
  DialogTitle,
  Divider,
  Drawer,
  FormControl,
  FormControlLabel,
  Grid,
  IconButton,
  InputLabel,
  LinearProgress,
  CircularProgress,
  List,
  ListItemButton,
  ListItemIcon,
  ListItemText,
  ListSubheader,
  Menu,
  MenuItem,
  MenuList,
  Paper,
  Popper,
  Select,
  Stack,
  Switch,
  Tab,
  Table,
  TableBody,
  TableCell,
  TableHead,
  TableRow,
  TableSortLabel,
  Tabs,
  TextField,
  Tooltip,
  Typography,
} from '@mui/material'
import { useVirtualizer } from '@tanstack/react-virtual'
import { useEffect, useMemo, useRef, useState, type ReactNode } from 'react'
import { createPortal } from 'react-dom'
import MarkdownText from '../../../components/markdown/MarkdownText.tsx'
import { useLiveTenant } from '../../../live/useQuery.ts'
import { MessageFiles } from '../../../services/MessageFiles.ts'
import type { RendererProps } from '../../points.ts'
import { ErrorBox } from '../../UiRenderer.tsx'
import { markParts } from './markText.ts'
import { NamedIcon } from './icons.tsx'
import { timeText, timeTitle, type TimeFormat } from './timeText.ts'
import { arrive, follow } from './followed.ts'
import { imageSrc } from './imageSrc.ts'
import { mentionOptions, mentionQuery, pickMention, type Mentionable } from './mentions.ts'
import type { Field } from '../record/fields.ts'
import { FieldDisplay, valueText } from '../record/FieldValue.tsx'
import { FieldInput } from '../record/FieldEditor.tsx'
import { isComputed, same } from '../record/fields.ts'
import { useUserNames } from '../../../components/undo/UndoButtons.tsx'
import { fileText } from './fileText.ts'
import { formatValue, type Format } from '../../../components/charts/chartData.ts'
import { useMembers } from '../../../people/usePeople.ts'
import type { Favorite } from '../../../favorites/favorites.ts'
import { useCatch } from '../../../components/order/useCarry.ts'
import { useRowOrder } from '../../../components/order/useRowOrder.ts'
import { ItemAction, moreOn, useItemMenu, type ListAction } from './itemMenu.tsx'
import { PeopleName } from '../../../people/PeopleName.tsx'
import { useUiHost } from '../../UiHostContext.ts'
import { openSegment } from '../../../components/chat/openSegment.ts'
import { sourcesOf } from '../doc/sources.ts'
import CloseIcon from '@mui/icons-material/Close'
import DragIndicatorIcon from '@mui/icons-material/DragIndicator'
import { TOUCH, useCompact } from '../../compact.ts'
import { warmEmoji } from '../../../emoji/emoji.ts'
import { EmojiButton, EmojiField } from '../../../emoji/EmojiPicker.tsx'
import { EmojiMenu } from '../../../emoji/EmojiMenu.tsx'
import { useShortcodes } from '../../../emoji/useShortcodes.ts'
import { SheetContext, useSheetClose } from '../../sheetContext.ts'
import { useInPressedRow } from '../../rowContext.ts'
import { PlaceContext, useInPlace } from '../../placeContext.ts'
import ListSearchBox from '../../../search/ListSearchBox.tsx'
import { useListSearch } from '../../../search/useListSearch.ts'

type P = RendererProps
const str = (v: unknown) => (v === undefined || v === null ? '' : String(v))
const sxOf = (p: P) => p.props.sx as object | undefined

// fill: as tall as what holds it, its own padding within that height
const fillOf = (p: P) => (p.props.fill ? { height: '100%', boxSizing: 'border-box' as const } : undefined)

// grow: the rest of the row or column it is in, scrolling what does not fit,
// or, with scrolls false, leaving that to what is round it: a box that could
// scroll would keep a bar pinned in it from the page's top (forge 099-160)
const growOf = (p: P) =>
  p.props.grow
    ? { flex: '1 1 0', minWidth: 0, minHeight: 0, overflow: p.props.scrolls === false ? undefined : 'auto' }
    : typeof p.props.width === 'number'
      ? { width: p.props.width, flex: '0 0 auto', minHeight: 0, overflow: 'auto' } // a side panel (forge 26d-4)
      : undefined

// A row that fills a given height, such as an app's frame: each thing in it
// is as tall as the row and scrolls by itself when it holds more, so a long
// side menu neither runs out below its background nor scrolls the page beside
// it (forge 099-065). :where gives it no weight, so a child that says how it
// scrolls still decides.
const rowOf = (p: P) => (p.props.fill && p.props.direction === 'row' ? { ':where(&) > *': { overflowY: 'auto' } } : undefined)

export function MuiStack(p: P) {
  const { direction, spacing, alignItems, justifyContent, wrap } = p.props
  return (
    <Stack direction={(direction as 'row' | 'column') ?? 'column'} spacing={(spacing as number) ?? 1}
      sx={{ alignItems: alignItems as string, justifyContent: justifyContent as string, flexWrap: wrap ? 'wrap' : undefined, ...fillOf(p), ...growOf(p), ...rowOf(p), ...sxOf(p) }}
      // A gap, not the children's margins, which a child wrapped in
      // `display: contents` (one with a guide's name) loses
      useFlexGap>
      <PlaceContext.Provider value={false}>{p.children}</PlaceContext.Provider>
    </Stack>
  )
}

// What a grid's place holds; a card in it is as tall as the row
const placed = (p: P, key: string) => <PlaceContext.Provider value>{p.renderChild(key)}</PlaceContext.Provider>

export function MuiGrid(p: P) {
  const min = p.props.minWidth as number
  if (min > 0 && p.props.even) {
    return (
      <Box sx={{ display: 'grid', gridTemplateColumns: `repeat(auto-fill, minmax(min(100%, ${min}px), 1fr))`, gap: (p.props.spacing as number) ?? 2, ...sxOf(p) }}>
        {(p.node.children ?? []).map((c) => (
          <Box key={c.key} sx={{ minWidth: 0 }}>{placed(p, c.key)}</Box>
        ))}
      </Box>
    )
  }
  if (min > 0) {
    // As many a row as fit (forge 72c-1): a child's size is its share of the
    // row, and how much wider than the others it stays
    return (
      <Box sx={{ display: 'flex', flexWrap: 'wrap', gap: (p.props.spacing as number) ?? 2, alignItems: 'stretch', ...sxOf(p) }}>
        {(p.node.children ?? []).map((c) => {
          const size = (c.props?.size as number) || 1
          return <Box key={c.key} sx={{ flex: `${size} 1 min(100%, ${min * size}px)`, minWidth: 0 }}>{placed(p, c.key)}</Box>
        })}
      </Box>
    )
  }
  return (
    <Grid container spacing={(p.props.spacing as number) ?? 2} columns={(p.props.columns as number) ?? 12} sx={sxOf(p)}>
      {(p.node.children ?? []).map((c) => (
        <Grid key={c.key} size={(c.props?.size as number) ?? 12}>
          {placed(p, c.key)}
        </Grid>
      ))}
    </Grid>
  )
}

// upTo: as tall as what it holds, up to a share of the column it is in, then
// scrolling (forge 099-083)
const upToOf = (p: P) => (typeof p.props.upTo === 'number' ? { flex: '0 1 auto', minHeight: 0, maxHeight: `${p.props.upTo}%`, overflow: 'auto' } : undefined)

export function MuiBox(p: P) {
  const alone = useInPlace() && (p.node.children ?? []).length === 1
  return (
    <Box sx={{ ...(alone ? { height: '100%' } : {}), ...fillOf(p), ...growOf(p), ...upToOf(p), ...sxOf(p) }}>
      <PlaceContext.Provider value={alone}>{p.children}</PlaceContext.Provider>
    </Box>
  )
}

export function MuiCard(p: P) {
  const actions = p.slot('actions')
  const media = p.slot('media')
  // Beside others in a grid it ends where they do, its actions at the bottom
  // (forge 099-138)
  const inPlace = useInPlace()
  const rest = inPlace ? { flex: '1 1 auto' } : undefined
  const inside = (
    <>
      {media}
      {(p.props.title !== undefined || p.props.subtitle !== undefined) && (
        <CardHeader title={str(p.props.title)} subheader={p.props.subtitle ? str(p.props.subtitle) : undefined} slotProps={{ title: { variant: 'subtitle1' } }} sx={{ pb: 0 }} />
      )}
      <CardContent>{p.children}</CardContent>
    </>
  )
  return (
    <Card variant={(p.props.variant as 'elevation' | 'outlined') ?? 'elevation'} sx={{ minWidth: 0, ...(inPlace ? { height: '100%', boxSizing: 'border-box', display: 'flex', flexDirection: 'column' } : {}), ...sxOf(p) }}>
      <PlaceContext.Provider value={false}>
        {p.handles('click') ? (
          <CardActionArea component="div" sx={rest} aria-label={str(p.props.label) || undefined} onClick={() => p.emit('click')}>{inside}</CardActionArea>
        ) : inPlace ? <Box sx={{ ...rest, minWidth: 0 }}>{inside}</Box> : inside}
        {actions.length > 0 && <CardActions>{actions}</CardActions>}
      </PlaceContext.Provider>
    </Card>
  )
}

export function MuiDivider(p: P) {
  const vertical = p.props.orientation === 'vertical'
  return <Divider orientation={vertical ? 'vertical' : 'horizontal'} flexItem={vertical} />
}

// Text kept to one line, cut with an ellipsis; a press shows the whole of
// it, another folds it again (forge 68w-2)
function OneLine({ p }: { p: P }) {
  const [open, setOpen] = useState(false)
  const compact = useCompact()
  const inRow = useInPressedRow()
  if (!str(p.props.text)) return null
  if (inRow) {
    return <Typography variant={(p.props.variant as 'body1') ?? 'body1'} color={p.props.color as string} noWrap title={str(p.props.text)} sx={sxOf(p)}>{str(p.props.text)}</Typography>
  }
  return (
    <Box component="button" type="button" aria-expanded={open} onClick={() => setOpen((o) => !o)}
      sx={{ display: 'block', width: '100%', minWidth: 0, minHeight: compact ? TOUCH : undefined, p: 0, border: 0, bgcolor: 'transparent', textAlign: 'left', cursor: 'pointer', font: 'inherit', color: 'inherit', ...sxOf(p) }}>
      <Typography component="span" variant={(p.props.variant as 'body1') ?? 'body1'} color={p.props.color as string} noWrap={!open} sx={{ display: 'block', overflowWrap: 'anywhere' }}>
        {str(p.props.text)}
      </Typography>
    </Box>
  )
}

export function MuiText(p: P) {
  if (p.props.oneLine) return <OneLine p={p} />
  return <PlainText {...p} />
}

// A text with the words looked for in bold (forge 81a-8)
function marked(text: string, words: unknown): ReactNode {
  const parts = markParts(text, words)
  return parts.length < 2 && !parts[0]?.marked ? text : parts.map((x, i) => (x.marked ? <Box key={i} component="mark" sx={{ bgcolor: 'transparent', color: 'text.primary', fontWeight: 700 }}>{x.text}</Box> : x.text))
}

function PlainText(p: P) {
  // A time before the text, in the viewer's zone (forge 40h follow-up)
  const time = p.props.time ? timeText(p.props.time, (p.props.timeFormat as TimeFormat) ?? 'dateTime') : ''
  return (
    <Typography variant={(p.props.variant as 'body1') ?? 'body1'} color={p.props.color as string}
      sx={p.props.lines ? { whiteSpace: 'pre-wrap', overflowWrap: 'anywhere', ...sxOf(p) } : sxOf(p)}
      title={time ? timeTitle(p.props.time) : undefined}>
      {time}{marked(str(p.props.text), p.props.mark)}
    </Typography>
  )
}

export function MuiHeading(p: P) {
  const level = Math.min(Math.max(Number(p.props.level ?? 2), 1), 6)
  return (
    <Typography variant={`h${level}` as 'h1'} component={`h${level}` as 'h1'} sx={{ fontSize: undefined, ...sxOf(p) }}>
      {str(p.props.text)}
    </Typography>
  )
}

export function MuiMarkdown(p: P) {
  const { registry } = useUiHost()
  const sources = sourcesOf(p.props.citations)
  const citations = sources.length > 0
    ? {
        titles: Array.from({ length: sources[sources.length - 1].number }, (_, i) => sources.find((s) => s.number === i + 1)?.title ?? ''),
        onCite: (n: number) => {
          const cited = sources.find((s) => s.number === n)
          if (registry && cited) openSegment(registry, cited)
        },
      }
    : undefined
  const h = p.props.highlight as { text?: unknown; line?: unknown } | undefined
  const highlight = h && typeof h.text === 'string' && h.text ? { text: h.text, line: typeof h.line === 'number' ? h.line : undefined } : undefined
  // The library file the text is, whose pictures and linked files lie beside it
  const tenant = useLiveTenant()
  const file = (p.props.file ?? {}) as { space?: unknown; volume?: unknown; path?: unknown }
  const [space, volume, path] = [str(file.space), str(file.volume), str(file.path)]
  const picture = useMemo(
    () => (space && volume && path ? (url: string) => MessageFiles.libraryPicture(tenant, { space, volume, path }, url) : undefined),
    [tenant, space, volume, path],
  )
  const text = str(p.props.text)
  const onLink = p.handles('open') && volume && path
    ? (url: string) => {
        const to = follow(volume, path, text, url)
        if (to) p.emit('open', { path: to })
        return to !== undefined
      }
    : undefined
  return (
    <MarkdownText text={text} picture={picture} onLink={onLink} start={volume && path ? (shown) => arrive(volume, path, shown) : undefined} highlight={highlight} citations={citations}
      onSelectText={p.handles('select') ? (sel) => p.emit('select', { text: sel.text, context: sel.context }) : undefined} />
  )
}

export function MuiIcon(p: P) {
  return <NamedIcon name={str(p.props.name)} fontSize={(p.props.fontSize as 'small') ?? 'medium'} sx={{ color: p.props.color as string }} />
}

export function MuiAvatar(p: P) {
  const name = str(p.props.name)
  return (
    <Avatar src={p.props.src as string | undefined} alt={name} sx={{ bgcolor: p.props.color as string }}>
      {name.slice(0, 1).toUpperCase()}
    </Avatar>
  )
}

export function MuiImage(p: P) {
  const src = imageSrc(p.props.src)
  const width = typeof p.props.width === 'number' ? p.props.width : undefined
  const height = typeof p.props.height === 'number' ? p.props.height : undefined
  if (!src) return null
  if (p.props.cover === true) return <Box component="img" src={src} alt={str(p.props.alt)} sx={{ width: '100%', height: height ?? 140, objectFit: 'cover', display: 'block', borderRadius: p.props.rounded ? 1 : 0 }} />
  return <Box component="img" src={src} alt={str(p.props.alt)} sx={{ width, height, maxWidth: '100%', objectFit: 'contain', display: 'block', borderRadius: p.props.rounded ? 1 : 0 }} />
}

// A recording's player (forge 73b-1): the browser's own controls. It plays
// from a moment when from's n changes, as a transcript's line asks (forge
// 63c-5b), and never by itself when it is first shown.
export function MuiAudio(p: P) {
  const src = imageSrc(p.props.src)
  const from = p.props.from as { seconds?: number; n?: number } | undefined
  const player = useRef<HTMLAudioElement>(null)
  const asked = useRef(from?.n)
  useEffect(() => {
    const el = player.current
    if (!el || from?.n === undefined || from.n === asked.current) return
    asked.current = from.n
    el.currentTime = Math.max(0, Number(from.seconds) || 0)
    el.play().catch(() => undefined) // the browser may refuse; the controls are there
  }, [from?.n, from?.seconds])
  if (!src || src.startsWith('data:')) return null
  return <Box component="audio" ref={player} controls preload="metadata" src={src} aria-label={str(p.props.label)} sx={{ width: '100%', maxWidth: 420, height: 40, display: 'block' }} />
}

export function MuiChip(p: P) {
  return (
    <Chip label={str(p.props.label)} color={(p.props.color as 'default') ?? 'default'} variant={(p.props.variant as 'filled') ?? 'filled'} size="small"
      onClick={p.handles('click') ? () => p.emit('click') : undefined} onDelete={p.handles('delete') ? () => p.emit('delete') : undefined} />
  )
}

export function MuiBadge(p: P) {
  return (
    <Badge badgeContent={p.props.content as string} color={(p.props.color as 'primary') ?? 'primary'} variant={p.props.dot ? 'dot' : 'standard'}>
      {p.children}
    </Badge>
  )
}

// An input's value: controlled by its binding when it has one, otherwise
// held here, starting from the server's value and following it when it
// changes (a prefab's prop, read at render), so it can still be typed in
function useValue<T>(p: P, initial: T, send: (v: T) => void = (v) => p.emit('change', { value: v }), echo?: (server: T | undefined) => boolean): [T, (v: T) => void] {
  const server = p.props.value as T | undefined
  const [own, setOwn] = useState<T>(server ?? initial)
  const [seen, setSeen] = useState(server)
  if (server !== seen) {
    setSeen(server)
    if (!echo?.(server)) setOwn(server ?? initial)
  }
  const bound = p.node.bind?.value !== undefined
  const value = bound ? ((p.props.value as T) ?? initial) : own
  return [
    value,
    (v: T) => {
      if (!p.setLocal('value', v)) setOwn(v)
      send(v)
    },
  ]
}

// A change sent once typing pauses for debounce milliseconds (every
// change when it is 0), or at once with flush: when the field is left or
// submitted, so that a button pressed right after typing comes after it
function useDebounced(p: P, event: string, told?: (v: unknown) => void): { send: (v: unknown) => void; flush: () => void } {
  const waiting = useRef<{ timer: ReturnType<typeof setTimeout>; value: unknown }>(undefined)
  const ms = Number(p.props.debounce ?? 0)
  const flush = () => {
    if (!waiting.current) return
    clearTimeout(waiting.current.timer)
    const { value } = waiting.current
    waiting.current = undefined
    told?.(value)
    p.emit(event, { value })
  }
  return {
    send: (value) => {
      clearTimeout(waiting.current?.timer)
      waiting.current = undefined
      if (ms > 0) waiting.current = { timer: setTimeout(flush, ms), value }
      else p.emit(event, { value })
    },
    flush,
  }
}

export function MuiTextField(p: P) {
  // What was told to the server and not yet heard back: its own words come
  // back late, and must not take away what is typed by then (forge 099-083)
  const [sent, setSent] = useState<unknown[]>([])
  // Nor may a value that comes while a word is being typed (part 97h-1)
  const [typing, setTyping] = useState(false)
  const change = useDebounced(p, 'change', (v) => {
    setTyping(false)
    setSent((s) => [...s.slice(-50), v])
  })
  const type = (v: string) => {
    if (Number(p.props.debounce ?? 0) > 0) setTyping(true)
    change.send(v)
  }
  const [value, setValue] = useValue<string>(p, '', type, (server) => {
    const at = sent.indexOf(server)
    if (at < 0 && typing) return true
    setSent(at >= 0 ? sent.slice(at + 1) : [])
    return at >= 0
  })
  const multiline = !!p.props.multiline
  const mentions = (p.props.mentions as Mentionable[] | undefined) ?? []
  const anchor = useRef<HTMLDivElement>(null)
  const input = useRef<HTMLInputElement | HTMLTextAreaElement | null>(null)
  // The field that has the cursor from the start had it before it listened
  const selects = !!p.props.selectOnFocus
  useEffect(() => {
    if (selects && document.activeElement === input.current) input.current?.select()
  }, [selects])
  const [caret, setCaret] = useState(0)
  const [active, setActive] = useState(0)
  const [dismissed, setDismissed] = useState(false)
  // The @ member menu (forge 30e): shown while a mention is being typed
  const query = mentions.length > 0 && !dismissed ? mentionQuery(value ?? '', caret) : undefined
  const choices = query ? mentionOptions(mentions, query.query) : []
  const open = choices.length > 0
  const compact = useCompact()
  const withEmoji = p.props.emoji === true
  const emoji = useShortcodes({ text: value ?? '', setText: setValue, input, enabled: withEmoji })
  const pick = (m: Mentionable) => {
    if (!query) return
    const next = pickMention(value ?? '', caret, query, m.value)
    setValue(next.text)
    setCaret(next.caret)
    setActive(0)
    requestAnimationFrame(() => input.current?.setSelectionRange(next.caret, next.caret))
  }
  const track = (el: HTMLInputElement | HTMLTextAreaElement) => {
    input.current = el
    setCaret(el.selectionStart ?? el.value.length)
  }
  return (
    <>
      <TextField ref={anchor} size="small" autoFocus={p.props.autoFocus === true} fullWidth={!!p.props.fullWidth} label={p.props.label as string} placeholder={p.props.placeholder as string} value={value ?? ''}
        multiline={multiline} minRows={multiline ? ((p.props.rows as number) ?? 3) : undefined} maxRows={multiline ? (p.props.maxRows as number | undefined) : undefined}
        helperText={p.props.helperText as string} error={!!p.props.error} disabled={!!p.props.disabled}
        onChange={(e) => {
          setDismissed(false)
          setActive(0)
          track(e.target)
          if (!emoji.typed(e.target.value, e.target.selectionStart ?? e.target.value.length)) setValue(e.target.value)
        }}
        onSelect={(e) => {
          const el = e.target as HTMLInputElement
          track(el)
          emoji.moved(el.value, el.selectionStart ?? el.value.length)
        }}
        onFocus={(e) => {
          if (withEmoji) warmEmoji()
          if (p.props.selectOnFocus) e.target.select()
        }}
        onBlur={() => {
          emoji.close()
          change.flush()
          p.emit('blur', { value })
        }}
        slotProps={withEmoji && !compact ? { input: { endAdornment: <Box sx={{ alignSelf: multiline ? 'flex-end' : 'center', mr: -0.5 }}><EmojiButton disabled={!!p.props.disabled} onPick={emoji.insert} /></Box> } } : undefined}
        inputRef={input}
        onKeyDown={(e) => {
          if (emoji.key(e)) return
          if (open) {
            if (e.key === 'ArrowDown' || e.key === 'ArrowUp') {
              e.preventDefault()
              setActive((a) => (a + (e.key === 'ArrowDown' ? 1 : choices.length - 1)) % choices.length)
              return
            }
            if (e.key === 'Enter' || e.key === 'Tab') {
              e.preventDefault()
              pick(choices[Math.min(active, choices.length - 1)])
              return
            }
            if (e.key === 'Escape') {
              e.preventDefault()
              setDismissed(true)
              return
            }
          }
          if (e.key === 'Enter' && (!multiline || e.ctrlKey || e.metaKey)) {
            e.preventDefault()
            change.flush()
            p.emit('submit', { value })
            // The payload was read as it was sent (forge 18c: a message box)
            if (p.props.clearOnSubmit) setValue('')
          }
        }}
      />
      <Popper open={emoji.items.length > 0 && !open} anchorEl={anchor.current} placement="bottom-start" sx={{ zIndex: 1400 }}>
        <Paper elevation={6} sx={{ minWidth: 220, maxHeight: 300, overflow: 'auto' }}>
          <EmojiMenu items={emoji.items} active={emoji.active} onChoose={emoji.choose} />
        </Paper>
      </Popper>
      <Popper open={open} anchorEl={anchor.current} placement="bottom-start" sx={{ zIndex: 1400 }}>
        <Paper elevation={6} role="listbox" aria-label="Mention" sx={{ minWidth: 180 }}>
          <MenuList dense>
            {choices.map((m, i) => (
              <MenuItem key={m.value} selected={i === active} onMouseDown={(e) => { e.preventDefault(); pick(m) }}>
                {m.label ?? m.value}
              </MenuItem>
            ))}
          </MenuList>
        </Paper>
      </Popper>
    </>
  )
}

// One emoji, chosen from the picker: a field holding it, or a button that
// only reports what was picked (a reaction)
export function MuiEmojiPicker(p: P) {
  const [value, setValue] = useValue<string>(p, '')
  const compact = useCompact()
  const closeSheet = useSheetClose()
  const label = str(p.props.label) || undefined
  if (p.props.variant === 'button') {
    return <EmojiButton reaction label={label ?? 'Add reaction'} disabled={!!p.props.disabled} size={compact ? TOUCH : undefined}
      onPick={(char) => {
        p.emit('change', { value: char })
        closeSheet?.()
      }} />
  }
  return <EmojiField label={label} value={str(value)} placeholder={p.props.placeholder as string} disabled={!!p.props.disabled} onChange={setValue} />
}

export function MuiNumber(p: P) {
  const [value, setValue] = useValue<number | ''>(p, '')
  // A browser makes a number field only as wide as its largest number (max), which cut its label off. It is wide enough for the
  // label, up to a phone's width; a label too long for that inside the empty field stays above it, where it is smaller.
  const labelWidth = str(p.props.label).length * 8 + 32
  const shrink = labelWidth > 280 || undefined
  return (
    <TextField size="small" type="number" label={p.props.label as string} value={value ?? ''} disabled={!!p.props.disabled}
      sx={{ minWidth: Math.min(labelWidth, 280) }}
      slotProps={{ htmlInput: { min: p.props.min, max: p.props.max, step: p.props.step }, inputLabel: { shrink } }}
      onChange={(e) => setValue(e.target.value === '' ? '' : Number(e.target.value))}
      onKeyDown={(e) => e.key === 'Enter' && p.emit('submit', { value })} />
  )
}

interface Option {
  value: string
  label?: string
}

export function MuiSelect(p: P) {
  const [value, setValue] = useValue<string>(p, '')
  const options = (p.props.options as Option[]) ?? []
  const id = `ui-${p.path.join('-')}`
  // Wide enough for its label beside the arrow (a long label was cut off)
  const minWidth = Math.max(160, str(p.props.label).length * 8 + 64)
  // An empty value that is a choice of its own is shown as one, not as nothing picked
  const empty = options.some((o) => o.value === '' && !!o.label) || undefined
  return (
    <FormControl size="small" sx={{ minWidth }} disabled={!!p.props.disabled}>
      <InputLabel id={id} shrink={empty}>
        {str(p.props.label)}
      </InputLabel>
      <Select labelId={id} label={str(p.props.label)} displayEmpty={empty} notched={empty} value={value ?? ''} onChange={(e) => setValue(String(e.target.value))}>
        {options.map((o) => (
          <MenuItem key={o.value} value={o.value}>
            {o.label ?? o.value}
          </MenuItem>
        ))}
      </Select>
    </FormControl>
  )
}

function useChecked(p: P): [boolean, (v: boolean) => void] {
  const [own, setOwn] = useState(false)
  const checked = p.props.checked !== undefined ? !!p.props.checked : own
  return [
    checked,
    (v) => {
      if (!p.setLocal('checked', v)) setOwn(v)
      p.emit('change', { value: v })
    },
  ]
}

export function MuiCheckbox(p: P) {
  const [checked, set] = useChecked(p)
  return <FormControlLabel label={str(p.props.label)} disabled={!!p.props.disabled} control={<Checkbox checked={checked} onChange={(e) => set(e.target.checked)} />} />
}

export function MuiSwitch(p: P) {
  const [checked, set] = useChecked(p)
  return <FormControlLabel label={str(p.props.label)} disabled={!!p.props.disabled} control={<Switch checked={checked} onChange={(e) => set(e.target.checked)} />} />
}

export function MuiDate(p: P) {
  const [value, setValue] = useValue<string>(p, '')
  const type = p.props.mode === 'time' ? 'time' : p.props.mode === 'datetime' ? 'datetime-local' : 'date'
  return (
    <TextField size="small" type={type} label={p.props.label as string} value={value ?? ''} disabled={!!p.props.disabled}
      slotProps={{ inputLabel: { shrink: true } }} onChange={(e) => setValue(e.target.value)} />
  )
}

export function MuiAutocomplete(p: P) {
  const options = (p.props.options as Option[]) ?? []
  const multiple = !!p.props.multiple
  const [value, setValue] = useValue<string | string[] | null>(p, multiple ? [] : null)
  const byValue = new Map(options.map((o) => [o.value, o]))
  const toOption = (v: string) => byValue.get(v) ?? { value: v }
  return (
    <Autocomplete<Option, boolean, false, boolean>
      size="small" multiple={multiple} freeSolo={!!p.props.freeSolo} disabled={!!p.props.disabled} sx={{ minWidth: 220 }}
      options={options}
      getOptionLabel={(o: Option | string) => (typeof o === 'string' ? o : (o.label ?? o.value))}
      isOptionEqualToValue={(a: Option | string, b: Option | string) => (typeof a === 'string' ? a : a.value) === (typeof b === 'string' ? b : b.value)}
      value={(multiple ? ((value as string[]) ?? []).map(toOption) : value ? toOption(value as string) : null) as never}
      onChange={(_, v) => {
        const pick = (o: Option | string) => (typeof o === 'string' ? o : o.value)
        setValue(Array.isArray(v) ? v.map(pick) : v ? pick(v as Option | string) : null)
      }}
      onInputChange={(_, text, reason) => reason === 'input' && p.emit('input', { value: text })}
      renderInput={(params) => <TextField {...params} label={p.props.label as string} />}
    />
  )
}

export function MuiButton(p: P) {
  const compact = useCompact()
  // A name reads as it is written; a large one is a heading and gives no way
  const heads = p.props.plain && p.props.size === 'large'
  const plain = p.props.plain ? { textTransform: 'none', minWidth: 0, maxWidth: '100%', textAlign: 'left', lineHeight: 1.4, ...(heads ? { fontSize: 'h6.fontSize', flexShrink: 0 } : {}) } as const : {}
  return (
    <Button sx={{ ...(compact ? { minHeight: TOUCH } : {}), ...plain, ...(p.props.flush ? { ml: -1 } : {}) }} size={p.props.size as 'medium'} variant={(p.props.variant as 'text') ?? 'text'} color={(p.props.color as 'primary') ?? 'primary'} disabled={!!p.props.disabled}
      startIcon={p.props.icon ? <NamedIcon name={str(p.props.icon)} /> : undefined} onClick={() => p.emit('click')}>
      {str(p.props.label)}
    </Button>
  )
}

export function MuiIconButton(p: P) {
  const title = str(p.props.title)
  const compact = useCompact()
  return (
    <Tooltip title={title}>
      <span>
        <IconButton aria-label={title} size={compact ? 'medium' : 'small'} sx={compact ? { minWidth: TOUCH, minHeight: TOUCH } : undefined} color={(p.props.color as 'default') ?? 'default'} disabled={!!p.props.disabled} onClick={() => p.emit('click')}>
          <NamedIcon name={str(p.props.icon)} fontSize="small" />
        </IconButton>
      </span>
    </Tooltip>
  )
}

// Actions beside each other, or on a phone behind one ⋮ that opens them as a
// sheet: the quick slot's in a row on top, the rest one under another, any
// press closing it (forge 68w-2). corner puts the ⋮ in the bottom right
// corner of the list row the actions are in, so it takes no line of its own.
// size small draws the row quieter than the text above it (forge 68w-4); the
// phone's sheet keeps its touch targets.
const SMALL_ACTIONS = {
  '& .MuiButton-root': { fontSize: '0.75rem', lineHeight: 1.5, minWidth: 0, minHeight: 24, px: 0.75, py: 0.25 },
  '& .MuiButton-startIcon': { ml: 0, mr: 0.5 },
  '& .MuiButton-startIcon > *:nth-of-type(1)': { fontSize: '1rem' },
  '& .MuiIconButton-root': { p: 0.5 },
  '& .MuiIconButton-root .MuiSvgIcon-root': { fontSize: '1rem' },
}

export function MuiActions(p: P) {
  const compact = useCompact()
  const [open, setOpen] = useState(false)
  const quick = p.slot('quick')
  if (!compact)
    return (
      <Stack direction="row" spacing={(p.props.spacing as number) ?? 0} useFlexGap sx={{ alignItems: 'center', flexWrap: 'wrap', ...(p.props.size === 'small' ? SMALL_ACTIONS : {}), ...sxOf(p) }}>
        {quick}
        {p.children}
      </Stack>
    )
  if (quick.length === 0 && p.children.length === 0) return null
  const title = str(p.props.title) || 'Actions'
  return (
    <>
      <IconButton aria-label={title} aria-haspopup="dialog" aria-expanded={open} onClick={() => setOpen(true)}
        sx={{ width: TOUCH, height: TOUCH, flexShrink: 0, color: 'text.secondary', ...(p.props.corner ? { position: 'absolute', right: 0, bottom: 0 } : {}) }}>
        <NamedIcon name="more_vert" fontSize="small" />
      </IconButton>
      <Drawer anchor="bottom" open={open} onClose={() => setOpen(false)}
        slotProps={{ paper: { 'aria-label': title, sx: { borderTopLeftRadius: 12, borderTopRightRadius: 12, maxHeight: '80dvh', pb: 'env(safe-area-inset-bottom)' } } }}>
        {/* The press reaches the action first, then closes the sheet; a
            picker keeps it open until something is picked */}
        <SheetContext value={() => setOpen(false)}>
        <Box data-compact="actions" onClick={(e) => (e.target as HTMLElement).closest('button:not([data-keeps-sheet])') && setOpen(false)}
          sx={{ p: 1, '& .MuiButton-root': { minHeight: 48, px: 2, fontSize: '1rem', textTransform: 'none', color: 'text.primary' } }}>
          {quick.length > 0 && (
            <Box sx={{ display: 'flex', gap: 1, pb: 1, mb: 1, borderBottom: 1, borderColor: 'divider', '& .MuiButton-root': { fontSize: '1.5rem' } }}>{quick}</Box>
          )}
          <Box sx={{ display: 'flex', flexDirection: 'column', '& .MuiStack-root': { flexDirection: 'column', alignItems: 'stretch', gap: 0 }, '& .MuiButton-root': { justifyContent: 'flex-start', width: '100%' } }}>{p.children}</Box>
        </Box>
        </SheetContext>
      </Drawer>
    </>
  )
}

export function MuiMenu(p: P) {
  const [anchor, setAnchor] = useState<HTMLElement | null>(null)
  const items = (p.props.items as { id: string; label?: string; icon?: string }[]) ?? []
  const label = str(p.props.label)
  return (
    <>
      {label ? (
        <Button size="small" startIcon={p.props.icon ? <NamedIcon name={str(p.props.icon)} /> : undefined} onClick={(e) => setAnchor(e.currentTarget)}>
          {label}
        </Button>
      ) : (
        <IconButton size="small" title={str(p.props.title) || undefined} aria-label={str(p.props.title) || 'Menu'} onClick={(e) => setAnchor(e.currentTarget)}>
          <NamedIcon name={str(p.props.icon) || 'more_vert'} fontSize="small" />
        </IconButton>
      )}
      <Menu anchorEl={anchor} open={!!anchor} onClose={() => setAnchor(null)}>
        {items.map((i) => (
          <MenuItem key={i.id} onClick={() => { setAnchor(null); p.emit('select', { id: i.id }) }}>
            {i.icon && (
              <ListItemIcon>
                <NamedIcon name={i.icon} fontSize="small" />
              </ListItemIcon>
            )}
            {i.label ?? i.id}
          </MenuItem>
        ))}
      </Menu>
    </>
  )
}

// A list item: a header is a section title, not clickable; count is a
// trailing number (unread mail), bold when above 0 (forge 07o); indent nests
// an item under the one above (forge 7p-5); items of one drag group are
// dragged among each other (forge 26m-4)
interface ListItemDef {
  id: string
  primary?: string
  secondary?: string
  icon?: string
  count?: number
  date?: string
  dateLabel?: string
  header?: boolean
  indent?: number
  menu?: ListAction[]
  action?: ListAction
  favorite?: Favorite
  drag?: string
  // The rows of another list it takes, by their word (forge 7s-5)
  accepts?: string
}

// How many items or rows a list or table has before it offers a search
// (forge 89i), unless its search prop says always or never
const SEARCHED = 10
const offers = (p: P, needed: boolean) => p.props.search === true || (needed && p.props.search !== false)

// An item with its date written as the reader writes dates, as a card's is
function dated(i: ListItemDef): ListItemDef {
  if (!i.date) return i
  const day = valueText({ type: /^\d{4}-\d\d-\d\d$/.test(i.date) ? 'date' : 'dateTime' } as Field, i.date)
  const date = i.dateLabel ? `${i.dateLabel} ${day}` : day
  return i.primary === undefined ? { ...i, primary: date } : { ...i, secondary: [date, i.secondary].filter(Boolean).join(' · ') }
}

export function MuiList(p: P) {
  const given = ((p.props.items as ListItemDef[]) ?? []).map(dated)
  const order = useRowOrder(given.map((i) => ({ id: i.id, group: i.drag || undefined, item: i })), (m) => p.emit('move', { ...m }))
  const caught = useCatch((id, c) => p.emit('drop', { id, dropped: c.ids, next: c.next }))
  const items = order.rows.map((r) => r.item)
  const compact = useCompact()
  const frame = useRef<HTMLDivElement>(null)
  // An item is found by its section's title too, which stands under it while
  // searching, since what is found is ordered by how well it matches
  const section = new Map<string, string>()
  let title = ''
  for (const i of items) {
    if (i.header) title = i.primary ?? i.id
    else section.set(i.id, title)
  }
  const { shown, searching, needed, box } = useListSearch(items.filter((i) => !i.header), (i) => ({ id: i.id, title: i.primary ?? i.id, text: `${i.secondary ?? ''} ${section.get(i.id) ?? ''}` }), { min: SEARCHED })
  const itemMenu = useItemMenu((id, action) => {
    // a dragged item's up and down are moves, as Alt+Up and Alt+Down are
    const moves = (action === 'up' || action === 'down') && items.some((i) => i.id === id && i.drag)
    if (moves) order.moveBy(id, action === 'up' ? -1 : 1)
    else p.emit('action', { id, action })
  })
  const list = (
    <List dense={!!p.props.dense && !compact} disablePadding sx={p.props.flush ? { mx: -2 } : undefined}>
      {(searching ? shown : items).map((i) =>
        i.header ? (
          <ListSubheader key={i.id} disableSticky {...itemMenu.on(i)} sx={{ bgcolor: 'transparent', lineHeight: 2.5, mt: 1, ...moreOn }}>
            {i.primary ?? i.id}
            {itemMenu.more(i)}
          </ListSubheader>
        ) : (
          <ListItemButton
            key={i.id}
            selected={p.props.selected === i.id}
            // the selected item's id is the list's value for a guide's field until (170k-8)
            aria-current={p.props.selected === i.id ? 'true' : undefined}
            data-value={i.id}
            sx={{ ...moreOn, ...(i.indent && !searching ? { pl: 2 + 2 * Math.min(Math.max(i.indent, 0), 3) } : {}), ...(compact ? { minHeight: TOUCH + 4 } : {}) }}
            onClick={() => !itemMenu.pressed() && p.emit('select', { id: i.id })}
            onDoubleClick={() => p.emit('open', { id: i.id })}
            {...itemMenu.on(i)}
            {...caught(i.id, i.accepts, searching ? {} : order.on({ id: i.id, group: i.drag || undefined }))}
          >
            {i.icon && (
              <ListItemIcon sx={{ minWidth: 36 }}>
                <NamedIcon name={i.icon} />
              </ListItemIcon>
            )}
            <ListItemText primary={i.primary ?? i.id} secondary={i.secondary || (searching && section.get(i.id)) || undefined} sx={i.action ? { flex: '0 1 auto' } : undefined} slotProps={{ primary: { noWrap: true, sx: { fontWeight: i.count ? 600 : undefined } } }} />
            {i.action && <ItemAction action={i.action} compact={compact} run={(action) => p.emit('action', { id: i.id, action })} />}
            {!!i.count && (
              <Typography variant="caption" sx={{ fontWeight: 600, ml: 1 }} data-count>
                {i.count}
              </Typography>
            )}
            {itemMenu.more(i)}
          </ListItemButton>
        ),
      )}
    </List>
  )
  if (!offers(p, needed)) return <>{list}{itemMenu.menu}</>
  return (
    <Box ref={frame}>
      <ListSearchBox {...box} sx={{ mb: 1 }} autoFocus={p.props.autoFocus === true}
        onKeyDown={(e) => {
          // Enter takes what was found first; the arrow goes into the list
          const first = searching ? shown[0] : undefined
          if (e.key === 'Enter' && first) {
            e.preventDefault()
            p.emit('select', { id: first.id })
          } else if (e.key === 'ArrowDown') {
            e.preventDefault()
            frame.current?.querySelector<HTMLElement>('.MuiListItemButton-root')?.focus()
          }
        }} />
      {list}
      {itemMenu.menu}
    </Box>
  )
}

// mui.bottomNav: a phone's bottom tabs (forge 87a-2)
export function MuiBottomNav(p: P) {
  const items = ((p.props.items as ListItemDef[]) ?? []).slice(0, 5)
  return (
    <Paper square elevation={3} sx={{ pb: 'env(safe-area-inset-bottom)' }}>
      <BottomNavigation showLabels value={str(p.props.selected) || false} onChange={(_, id: string) => p.emit('select', { id })}>
        {items.map((i) => (
          <BottomNavigationAction
            key={i.id}
            value={i.id}
            label={i.primary ?? i.id}
            sx={{ minWidth: 0, minHeight: TOUCH + 12 }}
            icon={
              <Badge badgeContent={i.count || 0} color="primary" max={99}>
                <NamedIcon name={i.icon || 'circle'} />
              </Badge>
            }
          />
        ))}
      </BottomNavigation>
    </Paper>
  )
}

export interface Column {
  align?: 'left' | 'right'
  field: string
  title?: string
  width?: number
  sortable?: boolean
  sortField?: string
  type?: 'text' | 'number' | 'bool' | 'date' | 'dateTime' | 'enum' | 'actions' | 'editor' | 'file' | 'person'
  editable?: boolean
  recordField?: Field
  actions?: { id: string; label?: string; icon?: string }[]
  menu?: boolean // the actions behind one ⋮ (forge 099-085)
  options?: { value: string; label?: string }[]
  // A number's format, as mui.chart's (number groups digits: 109,000), and
  // currency; without one the value shows as it is
  format?: Format
  currency?: string
}

// at reads a row's value by a dotted path.
function at(row: Record<string, unknown>, path: string): unknown {
  let v: unknown = row
  for (const part of path.split('.')) {
    if (v === null || typeof v !== 'object') return undefined
    v = (v as Record<string, unknown>)[part]
  }
  return v
}

// A row's actions behind one ⋮ (forge 099-085). A press on it, its menu or
// what is behind the menu never reaches the row, which would open it.
function RowMenu({ actions, run }: { actions: NonNullable<Column['actions']>; run: (action: string) => void }) {
  const compact = useCompact()
  const [anchor, setAnchor] = useState<HTMLElement | null>(null)
  const only = (e: { stopPropagation(): void }) => e.stopPropagation()
  if (actions.length === 0) return null
  return (
    <Box component="span" onClick={only} onDoubleClick={only}>
      <IconButton size="small" aria-label="More actions" aria-haspopup="menu" aria-expanded={!!anchor} onClick={(e) => setAnchor(e.currentTarget)} sx={compact ? { width: TOUCH, height: TOUCH } : { p: 0.25 }}>
        <NamedIcon name="more_vert" fontSize="small" />
      </IconButton>
      <Menu anchorEl={anchor} open={!!anchor} onClose={() => setAnchor(null)}>
        {actions.map((a) => (
          <MenuItem key={a.id} data-action={a.id} onClick={() => { setAnchor(null); run(a.id) }}>
            {a.icon && (
              <ListItemIcon>
                <NamedIcon name={a.icon} fontSize="small" />
              </ListItemIcon>
            )}
            {a.label ?? a.id}
          </MenuItem>
        ))}
      </Menu>
    </Box>
  )
}

export function TableCellValue({ column, row, rowKey, emit }: { column: Column; row: Record<string, unknown>; rowKey: string; emit: P['emit'] }) {
  const v = at(row, column.field)
  if (column.type === 'actions' && column.menu) {
    return <RowMenu actions={column.actions ?? []} run={(action) => emit('action', { key: rowKey, action })} />
  }
  if (column.type === 'actions') {
    return (
      <Stack direction="row" spacing={0.5}>
        {(column.actions ?? []).map((a) => {
          const send = (e: { stopPropagation(): void }) => {
            e.stopPropagation()
            emit('action', { key: rowKey, action: a.id })
          }
          return a.icon ? (
            <Tooltip key={a.id} title={a.label ?? a.id}>
              <IconButton size="small" aria-label={a.label ?? a.id} onClick={send}><NamedIcon name={a.icon} fontSize="small" /></IconButton>
            </Tooltip>
          ) : (
            <Button key={a.id} size="small" onClick={send}>{a.label ?? a.id}</Button>
          )
        })}
      </Stack>
    )
  }
  if (column.type === 'editor' && column.recordField && !isComputed(column.recordField)) {
    return <EditorCell column={column} field={column.recordField} row={row} rowKey={rowKey} emit={emit} />
  }
  if (column.recordField) {
    const expanded = at(row, `_expanded.${column.recordField.id}`)
    return <FieldDisplay field={column.recordField} value={v} expanded={expanded} entity={str(row._entity) || undefined} record={rowKey} />
  }
  if (column.type === 'bool') {
    return (
      <Checkbox size="small" checked={v === true} disabled={!column.editable} sx={{ p: 0 }}
        slotProps={{ input: { 'aria-label': column.title ?? column.field } }}
        onClick={(e) => e.stopPropagation()}
        onChange={(_, checked) => emit('edit', { key: rowKey, field: column.field, value: checked })} />
    )
  }
  if (column.type === 'enum' && column.options) {
    const o = column.options.find((x) => x.value === v)
    return <>{o?.label ?? str(v)}</>
  }
  if (column.type === 'dateTime' && typeof v === 'string') return <>{new Date(v).toLocaleString()}</>
  if (column.type === 'file') return <>{fileText(v)}</>
  if (column.format && v !== null && v !== undefined && v !== '' && Number.isFinite(Number(v))) {
    return <>{formatValue(Number(v), column.format ?? 'number', column.currency || 'USD')}</>
  }
  if (column.type === 'person' && v != null && v !== '') return <PersonCell user={str(v) ?? ''} />
  return <>{str(v)}</>
}

// A person column's cell (forge 62g-4): a user id as the member's name,
// opening their card; the id itself when they are not a member one may list
function PersonCell({ user }: { user: string }) {
  const members = useMembers()
  const { registry } = useUiHost()
  const m = members.find((x) => x.id === user)
  return <PeopleName user={user} name={m ? m.displayName || m.username : user} registry={registry} dot={false} />
}

// An editor column's cell (forge 30d): the value as record.fieldValue
// shows it until clicked, then record.fieldEditor's input; leaving it or
// pressing Enter (at once for choices) sends edit {key, field, value,
// expect}, expect being the row's _seq when editing began, so a blueprint
// can send record.update with it and someone else's change in between is
// refused rather than overwritten. While editing, a change by someone
// else is named under the input.
function EditorCell({ column, field, row, rowKey, emit }: { column: Column; field: Field; row: Record<string, unknown>; rowKey: string; emit: P['emit'] }) {
  const server = at(row, column.field)
  const seq = row._seq
  const [editing, setEditing] = useState<{ value: unknown; seq: unknown } | null>(null)
  const names = useUserNames()
  const changedBy = editing && editing.seq !== seq ? names.get(str(row._updatedBy)) || 'someone else' : ''
  const send = (value: unknown) => {
    const was = editing
    setEditing(null)
    if (!was || same(value, server)) return
    emit('edit', { key: rowKey, field: field.id, value, expect: was.seq })
  }
  if (!editing) {
    const expanded = at(row, `_expanded.${field.id}`)
    return (
      <Box role="button" tabIndex={0} aria-label={`Edit ${column.title ?? field.name ?? field.id}`} sx={{ minHeight: 20, cursor: 'text' }}
        onClick={(e) => { e.stopPropagation(); setEditing({ value: server, seq }) }}
        onKeyDown={(e) => { if (e.key === 'Enter') setEditing({ value: server, seq }) }}>
        <FieldDisplay field={field} value={server} expanded={expanded} entity={str(row._entity) || undefined} record={rowKey} />
      </Box>
    )
  }
  const textual = ['text', 'longText', 'number', 'decimal', 'money', 'duration', 'json'].includes(field.type)
  return (
    <Box onClick={(e) => e.stopPropagation()} onDoubleClick={(e) => e.stopPropagation()}
      onKeyDown={(e) => { if (e.key === 'Escape') setEditing(null) }}>
      <FieldInput field={field} value={editing.value} label={column.title ?? field.name} entity={str(row._entity) || undefined} record={rowKey}
        problem={changedBy ? `Changed by ${changedBy}` : undefined} open
        onChange={(v) => (textual ? setEditing({ ...editing, value: v }) : send(v))}
        onCommit={() => send(editing.value)} />
    </Box>
  )
}

// What a cell says, for the table's search
function cellText(c: Column, row: Record<string, unknown>, names: Map<string, string>): string {
  const v = at(row, c.field)
  const options = c.options ?? c.recordField?.options?.map((o) => ({ value: o.id, label: o.name }))
  const say = (x: unknown): string => {
    if (x === null || x === undefined || typeof x === 'boolean') return ''
    if (Array.isArray(x)) return x.map(say).join(' ')
    if (typeof x === 'object') {
      const o = x as Record<string, unknown>
      return say(o._title ?? o.displayName ?? o.title ?? o.name)
    }
    return options?.find((o) => o.value === x)?.label ?? names.get(String(x)) ?? String(x)
  }
  const related = c.recordField && at(row, `_expanded.${c.recordField.id}`)
  return say(related ?? v)
}

// The most rows a search asks the server for when it holds only the first
const SEARCH_ROWS = 1000

export function MuiTable(p: P) {
  const compact = useCompact()
  const columns = ((p.props.columns as Column[]) ?? []).filter((c) => c.type !== 'actions')
  const rows = (p.props.rows as Record<string, unknown>[]) ?? []
  const names = useUserNames()
  const rowKey = str(p.props.rowKey) || 'id'
  // Rows put in another order by hand (forge 099-169): only while the table is
  // in its own order, so not one sorted by a column
  const reorder = p.props.reorder === true && p.handles('move') && !p.props.sort
  const order = useRowOrder(rows.map((row, i) => ({ id: str(row[rowKey] ?? i), group: reorder ? 'rows' : undefined, row })), (m) => p.emit('move', { ...m }))
  const keyed = order.rows.map(({ row, id }) => ({ row, key: id }))
  const { shown, searching, needed, box } = useListSearch(keyed, ({ row, key }) => {
    const [first, ...rest] = columns.map((c) => cellText(c, row, names))
    return { id: key, title: first ?? '', text: rest.join(' ') }
  }, { min: SEARCHED })
  const total = (p.props.total as number) ?? rows.length
  // A table holding the first of its rows asks for the rest while searching
  const more = searching && rows.length < Math.min(total, SEARCH_ROWS) && p.handles('page')
  const { emit } = p
  const held = rows.length
  useEffect(() => {
    if (more) emit('page', { offset: held })
    // once for each page that came
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [more, held])
  // A phone draws the rows as cards (forge 87a-2)
  const Rows = compact ? TableCards : TableGrid
  const table = <Rows {...p} shown={shown} searching={searching} order={reorder && !searching ? order : undefined} />
  if (!offers(p, needed)) return table
  return (
    <Box sx={compact && p.props.height === undefined ? { height: '100%', display: 'flex', flexDirection: 'column', '& > :last-child': { flex: 1, minHeight: 240 } } : undefined}>
      <ListSearchBox {...box} sx={{ mb: 1 }} note={searching && held < total ? `The first ${held} rows were searched` : undefined} />
      {table}
    </Box>
  )
}

// toggled is the chosen rows with one more, or one fewer.
const toggled = (selected: Set<string>, key: string) => (selected.has(key) ? [...selected].filter((k) => k !== key) : [...selected, key])

type Order = Pick<ReturnType<typeof useRowOrder>, 'on' | 'moveBy'>
type TableProps = P & { shown: { row: Record<string, unknown>; key: string }[]; searching: boolean; order?: Order }

// What of a row's order its handle takes, and what the row: dragging starts at
// the handle, so that the text in a cell can still be selected
function orderOf(order: Order | undefined, key: string) {
  const { draggable, onDragStart, onDragEnd, onKeyDown, 'aria-keyshortcuts': shortcuts, ...row } = order?.on({ id: key, group: 'rows' }) ?? {}
  return { row, handle: { draggable, onDragEnd, onKeyDown, 'aria-keyshortcuts': shortcuts, onDragStart } }
}

// The handle a row is dragged by; pressed, it offers the same moves, which is
// the way on a touch screen
function RowHandle({ order, rowKey, name, first, last, compact }: { order: Order; rowKey: string; name: string; first: boolean; last: boolean; compact?: boolean }) {
  const [anchor, setAnchor] = useState<HTMLElement | null>(null)
  const { onDragStart, ...handle } = orderOf(order, rowKey).handle
  const only = (e: { stopPropagation(): void }) => e.stopPropagation()
  const move = (by: -1 | 1) => {
    setAnchor(null)
    order.moveBy(rowKey, by)
  }
  return (
    <Box component="span" onClick={only} onDoubleClick={only}>
      <IconButton
        size="small"
        aria-label={`Move ${name}`}
        aria-haspopup="menu"
        aria-expanded={!!anchor}
        {...handle}
        onDragStart={(e) => {
          const row = e.currentTarget.closest('[data-index]')
          if (row) e.dataTransfer.setDragImage(row, 12, 12)
          onDragStart?.(e)
        }}
        onClick={(e) => setAnchor(e.currentTarget)}
        sx={{ cursor: 'grab', color: 'text.secondary', ...(compact ? { width: TOUCH, height: TOUCH } : { p: 0.25 }) }}
      >
        <DragIndicatorIcon fontSize="small" />
      </IconButton>
      <Menu anchorEl={anchor} open={!!anchor} onClose={() => setAnchor(null)}>
        <MenuItem disabled={first} onClick={() => move(-1)}>Move up</MenuItem>
        <MenuItem disabled={last} onClick={() => move(1)}>Move down</MenuItem>
      </Menu>
    </Box>
  )
}

// TableCards draws a table's rows as a list of cards: the first column as
// the card's title, the others as label and value, actions at its foot.
function TableCards({ shown, searching, order, ...p }: TableProps) {
  const columns = (p.props.columns as Column[]) ?? []
  const rows = (p.props.rows as Record<string, unknown>[]) ?? []
  const selection = (p.props.selection as string) ?? 'none'
  const selected = new Set(((p.props.selected as unknown[]) ?? []).map(String))
  const total = (p.props.total as number) ?? rows.length
  const scroller = useRef<HTMLDivElement>(null)
  const virtual = useVirtualizer({ count: shown.length, getScrollElement: () => scroller.current, estimateSize: () => 96, overscan: 6 })
  const items = virtual.getVirtualItems()
  const last = items[items.length - 1]
  if (!searching && last && last.index >= rows.length - 1 && rows.length < total && p.handles('page')) {
    queueMicrotask(() => p.emit('page', { offset: rows.length }))
  }
  const [head, ...rest] = columns.filter((c) => c.type !== 'actions')
  const actions = columns.filter((c) => c.type === 'actions' && !c.menu)
  const menus = columns.filter((c) => c.type === 'actions' && c.menu)
  const names = useUserNames()
  const tap = (key: string) => (selection === 'single' ? p.emit('select', { selected: [key] }) : p.emit('open', { key }))
  return (
    <Box ref={scroller} data-compact="table" sx={{ height: (p.props.height as number) ?? '100%', minHeight: 240, overflow: 'auto' }}>
      <Box sx={{ height: virtual.getTotalSize(), position: 'relative' }}>
        {items.map((v) => {
          const { row, key } = shown[v.index]
          return (
            <div key={key} data-index={v.index} ref={virtual.measureElement} style={{ position: 'absolute', top: 0, left: 0, right: 0, transform: `translateY(${v.start}px)`, padding: '4px 0' }}>
              <Paper variant="outlined" {...orderOf(order, key).row} onClick={() => tap(key)} sx={{ p: 1.5, pl: order ? 6 : undefined, minHeight: TOUCH, cursor: 'pointer', position: 'relative', pr: menus.length > 0 && selection === 'multiple' ? 12 : menus.length > 0 || selection === 'multiple' ? 6 : undefined, borderColor: selected.has(key) ? 'primary.main' : undefined }}>
                {selection === 'multiple' && (
                  <Checkbox checked={selected.has(key)} onClick={(e) => e.stopPropagation()} onChange={() => p.emit('select', { selected: toggled(selected, key) })} slotProps={{ input: { 'aria-label': 'Choose' } }} sx={{ position: 'absolute', top: 0, right: 0, width: TOUCH, height: TOUCH }} />
                )}
                {order && (
                  <Box sx={{ position: 'absolute', top: 0, left: 0 }}>
                    <RowHandle compact order={order} rowKey={key} name={head ? cellText(head, row, names) : key} first={v.index === 0} last={v.index === shown.length - 1} />
                  </Box>
                )}
                {menus.map((c) => (
                  <Box key={c.field} sx={{ position: 'absolute', top: 0, right: selection === 'multiple' ? TOUCH : 0 }}>
                    <TableCellValue column={c} row={row} rowKey={key} emit={p.emit} />
                  </Box>
                ))}
                {head && (
                  <Typography variant="subtitle2" component="div" noWrap>
                    <TableCellValue column={head} row={row} rowKey={key} emit={p.emit} />
                  </Typography>
                )}
                {rest.map((c) => (
                  <Stack key={c.field} direction="row" spacing={1} sx={{ alignItems: 'baseline', minWidth: 0 }}>
                    <Typography variant="caption" color="text.secondary" sx={{ flex: '0 0 auto' }}>
                      {c.title ?? c.field}
                    </Typography>
                    <Box sx={{ minWidth: 0, flex: 1, typography: 'body2', overflow: 'hidden' }} onClick={(e) => c.editable && e.stopPropagation()}>
                      <TableCellValue column={c} row={row} rowKey={key} emit={p.emit} />
                    </Box>
                  </Stack>
                ))}
                {actions.map((c) => (
                  <Box key={c.field} sx={{ pt: 0.5 }} onClick={(e) => e.stopPropagation()}>
                    <TableCellValue column={c} row={row} rowKey={key} emit={p.emit} />
                  </Box>
                ))}
              </Paper>
            </div>
          )
        })}
      </Box>
    </Box>
  )
}

// A row's ⋮ stays at the right edge of a table wider than its place
const menuCell = { position: 'sticky', right: 0, bgcolor: 'background.default', textAlign: 'center' } as const

function TableGrid({ shown, searching, order, ...p }: TableProps) {
  const columns = (p.props.columns as Column[]) ?? []
  const rows = (p.props.rows as Record<string, unknown>[]) ?? []
  const sort = p.props.sort as { field: string; direction: 'asc' | 'desc' } | undefined
  const selection = (p.props.selection as string) ?? 'none'
  const selected = new Set(((p.props.selected as unknown[]) ?? []).map(String))
  const height = (p.props.height as number) ?? 360
  const total = (p.props.total as number) ?? rows.length
  const scroller = useRef<HTMLDivElement>(null)
  const virtual = useVirtualizer({ count: shown.length, getScrollElement: () => scroller.current, estimateSize: () => 33, overscan: 10 })
  const items = virtual.getVirtualItems()
  const last = items[items.length - 1]
  if (!searching && last && last.index >= rows.length - 1 && rows.length < total && p.handles('page')) {
    queueMicrotask(() => p.emit('page', { offset: rows.length }))
  }
  const select = (key: string) => {
    if (selection === 'single') p.emit('select', { selected: [key] })
  }
  // Several rows are chosen by their checkboxes alone, so a click may still
  // edit a cell and a double click open the row (forge 7r-3)
  const many = selection === 'multiple'
  const names = useUserNames()
  const head = columns.find((c) => c.type !== 'actions')
  const chosen = many ? shown.filter((r) => selected.has(r.key)).length : 0
  const all = () => {
    const here = new Set(shown.map((r) => r.key))
    p.emit('select', { selected: chosen === shown.length ? [...selected].filter((k) => !here.has(k)) : [...selected, ...[...here].filter((k) => !selected.has(k))] })
  }
  const pad = items.length ? items[0].start : 0
  const after = items.length ? virtual.getTotalSize() - items[items.length - 1].end : 0
  return (
    // The rows are measured, and the browser's own scroll anchoring is off:
    // with both holding the place, a table with rows of several lines never
    // came to rest near its end (forge 81a-4)
    <Box ref={scroller} sx={{ height, overflow: 'auto', overflowAnchor: 'none' }}>
      <Table size="small" stickyHeader>
        <TableHead>
          <TableRow>
            {order && <TableCell padding="none" sx={{ width: 32 }} />}
            {many && (
              <TableCell padding="checkbox">
                <Checkbox size="small" disabled={!shown.length} checked={shown.length > 0 && chosen === shown.length} indeterminate={chosen > 0 && chosen < shown.length} onChange={all} slotProps={{ input: { 'aria-label': 'Choose all' } }} />
              </TableCell>
            )}
            {columns.map((c) => (
              <TableCell key={c.field} align={c.align} padding={c.menu ? 'none' : undefined} sx={{ width: c.width, ...(c.menu && { position: 'sticky', right: 0, zIndex: 3 }) }}>
                {c.sortable ? (
                  <TableSortLabel active={sort?.field === (c.sortField ?? c.field)} direction={sort?.field === (c.sortField ?? c.field) ? sort.direction : 'asc'}
                    onClick={() => {
                      const f = c.sortField ?? c.field
                      p.emit('sort', { field: f, direction: sort?.field === f && sort.direction === 'asc' ? 'desc' : 'asc' })
                    }}>
                    {c.title ?? c.field}
                  </TableSortLabel>
                ) : (c.title ?? c.field)}
              </TableCell>
            ))}
          </TableRow>
        </TableHead>
        <TableBody>
          {pad > 0 && <TableRow style={{ height: pad }} />}
          {items.map((v) => {
            const { row, key } = shown[v.index]
            return (
              <TableRow key={key} ref={virtual.measureElement} data-index={v.index} {...orderOf(order, key).row} hover selected={selected.has(key)} onClick={() => select(key)} onDoubleClick={() => p.emit('open', { key })} sx={{ cursor: selection === 'single' ? 'pointer' : undefined }}>
                {order && (
                  <TableCell padding="none">
                    <RowHandle order={order} rowKey={key} name={head ? cellText(head, row, names) : key} first={v.index === 0} last={v.index === shown.length - 1} />
                  </TableCell>
                )}
                {many && (
                  <TableCell padding="checkbox" onDoubleClick={(e) => e.stopPropagation()}>
                    <Checkbox size="small" checked={selected.has(key)} onChange={() => p.emit('select', { selected: toggled(selected, key) })} slotProps={{ input: { 'aria-label': 'Choose' } }} sx={{ p: 0.5 }} />
                  </TableCell>
                )}
                {columns.map((c) => (
                  <TableCell key={c.field} align={c.align} padding={c.menu ? 'none' : undefined} sx={c.menu ? menuCell : c.align === 'right' ? { fontVariantNumeric: 'tabular-nums', whiteSpace: 'nowrap' } : undefined}><TableCellValue column={c} row={row} rowKey={key} emit={p.emit} /></TableCell>
                ))}
              </TableRow>
            )
          })}
          {after > 0 && <TableRow style={{ height: after }} />}
        </TableBody>
      </Table>
    </Box>
  )
}

export function MuiTabs(p: P) {
  const compact = useCompact()
  const tabs = (p.props.tabs as { value: string; label?: string }[]) ?? []
  const [own, setOwn] = useState(tabs[0]?.value)
  const selected = (p.props.selected as string) ?? own
  // With keep, a tab shown once stays, hidden, with what was typed in it (forge 099-088)
  const [seen, setSeen] = useState<string[]>([])
  if (p.props.keep && selected && !seen.includes(selected)) setSeen([...seen, selected])
  const shown = p.props.keep ? tabs.map((t) => t.value).filter((v) => v === selected || seen.includes(v)) : selected ? [selected] : []
  return (
    // never wider than its place: a phone scrolls the tabs instead (forge 87a-2)
    <Box sx={{ minWidth: 0, maxWidth: '100%' }}>
      <Tabs value={selected ?? false} variant={compact ? 'scrollable' : 'standard'} scrollButtons={compact ? 'auto' : false} onChange={(_, v: string) => { setOwn(v); p.emit('change', { value: v }) }}>
        {tabs.map((t) => (
          <Tab key={t.value} value={t.value} label={t.label ?? t.value} />
        ))}
      </Tabs>
      <Box sx={{ pt: 1 }}>
        {shown.map((v) => (
          <Box key={v} sx={{ display: v === selected ? 'block' : 'none' }}>
            {p.renderChild(v)}
          </Box>
        ))}
      </Box>
    </Box>
  )
}

export function MuiDialog(p: P) {
  const actions = p.slot('actions')
  // Full screen on a phone (forge 87a-2)
  const compact = useCompact()
  // The whole window, whatever its size (forge 81a-2), with its own way out
  const whole = !!p.props.fullScreen
  return (
    <Dialog open={!!p.props.open} onClose={() => p.emit('close')} maxWidth={(p.props.maxWidth as 'sm') ?? 'sm'} fullWidth fullScreen={compact || whole}
      slotProps={whole ? { paper: { sx: { bgcolor: 'background.default', backgroundImage: 'none' } } } : undefined}>
      {whole && <IconButton aria-label="Close" onClick={() => p.emit('close')} sx={{ position: 'absolute', top: 8, right: 8, zIndex: 1 }}><CloseIcon /></IconButton>}
      {p.props.title !== undefined && <DialogTitle>{str(p.props.title)}</DialogTitle>}
      {/* room above the first field's outlined label, which DialogContent's padding under a title clips */}
      <DialogContent><Box sx={{ pt: 1 }}>{p.children}</Box></DialogContent>
      {actions.length > 0 && <DialogActions>{actions}</DialogActions>}
    </Dialog>
  )
}

export function MuiDrawer(p: P) {
  const compact = useCompact()
  if (p.props.beside && !compact)
    return p.props.open ? <Box sx={{ width: (p.props.width as number) ?? 360, flex: '0 0 auto', minHeight: 0, overflow: 'auto' }}>{p.children}</Box> : null
  return (
    <Drawer open={!!p.props.open} anchor={(p.props.anchor as 'right') ?? 'right'} onClose={() => p.emit('close')}
      slotProps={p.props.beside ? { paper: { sx: { backgroundImage: 'none' } } } : undefined}>
      <Box sx={{ width: compact ? '100vw' : ((p.props.width as number) ?? 360), maxWidth: '100vw', p: p.props.beside ? 0 : 2 }}>{p.children}</Box>
    </Drawer>
  )
}

export function MuiProgress(p: P) {
  const value = p.props.value as number | undefined
  const variant = value === undefined ? 'indeterminate' : 'determinate'
  return p.props.variant === 'circular' ? <CircularProgress size={24} variant={variant} value={value} /> : <LinearProgress variant={variant} value={value} />
}

export function MuiAlert(p: P) {
  return (
    <Alert severity={(p.props.severity as 'info') ?? 'info'} onClose={p.handles('close') ? () => p.emit('close') : undefined}>
      {p.props.title !== undefined && <AlertTitle>{str(p.props.title)}</AlertTitle>}
      {p.props.markdown ? <MarkdownText text={str(p.props.text)} /> : str(p.props.text)}
    </Alert>
  )
}

// The tab's lower right corner (forge 74g-3): drawn over the page there,
// outside what scrolls, with as much room left at the page's end. Where
// there is no tab (a prefab's preview) it is drawn in place.
export function MuiCorner(p: P) {
  const { corner } = useUiHost()
  const held = (
    <Paper elevation={corner ? 4 : 0} variant={corner ? 'elevation' : 'outlined'} role="group" aria-label={p.props.label ? str(p.props.label) : undefined} sx={{ px: 1.5, py: 0.75, width: 'fit-content', ml: 'auto' }}>
      <Stack direction="row" spacing={1.5} useFlexGap sx={{ alignItems: 'center', justifyContent: 'flex-end' }}>
        {p.children}
      </Stack>
    </Paper>
  )
  if (!corner) return held
  return (
    <>
      <Box aria-hidden sx={{ height: 64, flexShrink: 0 }} />
      {createPortal(held, corner)}
    </>
  )
}

export function MuiTooltip(p: P) {
  return (
    <Tooltip title={str(p.props.title)}>
      <span>{p.children}</span>
    </Tooltip>
  )
}

export function MuiEmpty(p: P) {
  return (
    <Stack spacing={1} sx={{ alignItems: 'center', p: 3, color: 'text.secondary', textAlign: 'center' }}>
      {p.props.icon !== undefined && <NamedIcon name={str(p.props.icon)} fontSize="large" />}
      <Typography variant="subtitle1">{str(p.props.title)}</Typography>
      {p.props.text !== undefined && <Typography variant="body2">{str(p.props.text)}</Typography>}
      {p.props.action !== undefined && (
        <Button variant="outlined" size="small" onClick={() => p.emit('action')}>
          {str(p.props.action)}
        </Button>
      )}
    </Stack>
  )
}

export function UiError(p: P) {
  return <ErrorBox messages={((p.props.messages as string[]) ?? []).map(String)} />
}
