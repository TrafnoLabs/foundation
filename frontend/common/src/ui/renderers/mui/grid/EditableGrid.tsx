// mui.editableGrid (forge 55g-2): rows typed straight into cells. The rows
// are the page's (bound to its state); what is typed is held here and sent
// whole a moment later, and the page's answer brings the cells it works out.

import { memo, useCallback, useEffect, useMemo, useRef, useState, type ClipboardEvent, type KeyboardEvent, type MouseEvent, type PointerEvent, type ReactNode } from 'react'
import { flushSync } from 'react-dom'
import { Alert, Autocomplete, Box, Button, Checkbox, IconButton, InputBase, Menu, MenuItem, Paper, Stack, Table, TableBody, TableCell, TableHead, TableRow, Typography } from '@mui/material'
import type { RendererProps } from '../../../points.ts'
import { newRecordId } from '../../../../services/Records.ts'
import { TOUCH, useCompact } from '../../../compact.ts'
import { NamedIcon } from '../icons.tsx'
import { arrive, cellsOf, clean, isBlock, keyOf, moved, paste, rowsFrom, setCell, shown, typedOf, type GridColumn, type GridOption, type GridRow } from './gridRows.ts'

const WAIT = 300 // ms after the last key before the rows are sent
const KEPT = 50 // rows sent that may still come back
const ANSWER = 2000 // ms within which the page's rows may be from before what was sent

type Act = 'above' | 'copy' | 'up' | 'down' | 'remove'
const ACTS: { id: Act; label: string; icon: string }[] = [
  { id: 'above', label: 'Add a row above', icon: 'add' },
  { id: 'copy', label: 'Copy the row', icon: 'content_copy' },
  { id: 'up', label: 'Move up', icon: 'arrow_upward' },
  { id: 'down', label: 'Move down', icon: 'arrow_downward' },
  { id: 'remove', label: 'Remove the row', icon: 'delete' },
]

interface CellProps {
  col: GridColumn
  row: GridRow
  name: string // of the cell to a screen reader
  compact: boolean
  onSet(id: string, col: GridColumn, value: unknown): void
}

// One cell to type in. It is drawn again only when its own row changes, so
// typing stays quick in a grid of two hundred rows.
const Cell = memo(function Cell({ col, row, name, compact, onSet }: CellProps) {
  const value = row[col.field]
  const box = { 'data-cell': `${row.id}/${col.field}`, 'aria-label': name }
  const sx = { width: 1, minHeight: compact ? TOUCH : 32, px: 1, fontSize: 'body2.fontSize', '& input': { p: 0, textAlign: col.type === 'decimal' && !compact ? 'right' : 'left', fontVariantNumeric: 'tabular-nums' } } as const
  if (col.type === 'bool') return <Checkbox size="small" checked={!!value} slotProps={{ input: box }} onChange={(e) => onSet(row.id, col, e.target.checked)} />
  if (col.type === 'select') {
    const options = col.options ?? []
    const chosen = options.find((o) => o.value === String(value ?? '')) ?? (value ? { value: String(value) } : null)
    return (
      <Autocomplete<GridOption>
        size="small" fullWidth autoHighlight options={options} value={chosen}
        getOptionLabel={(o) => o.label ?? o.value} getOptionKey={(o) => o.value} isOptionEqualToValue={(a, b) => a.value === b.value}
        onChange={(_, o) => onSet(row.id, col, o?.value ?? '')}
        slotProps={{ popper: { sx: { minWidth: 240 } } }}
        renderInput={(params) => (
          <InputBase ref={params.slotProps.input.ref} endAdornment={params.slotProps.input.endAdornment} placeholder={col.placeholder}
            sx={{ ...sx, pr: 0 }} slotProps={{ input: { ...params.slotProps.htmlInput, ...box } }} />
        )}
      />
    )
  }
  // As in a spreadsheet, a number that was not being typed in is replaced by what
  // is typed after a click; a second click puts the caret in it.
  const arrived = (e: PointerEvent<HTMLInputElement>) => { e.currentTarget.dataset.arrived = document.activeElement === e.currentTarget ? '' : 'yes' }
  const choose = (e: MouseEvent<HTMLInputElement>) => { if (e.currentTarget.dataset.arrived) e.currentTarget.select() }
  return (
    <InputBase value={value === undefined || value === null ? '' : String(value)} placeholder={col.placeholder} type={col.type === 'date' ? 'date' : 'text'} sx={sx}
      slotProps={{ input: { ...box, inputMode: col.type === 'decimal' ? 'decimal' : undefined, ...(col.type === 'decimal' ? { onPointerDown: arrived, onClick: choose } : {}) } }}
      onChange={(e) => onSet(row.id, col, e.target.value)}
      onBlur={(e) => {
        const tidy = clean(col, e.target.value)
        if (tidy !== e.target.value) onSet(row.id, col, tidy)
      }}
    />
  )
})

export default function MuiEditableGrid(p: RendererProps) {
  const compact = useCompact()
  const columnsKey = JSON.stringify(p.props.columns ?? [])
  const cols = useMemo(() => (JSON.parse(columnsKey) as GridColumn[]).filter((c) => c && c.field), [columnsKey])
  const readOnly = !!p.props.readOnly
  // The page's own rows: their cells are typed in, but none comes or goes
  const fixed = readOnly || !!p.props.fixed
  const label = String(p.props.label ?? 'Rows')
  const problems = (p.props.problems ?? {}) as Record<string, string>
  const serverKey = JSON.stringify(p.props.rows ?? [])
  const server = useMemo(() => rowsFrom(JSON.parse(serverKey)), [serverKey])

  const [rows, setRows] = useState<GridRow[]>(server)
  const own = useRef(rows) // what is shown, for the handlers
  // No pasted row goes past the last when the rows are the page's
  const max = fixed ? rows.length : typeof p.props.maxRows === 'number' ? p.props.maxRows : 200
  const sent = useRef<string[]>([])
  const last = useRef<{ rows: GridRow[]; at: number }>({ rows, at: 0 }) // sent last, or taken from the page
  const timer = useRef<ReturnType<typeof setTimeout> | undefined>(undefined)
  const focus = useRef<string | undefined>(undefined) // the cell to go to once drawn
  const root = useRef<HTMLDivElement | null>(null)
  const [menu, setMenu] = useState<{ id: string; at: HTMLElement } | null>(null)
  const [left, setLeft] = useState(0) // pasted rows that did not fit
  const emit = useRef(p.emit)
  useEffect(() => {
    emit.current = p.emit
  })

  // The rows as they are kept: a decimal still being typed (12.) is tidied
  const tidy = useCallback((list: GridRow[]) => typedOf(list, cols).map((r) => ({ ...r, ...Object.fromEntries(cols.filter((c) => !c.readOnly && c.type === 'decimal' && r[c.field] !== undefined && r[c.field] !== null).map((c) => [c.field, clean(c, String(r[c.field]))])) }) as GridRow), [cols])
  const flush = useCallback(() => {
    if (timer.current === undefined) return
    clearTimeout(timer.current)
    timer.current = undefined
    const out = tidy(own.current)
    const key = keyOf(out, cols)
    if (sent.current[sent.current.length - 1] === key) return
    sent.current = [...sent.current, key].slice(-KEPT)
    last.current = { rows: out, at: Date.now() }
    emit.current('change', { rows: out })
  }, [cols, tidy])
  const show = useCallback((next: GridRow[]) => {
    own.current = next
    setRows(next)
  }, [])
  const change = useCallback((next: GridRow[], soon = false) => {
    show(next)
    clearTimeout(timer.current)
    timer.current = setTimeout(flush, soon ? 0 : WAIT)
  }, [flush, show])
  // What was typed last is sent even when the grid closes
  useEffect(() => () => flush(), [flush])

  const known = useRef({ key: serverKey, rows: server })
  useEffect(() => {
    if (known.current.key === serverKey) return
    const got = arrive(own.current, server, cols, sent.current, { page: known.current.rows, sent: last.current.rows, waiting: Date.now() - last.current.at < ANSWER })
    known.current = { key: serverKey, rows: server }
    last.current = { ...last.current, rows: got.sent }
    if (got.rows === server) {
      // Other rows than those typed in: nothing of them is sent any more
      clearTimeout(timer.current)
      timer.current = undefined
    }
    if (!got.echo) sent.current = []
    show(got.rows)
  }, [serverKey, server, cols, show])

  const go = (id: string, field: string) => {
    focus.current = `${id}/${field}`
  }
  const arriveAt = useCallback(() => {
    const to = focus.current
    if (!to) return
    const cell = root.current?.querySelector<HTMLInputElement>(`[data-cell="${CSS.escape(to)}"]`)
    if (!cell) return
    focus.current = undefined
    cell.focus()
    if (cell.type === 'text') cell.select()
  }, [])
  useEffect(arriveAt)

  const typed = cols.filter((c) => !c.readOnly)
  const fresh = useCallback((): GridRow => ({ ...((p.props.newRow as object) ?? {}), id: `r${newRecordId()}` }), [p.props.newRow])
  const onSet = useCallback((id: string, col: GridColumn, value: unknown) => {
    change(own.current.map((r) => (r.id === id ? setCell(r, col, value) : r)), col.type === 'select' || col.type === 'bool')
  }, [change])

  const add = (at = own.current.length, row = fresh()) => {
    if (own.current.length >= max || !typed.length) return
    go(row.id, typed[0].field)
    // Drawn and gone to before the next key, which would else be typed into
    // the cell left
    flushSync(() => change([...own.current.slice(0, at), row, ...own.current.slice(at)], true))
    arriveAt()
  }
  const act = (id: string, what: Act) => {
    const list = own.current
    const i = list.findIndex((r) => r.id === id)
    if (i < 0) return
    if (what === 'above') return add(i)
    if (what === 'copy') return add(i + 1, { ...list[i], id: fresh().id })
    if (what === 'remove') {
      const next = list.filter((r) => r.id !== id)
      const near = next[Math.min(i, next.length - 1)]
      if (near && typed.length) go(near.id, typed[0].field)
      return change(next, true)
    }
    if (typed.length) go(id, typed[0].field)
    change(moved(list, i, what === 'up' ? -1 : 1), true)
  }

  // The cell an event is in
  const cellOf = (e: { target: EventTarget }) => {
    const at = (e.target as HTMLElement).dataset?.cell
    if (!at) return undefined
    const cut = at.indexOf('/')
    const row = own.current.findIndex((r) => r.id === at.slice(0, cut))
    return row < 0 ? undefined : { row, field: at.slice(cut + 1) }
  }
  const onKeyDown = (e: KeyboardEvent) => {
    const at = cellOf(e)
    if (!at || e.nativeEvent.isComposing) return
    const id = own.current[at.row].id
    // An open list of choices takes the keys itself
    if ((e.target as HTMLElement).getAttribute('aria-expanded') === 'true') return
    if (!fixed && (e.key === 'ContextMenu' || (e.shiftKey && e.key === 'F10'))) {
      e.preventDefault()
      return setMenu({ id, at: e.target as HTMLElement })
    }
    if (!fixed && e.altKey && (e.key === 'ArrowUp' || e.key === 'ArrowDown')) {
      e.preventDefault()
      e.stopPropagation()
      const by = e.key === 'ArrowUp' ? -1 : 1
      go(id, at.field)
      return change(moved(own.current, at.row, by), true)
    }
    if (e.ctrlKey || e.metaKey || e.altKey) return
    const select = typed.find((c) => c.field === at.field)?.type === 'select'
    let to: GridRow | undefined
    if (e.key === 'Enter' && !e.shiftKey) {
      e.preventDefault()
      to = own.current[at.row + 1]
      if (!to) return fixed ? undefined : add()
    } else if (e.key === 'ArrowDown' && !select) to = own.current[at.row + 1]
    else if ((e.key === 'ArrowUp' && !select) || (e.key === 'Enter' && e.shiftKey)) to = own.current[at.row - 1]
    if (!to) return
    e.preventDefault()
    const cell = root.current?.querySelector<HTMLInputElement>(`[data-cell="${CSS.escape(`${to.id}/${at.field}`)}"]`)
    cell?.focus()
    if (cell?.type === 'text') cell.select()
  }
  const onPaste = (e: ClipboardEvent) => {
    const at = cellOf(e)
    if (!at) return
    const cells = cellsOf(e.clipboardData.getData('text/plain'))
    if (!isBlock(cells)) return
    e.preventDefault()
    const { rows: next, left: over } = paste(own.current, cols, at, cells, fresh, max)
    setLeft(over)
    change(next, true)
  }

  const editor = (row: GridRow, i: number, col: GridColumn): ReactNode =>
    readOnly || col.readOnly
      ? <Box sx={{ px: 1, py: 0.5, typography: 'body2', textAlign: col.type === 'decimal' && !compact ? 'right' : 'left', fontVariantNumeric: 'tabular-nums', overflowWrap: 'anywhere' }}>{shown(col, row[col.field]) || (compact ? '–' : '')}</Box>
      : <Cell col={col} row={row} compact={compact} name={`${col.title ?? col.field}, row ${i + 1}`} onSet={onSet} />
  const more = (row: GridRow, i: number) => (
    // Out of the way of Tab, which goes from the last cell to the next row;
    // the keyboard's menu key opens it from any cell
    <IconButton size="small" tabIndex={-1} aria-label={`More for row ${i + 1}`} aria-haspopup="menu" sx={compact ? { width: TOUCH, height: TOUCH } : undefined} onClick={(e) => setMenu({ id: row.id, at: e.currentTarget })}>
      <NamedIcon name="more_vert" fontSize="small" />
    </IconButton>
  )
  const problem = (row: GridRow) => (problems[row.id] ? <Typography variant="caption" color="error" role="alert" sx={{ px: 1 }}>{problems[row.id]}</Typography> : null)

  return (
    <Box ref={root} role="group" aria-label={label} onKeyDown={onKeyDown} onPaste={onPaste} onBlur={flush} sx={{ minWidth: 0, ...((p.props.sx as object) ?? {}) }}>
      {compact ? (
        <Stack spacing={1}>
          {rows.map((row, i) => (
            <Paper key={row.id} variant="outlined" sx={{ p: 1 }}>
              <Stack direction="row" sx={{ alignItems: 'center', justifyContent: 'space-between' }}>
                <Typography variant="caption" color="text.secondary">{i + 1}</Typography>
                {!fixed && more(row, i)}
              </Stack>
              <Box sx={{ display: 'grid', gridTemplateColumns: 'minmax(80px, 1fr) minmax(0, 2.4fr)', alignItems: 'center', rowGap: 0.5 }}>
                {cols.map((col) => (
                  <Box key={col.field} sx={{ display: 'contents' }}>
                    <Typography variant="caption" color="text.secondary">{col.title ?? col.field}</Typography>
                    <Box sx={readOnly || col.readOnly ? undefined : { bgcolor: 'action.hover', borderRadius: 1, minWidth: 0 }}>{editor(row, i, col)}</Box>
                  </Box>
                ))}
              </Box>
              {problem(row)}
            </Paper>
          ))}
        </Stack>
      ) : (
        <Box sx={{ overflowX: 'auto' }}>
          <Table size="small" sx={{ tableLayout: 'fixed', minWidth: cols.reduce((w, c) => w + (c.width ?? 160), 40), '& td, & th': { px: 0.5, py: 0.25 }, '& td:focus-within': { outline: 2, outlineStyle: 'solid', outlineColor: 'primary.main', outlineOffset: -2 } }}>
            <TableHead>
              <TableRow>
                {cols.map((c) => <TableCell key={c.field} sx={{ width: c.width, color: 'text.secondary' }}><Box sx={{ px: 1, textAlign: c.type === 'decimal' ? 'right' : 'left' }}>{c.title ?? c.field}</Box></TableCell>)}
                {!fixed && <TableCell sx={{ width: 40 }} aria-label="More" />}
              </TableRow>
            </TableHead>
            <TableBody>
              {rows.map((row, i) => (
                <TableRow key={row.id} hover={!readOnly}>
                  {cols.map((c, n) => <TableCell key={c.field}>{editor(row, i, c)}{n === 0 && problem(row)}</TableCell>)}
                  {!fixed && <TableCell>{more(row, i)}</TableCell>}
                </TableRow>
              ))}
            </TableBody>
          </Table>
        </Box>
      )}
      {left > 0 && <Alert severity="warning" onClose={() => setLeft(0)}>{`${left} pasted ${left === 1 ? 'row was' : 'rows were'} left out: there is room for ${max}.`}</Alert>}
      {!fixed && (
        <Button size="small" startIcon={<NamedIcon name="add" />} disabled={rows.length >= max} onClick={() => add()} sx={{ mt: 0.5, ...(compact ? { minHeight: TOUCH } : {}) }}>
          {String(p.props.addLabel ?? 'Add a row')}
        </Button>
      )}
      <Menu open={!!menu} anchorEl={menu?.at} onClose={() => setMenu(null)}>
        {ACTS.map((a) => {
          const i = menu ? rows.findIndex((r) => r.id === menu.id) : -1
          return (
            <MenuItem key={a.id} dense disabled={(a.id === 'up' && i <= 0) || (a.id === 'down' && i === rows.length - 1) || ((a.id === 'above' || a.id === 'copy') && rows.length >= max)}
              onClick={() => {
                const id = menu?.id
                setMenu(null)
                if (id) act(id, a.id)
              }}>
              <Stack direction="row" spacing={1} sx={{ alignItems: 'center' }}><NamedIcon name={a.icon} fontSize="small" /><span>{a.label}</span></Stack>
            </MenuItem>
          )
        })}
      </Menu>
    </Box>
  )
}
