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

// The rows to show when the page's rows arrive. They are this browser's own
// edits coming back when they equal rows it sent; then what is typed since
// stays, and only the worked out cells follow. Anything else is a change of
// the page's (another record, a row it added) and is taken whole.
export function arrive(own: GridRow[], server: GridRow[], cols: GridColumn[], sent: readonly string[]): { rows: GridRow[]; echo: boolean } {
  const key = keyOf(server, cols)
  if (key !== keyOf(own, cols) && !sent.includes(key)) return { rows: server, echo: false }
  const worked = cols.filter((c) => c.readOnly).map((c) => c.field)
  const byId = new Map(server.map((r) => [r.id, r]))
  return { rows: own.map((r) => ({ ...r, ...Object.fromEntries(worked.map((f) => [f, byId.get(r.id)?.[f]])) })), echo: true }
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
