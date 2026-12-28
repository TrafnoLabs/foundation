// mui.editableGrid's rows, without React: cleaning and pasting cells, and
// telling the browser's own edits coming back from a change of the page's
export interface GridOption {
  value: string
  label?: string
  fill?: Record<string, unknown>
}
export interface GridColumn {
  field: string
  title?: string
  type?: 'text' | 'decimal' | 'date' | 'select' | 'bool'
  width?: number
  placeholder?: string
  readOnly?: boolean
  options?: GridOption[]
}
export type GridRow = Record<string, unknown> & { id: string }

const text = (v: unknown) => (v === null || v === undefined ? '' : String(v))

// The rows as the page gives them, each with an id
export function rowsFrom(v: unknown): GridRow[] {
  if (!Array.isArray(v)) return []
  return v.filter((r) => r && typeof r === 'object').map((r, i) => ({ ...(r as object), id: text((r as GridRow).id) || `row${i}` }))
}

// What a cell keeps of a text typed or pasted into it. Decimals stay the
// text they are, never a number, so 0.333 at 14.99 is worked out exactly.
export function clean(col: GridColumn, raw: string): unknown {
  const t = raw.trim()
  switch (col.type) {
    case 'decimal': {
      // Bracketed amounts are negative, as spreadsheets write them
      const negative = /^\(.*\)$/.test(t) || /^[^\d.]*[-−]/.test(t)
      const digits = t.replace(/[^\d.,]/g, '')
      // 1.240,50 has its comma last; 1,240.50 and 1240.50 do not
      const plain = /,\d{1,2}$/.test(digits) ? digits.replace(/\./g, '').replace(',', '.') : digits.replace(/,/g, '')
      // One point at most, with a digit on both sides
      const [whole, ...rest] = plain.split('.')
      const part = rest.join('')
      if (whole === '' && part === '') return ''
      return (negative ? '-' : '') + (whole || '0') + (part ? `.${part}` : '')
    }
    case 'date': {
      const us = /^(\d{1,2})\/(\d{1,2})\/(\d{4})$/.exec(t)
      return us ? `${us[3]}-${us[1].padStart(2, '0')}-${us[2].padStart(2, '0')}` : t
    }
    case 'select': {
      const found = optionOf(col, t)
      return found ? found.value : ''
    }
    case 'bool':
      return /^(true|yes|y|x|1)$/i.test(t)
    default:
      return raw.replace(/\s*\r?\n\s*/g, ' ')
  }
}

function optionOf(col: GridColumn, t: string): GridOption | undefined {
  const low = t.toLowerCase()
  return (col.options ?? []).find((o) => o.value === t) ?? (col.options ?? []).find((o) => (o.label ?? o.value).trim().toLowerCase() === low)
}

// A row with one cell changed, and the cells its choice fills
export function setCell(row: GridRow, col: GridColumn, value: unknown): GridRow {
  const fill = col.type === 'select' ? (col.options ?? []).find((o) => o.value === value)?.fill : undefined
  return { ...row, ...(fill ?? {}), [col.field]: value, id: row.id }
}

// The cells of copied text: tabs between cells, new lines between rows, and
// a quoted cell may hold both
export function cellsOf(copied: string): string[][] {
  const rows: string[][] = [[]]
  let cell = ''
  let quoted = false
  let start = true // of a cell, where a quote opens a quoted one
  const end = () => {
    rows[rows.length - 1].push(cell)
    cell = ''
    start = true
  }
  for (let i = 0; i < copied.length; i++) {
    const c = copied[i]
    if (quoted) {
      if (c !== '"') cell += c
      else if (copied[i + 1] === '"') {
        cell += '"'
        i++
      } else quoted = false
      continue
    }
    if (c === '"' && start) quoted = true
    else if (c === '\t') {
      end()
      continue
    } else if (c === '\n' || c === '\r') {
      if (c === '\r' && copied[i + 1] === '\n') i++
      end()
      rows.push([])
      continue
    } else cell += c
    start = false
  }
  end()
  // A copy from a spreadsheet ends with a new line, which is no row
  while (rows.length > 1 && rows[rows.length - 1].every((c) => c === '')) rows.pop()
  return rows
}

// Whether copied text is several cells; one cell is pasted by the browser
export const isBlock = (cells: string[][]) => cells.length > 1 || cells[0].length > 1

// The rows with a block pasted from a cell on, over the columns a person may
// type in; rows are added as needed, at most max
export function paste(rows: GridRow[], cols: GridColumn[], at: { row: number; field: string }, cells: string[][], fresh: () => GridRow, max: number): { rows: GridRow[]; left: number } {
  const typed = cols.filter((c) => !c.readOnly)
  const from = typed.findIndex((c) => c.field === at.field)
  if (from < 0) return { rows, left: 0 }
  const next = [...rows]
  let left = 0
  cells.forEach((line, i) => {
    const r = at.row + i
    if (r >= max) {
      left++
      return
    }
    while (next.length <= r) next.push(fresh())
    let row = next[r]
    line.forEach((raw, c) => {
      const col = typed[from + c]
      if (col) row = setCell(row, col, clean(col, raw))
    })
    next[r] = row
  })
  return { rows: next, left }
}

// What is sent and compared: the ids and the cells a person types in
export function typedOf(rows: GridRow[], cols: GridColumn[]): GridRow[] {
  const worked = new Set(cols.filter((c) => c.readOnly).map((c) => c.field))
  return rows.map((r) => Object.fromEntries(Object.entries(r).filter(([k]) => !worked.has(k))) as GridRow)
}

// What the grid knows when the page's rows arrive
export interface GridKnown {
  page: GridRow[] // the page's rows before these
  sent: GridRow[] // the rows last sent, or taken from the page
  waiting: boolean // some were sent so lately that the page may not have them yet
}

// The rows to show when the page's rows arrive. They are this browser's own
// edits coming back when they equal rows it sent; then what is typed since
// stays, and only the worked out cells follow. When they are the page's own
// change of these rows (150 kept as 150.00, somebody else's edit) that change
// is taken, but never over a cell typed in, a row added or a row removed
// since the last send, nor back to what was there before it. Rows that share
// none with these, such as another record's, are taken whole.
export function arrive(own: GridRow[], server: GridRow[], cols: GridColumn[], sentKeys: readonly string[], known?: GridKnown): { rows: GridRow[]; echo: boolean; sent: GridRow[] } {
  const key = keyOf(server, cols)
  const at = (list: GridRow[]) => new Map(list.map((r) => [r.id, r]))
  const here = at(own)
  if (key === keyOf(own, cols) || sentKeys.includes(key)) {
    const worked = cols.filter((c) => c.readOnly).map((c) => c.field)
    const byId = at(server)
    return { rows: own.map((r) => ({ ...r, ...Object.fromEntries(worked.map((f) => [f, byId.get(r.id)?.[f]])) })), echo: true, sent: known?.sent ?? own }
  }
  if (!known || !server.some((r) => here.has(r.id))) return { rows: server, echo: false, sent: server }
  const page = at(known.page)
  const last = at(known.sent)
  const cells = cols.filter((c) => !c.readOnly).map((c) => c.field)
  const same = (a: unknown, b: unknown) => text(a) === text(b)
  const sent = new Map<string, GridRow>()
  const merged = new Map<string, GridRow>()
  for (const s of server) {
    const o = here.get(s.id)
    const t = last.get(s.id)
    // Removed here, which the page has not heard of yet
    if (!o && (t || (known.waiting && page.has(s.id)))) continue
    if (!o || !t) {
      merged.set(s.id, o ?? s)
      sent.set(s.id, s)
      continue
    }
    const k = page.get(s.id)
    const row = { ...s }
    const base = { ...s }
    for (const f of cells) {
      if (same(o[f], s[f])) continue
      if (!same(o[f], t[f])) row[f] = o[f] // typed since
      else if (known.waiting && same(s[f], k?.[f])) row[f] = base[f] = o[f] // sent, not there yet
    }
    merged.set(s.id, row)
    sent.set(s.id, base)
  }
  // Added here: since the last send, or sent and not there yet
  for (const o of own) {
    if (merged.has(o.id) || page.has(o.id)) continue
    if (last.has(o.id) && !known.waiting) continue
    merged.set(o.id, o)
    const t = last.get(o.id)
    if (t) sent.set(o.id, t)
  }
  // The page's order, with the rows it lacks after the one they follow here;
  // or this grid's while the page may not have it yet
  const ids = (list: GridRow[]) => list.map((r) => r.id).filter((id) => merged.has(id))
  const shared = new Set(ids(own).filter((id) => server.some((r) => r.id === id)))
  const mine = ids(own).filter((id) => shared.has(id)).join(' ')
  const moved = mine !== ids(known.sent).filter((id) => shared.has(id)).join(' ') || (known.waiting && mine !== ids(known.page).filter((id) => shared.has(id)).join(' '))
  const [first, then] = moved ? [ids(own), ids(server)] : [ids(server), ids(own)]
  const order = [...first]
  then.forEach((id, i) => {
    if (order.includes(id)) return
    order.splice(i === 0 ? 0 : order.indexOf(then[i - 1]) + 1, 0, id)
  })
  return { rows: order.map((id) => merged.get(id)!), echo: false, sent: order.filter((id) => sent.has(id)).map((id) => sent.get(id)!) }
}

// The rows' typed cells as one text, fields in a fixed order
export function keyOf(rows: GridRow[], cols: GridColumn[]): string {
  const fields = cols.filter((c) => !c.readOnly).map((c) => c.field)
  return JSON.stringify(rows.map((r) => [r.id, ...fields.map((f) => (r[f] === undefined || r[f] === null ? '' : r[f]))]))
}

// A row moved by one place
export function moved(rows: GridRow[], i: number, by: -1 | 1): GridRow[] {
  const j = i + by
  if (j < 0 || j >= rows.length) return rows
  const next = [...rows]
  ;[next[i], next[j]] = [next[j], next[i]]
  return next
}

// What a cell that is only shown says
export function shown(col: GridColumn, v: unknown): string {
  if (col.type === 'select') return (col.options ?? []).find((o) => o.value === v)?.label ?? text(v)
  if (col.type === 'bool') return v ? 'Yes' : ''
  return text(v)
}
