// Bound blocks in the editor (forge 62m-1b, bound.ts): a boundTable or
// boundFigure runs its binding live as whoever has the page open
// (records.find, records.aggregate). A reader who may not read the
// records sees the values last written into the page, marked restricted.
// An editor that may edit the page writes the live values back when they
// differ, outside the undo history, so the file and its derived Markdown
// follow the records; a status column's chips change the record itself,
// with Undo. The caption is the block's own text, so it can be suggested.

import { useEffect, useMemo, useState } from 'react'
import { Node, mergeAttributes, type Editor } from '@tiptap/core'
import { NodeViewContent, NodeViewWrapper, ReactNodeViewRenderer, type NodeViewProps } from '@tiptap/react'
import {
  Autocomplete, Box, Button, Chip, IconButton, MenuItem, Select, Snackbar, Stack, TextField, Tooltip, Typography,
} from '@mui/material'
import SettingsIcon from '@mui/icons-material/TuneOutlined'
import LockIcon from '@mui/icons-material/LockOutlined'
import { useQuery } from '../../live/useQuery.ts'
import { live } from '../../live/LiveConnection.ts'
import { Entities, type EntityType, type VersionInfo } from '../../services/Entities.ts'
import type { RecordGroups, RecordPage } from '../../services/Records.ts'
import {
  aggregateRequest, boundFigure, boundTable, columnsOf, findRequest, limitOf, pickable, sameWritten, writtenFigure, writtenTable,
  type AggregateOp, type Binding, type BoundType, type BoundWritten,
} from './bound.ts'
import { suggestedMeta } from './suggestions.ts'

// What the editor tells its bound blocks: whether this reader writes the
// live values back (an editor who may edit, not one who only suggests)
export interface BoundStorage {
  writeBack: boolean
}

// How long live values wait before they are written back
const writeBackMs = 1200

function setAttr(editor: Editor, getPos: NodeViewProps['getPos'], attr: string, value: unknown) {
  const pos = typeof getPos === 'function' ? getPos() : undefined
  if (pos === undefined || editor.isDestroyed) return
  const tr = editor.state.tr.setNodeAttribute(pos, attr, value).setMeta('addToHistory', false).setMeta(suggestedMeta, true)
  editor.view.dispatch(tr)
}

const mayWriteBack = (editor: Editor) => editor.isEditable && !!(editor.storage[boundTable] as BoundStorage | undefined)?.writeBack

function Restricted() {
  return (
    <Tooltip title="You cannot read these records: these are the values last saved in the page">
      <Chip size="small" icon={<LockIcon />} label="Restricted" variant="outlined" sx={{ ml: 1 }} data-bound-restricted />
    </Tooltip>
  )
}

// A table as written (also the restricted view)
function WrittenTable({ w, status }: { w: BoundWritten; status?: (row: number, col: number) => React.ReactNode }) {
  const cols = w.columns ?? []
  const rows = w.rows ?? []
  if (!cols.length) return null
  return (
    <Box component="table" className="rt-bound-grid" sx={{ borderCollapse: 'collapse', width: '100%', fontSize: '0.9em', '& th, & td': { border: 1, borderColor: 'divider', px: 1, py: 0.5, textAlign: 'left' } }}>
      <thead><tr>{cols.map((c) => <th key={c.id}>{c.name}</th>)}</tr></thead>
      <tbody>
        {rows.length === 0 && <tr><td colSpan={cols.length}><Typography variant="body2" color="text.secondary">No rows</Typography></td></tr>}
        {rows.map((r, i) => (
          <tr key={r.id || i} data-bound-row={r.id}>
            {r.cells.map((cell, j) => <td key={cols[j]?.id ?? j}>{status?.(i, j) ?? cell}</td>)}
          </tr>
        ))}
      </tbody>
      {w.more && <caption style={{ captionSide: 'bottom', textAlign: 'left' }}><Typography variant="caption" color="text.secondary">More rows match.</Typography></caption>}
    </Box>
  )
}

function WrittenFigure({ w }: { w: BoundWritten }) {
  if (w.groups?.length) {
    return (
      <Stack direction="row" spacing={3} useFlexGap sx={{ flexWrap: "wrap" }} data-bound-groups>
        {w.groups.map((g) => (
          <Box key={g.key}>
            <Typography variant="h5" component="div" data-bound-value>{g.value}</Typography>
            <Typography variant="caption" color="text.secondary">{g.key || 'None'}</Typography>
          </Box>
        ))}
      </Stack>
    )
  }
  if (w.groups) return <Typography variant="body2" color="text.secondary">No records</Typography>
  return <Typography variant="h4" component="div" data-bound-value>{w.value ?? '—'}</Typography>
}

// Writes the live values back when they differ, once they settle
function useWriteBack(editor: Editor, getPos: NodeViewProps['getPos'], written: BoundWritten | undefined, liveValues: BoundWritten | undefined) {
  useEffect(() => {
    if (!liveValues || !mayWriteBack(editor) || sameWritten(liveValues, written)) return
    const timer = setTimeout(() => setAttr(editor, getPos, 'written', { ...liveValues, at: new Date().toISOString() }), writeBackMs)
    return () => clearTimeout(timer)
  }, [editor, getPos, written, liveValues])
}

interface Undoable {
  entity: string
  id: string
  field: string
  previous: unknown
  label: string
}

function LiveTable({ b, t, written, editor, getPos }: { b: Binding; t: EntityType; written?: BoundWritten; editor: Editor; getPos: NodeViewProps['getPos'] }) {
  const req = useMemo(() => findRequest(b, t), [b, t])
  const page = useQuery<RecordPage>('records.find', req)
  const liveValues = useMemo(() => (page.data ? writtenTable(b, t, page.data.records, page.data.next) : undefined), [b, t, page.data])
  useWriteBack(editor, getPos, written, liveValues)
  const [undo, setUndo] = useState<Undoable>()
  const [failed, setFailed] = useState<string>()
  if (page.error) return <><Restricted /><WrittenTable w={written ?? {}} /></>
  if (!liveValues) return <WrittenTable w={written ?? {}} />
  const statusField = b.status ? t.fields.find((f) => f.id === b.status) : undefined
  const statusCol = b.status ? columnsOf(b, t).indexOf(b.status) : -1
  const records = page.data?.records ?? []
  const change = (row: number, value: string) => {
    const r = records[row]
    if (!r || !b.status) return
    const previous = r[b.status]
    if (previous === value) return
    void live.command('record.update', String(r._id), { entity: b.entity, set: { [b.status]: value }, expect: r._seq })
      .then(() => setUndo({ entity: b.entity ?? '', id: String(r._id), field: b.status ?? '', previous: previous ?? null, label: String(r[t.titleField ?? ''] ?? '') }))
      .catch((e: Error) => setFailed(e.message))
  }
  const undoChange = () => {
    if (!undo) return
    const r = records.find((x) => String(x._id) === undo.id)
    void live.command('record.update', undo.id, { entity: undo.entity, set: { [undo.field]: undo.previous }, ...(r ? { expect: r._seq } : {}) })
      .catch((e: Error) => setFailed(e.message))
    setUndo(undefined)
  }
  const chips = statusField && statusCol >= 0 && editor.isEditable
    ? (row: number, col: number) => {
        if (col !== statusCol) return undefined
        const value = String(records[row]?.[statusField.id] ?? '')
        return (
          <Select size="small" variant="standard" value={value} disableUnderline onChange={(e) => change(row, String(e.target.value))}
            renderValue={(v) => <Chip size="small" label={statusField.options?.find((o) => o.id === v)?.name ?? (v || '—')} />}
            inputProps={{ 'aria-label': statusField.name }} data-bound-status={String(records[row]?._id ?? '')}>
            {(statusField.options ?? []).map((o) => <MenuItem key={o.id} value={o.id}>{o.name}</MenuItem>)}
          </Select>
        )
      }
    : undefined
  return (
    <>
      <WrittenTable w={liveValues} status={chips} />
      <Snackbar open={!!undo} autoHideDuration={8000} onClose={() => setUndo(undefined)} message={undo ? `Changed ${undo.label || 'the record'}` : ''}
        action={<Button size="small" onClick={undoChange}>Undo</Button>} />
      <Snackbar open={!!failed} autoHideDuration={6000} onClose={() => setFailed(undefined)} message={failed ?? ''} />
    </>
  )
}

function LiveFigure({ b, t, written, editor, getPos }: { b: Binding; t: EntityType; written?: BoundWritten; editor: Editor; getPos: NodeViewProps['getPos'] }) {
  const req = useMemo(() => aggregateRequest(b), [b])
  const groups = useQuery<RecordGroups>('records.aggregate', req)
  const liveValues = useMemo(() => (groups.data ? writtenFigure(b, t, groups.data.groups) : undefined), [b, t, groups.data])
  useWriteBack(editor, getPos, written, liveValues)
  if (groups.error) return <><Restricted /><WrittenFigure w={written ?? {}} /></>
  return <WrittenFigure w={liveValues ?? written ?? {}} />
}

const ops: { op: AggregateOp; label: string }[] = [
  { op: 'count', label: 'Count' }, { op: 'sum', label: 'Sum' }, { op: 'avg', label: 'Average' }, { op: 'min', label: 'Minimum' }, { op: 'max', label: 'Maximum' },
]

// The source picker: an entity type and what of it the block shows
function SourcePicker({ type, initial, onDone, onCancel }: { type: BoundType; initial: Binding; onDone(b: Binding, name: string): void; onCancel?(): void }) {
  const [types, setTypes] = useState<VersionInfo[]>([])
  const [b, setB] = useState<Binding>(initial)
  useEffect(() => {
    void Entities.listEntityTypes().then((r) => setTypes(r.entityTypes ?? [])).catch(() => setTypes([]))
  }, [])
  const desc = useQuery<{ entity?: EntityType }>(b.entity ? 'entity.describe' : undefined, { id: b.entity, published: true })
  const t = desc.data?.entity
  const fieldSelect = (label: string, value: string | undefined, fields: { id: string; name: string }[], set: (v: string | undefined) => void, none = 'None') => (
    <TextField select size="small" label={label} value={value ?? ''} onChange={(e) => set(e.target.value || undefined)} sx={{ minWidth: 160 }}>
      <MenuItem value=""><em>{none}</em></MenuItem>
      {fields.map((f) => <MenuItem key={f.id} value={f.id}>{f.name}</MenuItem>)}
    </TextField>
  )
  const whereField = b.where ? Object.keys(b.where)[0] : undefined
  const whereOptions = pickable(t, 'status').find((f) => f.id === whereField)?.options ?? []
  const agg = b.aggregates?.[0] ?? { op: 'count' as AggregateOp }
  const ok = !!b.entity && !!t && (type === boundFigure || columnsOf(b, t).length > 0) && (agg.op === 'count' || !!agg.field)
  return (
    <Stack spacing={1.5} sx={{ p: 1.5, border: 1, borderColor: 'divider', borderRadius: 1 }} data-bound-picker>
      <Typography variant="subtitle2">{type === boundTable ? 'Live table of records' : 'Live figure'}</Typography>
      <Stack direction="row" spacing={1} useFlexGap sx={{ flexWrap: "wrap" }}>
        <Autocomplete size="small" sx={{ minWidth: 220 }} options={types} getOptionLabel={(o) => o.name || o.entityId}
          value={types.find((x) => x.entityId === b.entity) ?? null} isOptionEqualToValue={(a, v) => a.entityId === v.entityId}
          onChange={(_, v) => setB({ entity: v?.entityId })} renderInput={(params) => <TextField {...params} label="Records of" />} />
        {t && fieldSelect('Only where', whereField, pickable(t, 'status'), (v) => setB({ ...b, where: v ? { [v]: pickable(t, 'status').find((f) => f.id === v)?.options?.[0]?.id } : undefined }), 'All records')}
        {t && whereField && (
          <TextField select size="small" label="is" value={String(b.where?.[whereField] ?? '')} onChange={(e) => setB({ ...b, where: { [whereField]: e.target.value } })} sx={{ minWidth: 120 }}>
            {whereOptions.map((o) => <MenuItem key={o.id} value={o.id}>{o.name}</MenuItem>)}
          </TextField>
        )}
      </Stack>
      {t && type === boundTable && (
        <Stack direction="row" spacing={1} useFlexGap sx={{ flexWrap: "wrap" }}>
          <Autocomplete multiple size="small" sx={{ minWidth: 260 }} options={pickable(t, 'column')} getOptionLabel={(f) => f.name}
            value={columnsOf(b, t).map((id) => t.fields.find((f) => f.id === id)).filter((f) => !!f)}
            onChange={(_, v) => setB({ ...b, columns: v.map((f) => f.id) })} renderInput={(params) => <TextField {...params} label="Columns" />} />
          {fieldSelect('Status chips', b.status, pickable(t, 'status'), (v) => setB({ ...b, status: v, columns: v && !columnsOf(b, t).includes(v) ? [...columnsOf(b, t), v] : b.columns }))}
          {fieldSelect('Sort by', b.sort?.[0]?.field, pickable(t, 'column'), (v) => setB({ ...b, sort: v ? [{ field: v }] : undefined }), 'Any order')}
          <TextField size="small" type="number" label="Rows" value={limitOf(b)} onChange={(e) => setB({ ...b, limit: Number(e.target.value) || undefined })} sx={{ width: 90 }} />
        </Stack>
      )}
      {t && type === boundFigure && (
        <Stack direction="row" spacing={1} useFlexGap sx={{ flexWrap: "wrap" }}>
          <TextField select size="small" label="Show" value={agg.op} onChange={(e) => setB({ ...b, aggregates: [{ op: e.target.value as AggregateOp, field: e.target.value === 'count' ? undefined : agg.field }] })} sx={{ minWidth: 120 }}>
            {ops.map((o) => <MenuItem key={o.op} value={o.op}>{o.label}</MenuItem>)}
          </TextField>
          {agg.op !== 'count' && fieldSelect('Of', agg.field, pickable(t, 'measure'), (v) => setB({ ...b, aggregates: [{ op: agg.op, field: v }] }), 'Choose a field')}
          {fieldSelect('By', b.groupBy, pickable(t, 'group'), (v) => setB({ ...b, groupBy: v }), 'No grouping')}
        </Stack>
      )}
      <Stack direction="row" spacing={1}>
        <Button size="small" variant="contained" disabled={!ok} onClick={() => onDone(b, t?.name ?? '')}>Done</Button>
        {onCancel && <Button size="small" onClick={onCancel}>Cancel</Button>}
      </Stack>
    </Stack>
  )
}

function BoundView({ node, editor, getPos, selected }: NodeViewProps) {
  const type = node.type.name as BoundType
  const b = (node.attrs.binding ?? {}) as Binding
  const written = (node.attrs.written ?? undefined) as BoundWritten | undefined
  const writer = mayWriteBack(editor)
  const [editing, setEditing] = useState(false)
  const desc = useQuery<{ entity?: EntityType }>(b.entity ? 'entity.describe' : undefined, { id: b.entity, published: true })
  const t = desc.data?.entity
  const choose = (next: Binding, name: string) => {
    setEditing(false)
    setAttr(editor, getPos, 'binding', next)
    // A block without a caption takes the records' name
    const pos = typeof getPos === 'function' ? getPos() : undefined
    if (pos !== undefined && !editor.state.doc.nodeAt(pos)?.textContent && name) {
      editor.view.dispatch(editor.state.tr.insertText(name, pos + 1).setMeta(suggestedMeta, true))
    }
  }
  let body: React.ReactNode
  if (!b.entity || editing) {
    body = writer
      ? <SourcePicker type={type} initial={b} onDone={choose} onCancel={b.entity ? () => setEditing(false) : undefined} />
      : <Typography variant="body2" color="text.secondary">Not connected to any records yet</Typography>
  } else if (desc.error) {
    body = <>{type === boundTable ? <><Restricted /><WrittenTable w={written ?? {}} /></> : <><Restricted /><WrittenFigure w={written ?? {}} /></>}</>
  } else if (!t) {
    body = type === boundTable ? <WrittenTable w={written ?? {}} /> : <WrittenFigure w={written ?? {}} />
  } else {
    body = type === boundTable
      ? <LiveTable b={b} t={t} written={written} editor={editor} getPos={getPos} />
      : <LiveFigure b={b} t={t} written={written} editor={editor} getPos={getPos} />
  }
  return (
    <NodeViewWrapper as="figure" className={`rt-bound rt-${type}`} data-bound={type === boundTable ? 'table' : 'figure'}
      style={{ margin: '1em 0', outline: selected ? '2px solid var(--mui-palette-primary-main, Highlight)' : undefined, outlineOffset: 2 }}>
      <Box sx={{ display: 'flex', alignItems: 'center', gap: 1 }}>
        <NodeViewContent as="figcaption" className="rt-bound-caption" style={{ fontWeight: 600, flex: 1, minHeight: '1.4em' }} />
        {writer && b.entity && !editing && (
          <Box contentEditable={false}>
            <Tooltip title="Change what it shows"><IconButton size="small" onClick={() => setEditing(true)} aria-label="Change what it shows"><SettingsIcon fontSize="small" /></IconButton></Tooltip>
          </Box>
        )}
      </Box>
      <Box contentEditable={false} sx={{ mt: 0.5, userSelect: 'text' }}>{body}</Box>
    </NodeViewWrapper>
  )
}

function boundNode(name: BoundType, tag: 'table' | 'figure') {
  return Node.create<object, BoundStorage>({
    name,
    group: 'block',
    content: 'inline*',
    defining: true,
    isolating: true,
    addAttributes: () => ({
      binding: { default: {}, parseHTML: (el) => JSON.parse((el as HTMLElement).dataset.binding || '{}'), renderHTML: (a) => ({ 'data-binding': JSON.stringify(a.binding ?? {}) }) },
      written: { default: {}, parseHTML: (el) => JSON.parse((el as HTMLElement).dataset.written || '{}'), renderHTML: (a) => ({ 'data-written': JSON.stringify(a.written ?? {}) }) },
    }),
    ...(name === boundTable ? { addStorage: () => ({ writeBack: false }) } : {}),
    parseHTML: () => [{ tag: `figure[data-bound="${tag}"]`, contentElement: 'figcaption' }],
    renderHTML: ({ HTMLAttributes }) => ['figure', mergeAttributes(HTMLAttributes, { 'data-bound': tag, class: `rt-bound rt-${name}` }), ['figcaption', 0]],
    addNodeView: () => ReactNodeViewRenderer(BoundView),
  })
}

export const BoundTable = boundNode(boundTable, 'table')
export const BoundFigure = boundNode(boundFigure, 'figure')
