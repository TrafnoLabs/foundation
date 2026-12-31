// The input for one field of an entity type, chosen by its type
// (record.fieldEditor, and each field of record.form). Values go out in
// the record's format (records.CheckValue): decimals as strings, enums as
// option ids, dateTime in UTC, rich text as a ProseMirror document.

import { useUserNames } from '../../../components/undo/UndoButtons.tsx'
import { lazy, Suspense, useState } from 'react'
import {
  Autocomplete,
  Box,
  Button,
  Checkbox,
  Chip,
  FormControl,
  FormControlLabel,
  FormHelperText,
  IconButton,
  InputAdornment,
  InputLabel,
  MenuItem,
  Select,
  Stack,
  TextField,
  Tooltip,
  Typography,
} from '@mui/material'
import OpenInNewIcon from '@mui/icons-material/OpenInNew'
import { webAddress } from '../../../components/markdown/links.ts'
import { useQuery } from '../../../live/useQuery.ts'
import { docFromText, plainText, Records, type FileRef, type RichTextDoc } from '../../../services/Records.ts'
import type { RendererProps } from '../../points.ts'
import type { ConnectionList } from '../../../services/Connectors.ts'
import { isComputed, same, type Field } from './fields.ts'
import { FieldDisplay } from './FieldValue.tsx'
import { RelationPicker } from '../mui/relation/RelationPicker.tsx'

const str = (v: unknown) => (v === undefined || v === null ? '' : String(v))

// A saved record's markdown field is edited together (forge 07l)
const MarkdownField = lazy(() => import('../doc/DocMarkdown.tsx').then((m) => ({ default: m.MarkdownField })))
const SheetField = lazy(() => import('../doc/DocSheet.tsx').then((m) => ({ default: m.SheetField })))
const RichTextField = lazy(() => import('../doc/DocRichText.tsx').then((m) => ({ default: m.RichTextField })))

export interface FieldInputProps {
  field: Field
  value: unknown
  onChange(value: unknown): void
  // Text-like inputs call it when the user leaves them or presses Enter
  onCommit?(): void
  /** Show the choices of a field with one at once, as a table's cell does; closing them commits */
  open?: boolean
  label?: string
  problem?: string
  disabled?: boolean
  entity?: string
  record?: string
  /** Keeps a chosen file some other way than for a record of entity, as a form's does */
  upload?(file: File): Promise<{ file?: FileRef }>
}

// How a file input keeps a file, or nothing when it cannot
function keeper({ entity, upload }: FieldInputProps) {
  return upload ?? (entity ? (f: File) => Records.upload(entity, f) : undefined)
}

// Text typed into a number, decimal or JSON field, kept while it does not
// parse yet, and replaced when the value changes from outside
function useText(value: unknown, show: (v: unknown) => string): [string, (t: string) => void] {
  const [text, setText] = useState(() => show(value))
  const [seen, setSeen] = useState(value)
  if (!same(value, seen)) {
    setSeen(value)
    setText(show(value))
  }
  return [text, setText]
}

function NumberInput({ field, value, onChange, onCommit, label, problem, disabled, decimal }: FieldInputProps & { decimal: boolean }) {
  const [text, setText] = useText(value, str)
  const [bad, setBad] = useState(false)
  return (
    <TextField size="small" fullWidth label={label} value={text} disabled={disabled} error={!!problem || bad}
      helperText={problem || (bad ? 'Not a number' : undefined)}
      slotProps={{ htmlInput: { inputMode: 'decimal' }, input: field.currency ? { endAdornment: <InputAdornment position="end">{field.currency}</InputAdornment> } : undefined }}
      onChange={(e) => {
        const t = e.target.value.trim()
        setText(e.target.value)
        if (t === '') {
          setBad(false)
          onChange(null)
          return
        }
        const ok = /^-?\d+(\.\d*)?$/.test(t)
        setBad(!ok)
        if (ok) onChange(decimal ? t : Number(t))
      }}
      onBlur={onCommit} onKeyDown={(e) => e.key === 'Enter' && onCommit?.()} />
  )
}

function JsonInput({ value, onChange, onCommit, label, problem, disabled }: FieldInputProps) {
  const [text, setText] = useText(value, (v) => (v === undefined || v === null ? '' : JSON.stringify(v, null, 2)))
  const [bad, setBad] = useState<string>()
  return (
    <TextField size="small" fullWidth multiline minRows={2} label={label} value={text} disabled={disabled} error={!!problem || !!bad}
      helperText={problem || bad} slotProps={{ htmlInput: { style: { fontFamily: 'monospace' } } }}
      onChange={(e) => {
        setText(e.target.value)
        if (e.target.value.trim() === '') {
          setBad(undefined)
          onChange(null)
          return
        }
        try {
          onChange(JSON.parse(e.target.value))
          setBad(undefined)
        } catch (err) {
          setBad((err as Error).message)
        }
      }}
      onBlur={onCommit} />
  )
}

// The local time a dateTime input shows for a UTC value, and back
function toLocal(v: unknown): string {
  if (!v) return ''
  const d = new Date(str(v))
  if (Number.isNaN(d.getTime())) return ''
  const pad = (n: number) => String(n).padStart(2, '0')
  return `${d.getFullYear()}-${pad(d.getMonth() + 1)}-${pad(d.getDate())}T${pad(d.getHours())}:${pad(d.getMinutes())}`
}

// A relation's choices: the target type's records through
// mui.relationPicker (forge 40b), searched as typed and named by its title
// field; a relation to user picks among the tenant's people
function RelationInput(p: FieldInputProps) {
  const target = p.field.relation?.entity ?? ''
  if (target === 'user') return <UserInput {...p} />
  return (
    <RelationPicker entity={target} value={p.value} where={p.field.relation?.where} multiple={!!p.field.relation?.many} label={p.label} problem={p.problem} disabled={p.disabled}
      onChange={(v) => p.onChange(v)} />
  )
}

// People are the tenant's members and guests by name (forge 18a), when the person may
// list them; otherwise their ids are typed
function UserInput({ field, value, onChange, label, problem, disabled }: FieldInputProps) {
  const many = !!field.relation?.many
  const ids = many ? ((value as string[] | null) ?? []).map(str) : value ? [str(value)] : []
  // Ids it holds that the list does not name (a guest invited since it was
  // read) read the list again (forge 099-016)
  const users = useUserNames(ids)
  const options = [...users].map(([id, name]) => ({ id, label: name })).sort((x, y) => x.label.localeCompare(y.label))
  const labelOf = (id: string) => options.find((o) => o.id === id)?.label ?? id
  return (
    // Keyed by the names' count: a free-solo input keeps the text it first
    // showed, the id, until it is made again once the names arrive
    <Autocomplete key={options.length} size="small" multiple={many} freeSolo disabled={disabled}
      options={options.map((o) => o.id)} getOptionLabel={(id) => labelOf(String(id))}
      value={many ? ids : (ids[0] ?? null)}
      onChange={(_, v) => onChange(many ? ((v as string[]) ?? []) : ((v as string | null) ?? null))}
      renderValue={many ? (vals, getItemProps) => (Array.isArray(vals) ? vals : [vals]).map((id, index) => <Chip size="small" label={labelOf(String(id))} {...getItemProps({ index })} key={String(id)} />) : undefined}
      renderInput={(params) => <TextField {...params} label={label} error={!!problem} helperText={problem || (options.length === 0 ? 'User ids' : undefined)} />} />
  )
}

function FileInput(p: FieldInputProps) {
  const { field, value, onChange, label, problem, disabled, entity, record } = p
  const keep = keeper(p)
  const [busy, setBusy] = useState(false)
  const [failed, setFailed] = useState<string>()
  const file = value as FileRef | null
  return (
    <FormControl error={!!problem || !!failed} fullWidth>
      <Typography variant="caption" color="text.secondary">{label}</Typography>
      <Stack direction="row" spacing={1} sx={{ alignItems: 'center' }}>
        {file ? <FieldDisplay field={field} value={file} entity={entity} record={record} /> : <Typography variant="body2" color="text.secondary">No file</Typography>}
        <Button size="small" component="label" disabled={disabled || busy || !keep}>
          {file ? 'Replace…' : 'Upload…'}
          <input type="file" hidden onChange={(e) => {
            const f = e.target.files?.[0]
            if (!f || !keep) return
            setBusy(true)
            setFailed(undefined)
            keep(f).then((r) => r.file && onChange(r.file), (err) => setFailed((err as Error).message)).finally(() => setBusy(false))
          }} />
        </Button>
        {file && <Button size="small" disabled={disabled} onClick={() => onChange(null)}>Remove</Button>}
      </Stack>
      {(problem || failed) && <FormHelperText>{problem || failed}</FormHelperText>}
    </FormControl>
  )
}

// A list of files (forge 7o: a draft's attachments): each file shown with
// Remove, and Attach… uploading one or more, each change sent at once
function FilesInput(p: FieldInputProps) {
  const { field, value, onChange, label, problem, disabled, entity, record } = p
  const keep = keeper(p)
  const [busy, setBusy] = useState(false)
  const [failed, setFailed] = useState<string>()
  const files = (Array.isArray(value) ? value : []) as FileRef[]
  const one: Field = { ...(field.items ?? { id: 'item', name: 'File' }), id: field.id, type: 'file' }
  return (
    <FormControl error={!!problem || !!failed} fullWidth>
      <Typography variant="caption" color="text.secondary">{label}</Typography>
      <Stack direction="row" spacing={1} useFlexGap sx={{ alignItems: 'center', flexWrap: 'wrap' }}>
        {files.length === 0 && <Typography variant="body2" color="text.secondary">No files</Typography>}
        {files.map((f, i) => (
          <Chip key={f.id ?? i} size="small" variant="outlined" disabled={disabled} label={<FieldDisplay field={one} value={f} entity={entity} record={record} />}
            onDelete={() => onChange(files.filter((_, j) => j !== i))} />
        ))}
        <Button size="small" component="label" disabled={disabled || busy || !keep}>
          {busy ? 'Uploading…' : 'Attach…'}
          <input type="file" multiple hidden onChange={(e) => {
            const picked = [...(e.target.files ?? [])]
            if (picked.length === 0 || !keep) return
            setBusy(true)
            setFailed(undefined)
            Promise.all(picked.map(keep))
              .then((rs) => onChange([...files, ...rs.flatMap((r) => (r.file ? [r.file] : []))]), (err) => setFailed((err as Error).message))
              .finally(() => setBusy(false))
          }} />
        </Button>
      </Stack>
      {(problem || failed) && <FormHelperText>{problem || failed}</FormHelperText>}
    </FormControl>
  )
}

function MoneyInput(props: FieldInputProps) {
  const { field, value, onChange, label, problem, disabled } = props
  if (field.currency) return <NumberInput {...props} decimal />
  const m = (value as { amount?: string; currency?: string } | null) ?? {}
  const set = (amount: unknown, currency: string) => onChange(amount === null && !currency ? null : { amount, currency })
  return (
    <Stack direction="row" spacing={1}>
      <NumberInput {...props} decimal value={m.amount ?? null} onChange={(a) => set(a, m.currency ?? '')} />
      <TextField size="small" label="Currency" value={m.currency ?? ''} disabled={disabled} error={!!problem} sx={{ width: 110 }}
        onChange={(e) => set(m.amount ?? null, e.target.value.toUpperCase())} slotProps={{ htmlInput: { maxLength: 3, 'aria-label': `${label} currency` } }} />
    </Stack>
  )
}

// The address of a page (a text field with the format url, forge 099-086):
// typed as text, with a button that opens it in a tab of its own, there also
// for somebody who may not change it
function UrlInput({ field, value, onChange, onCommit, label, problem, disabled }: FieldInputProps) {
  const href = webAddress(value)
  return (
    <TextField size="small" fullWidth label={label} value={str(value)} disabled={disabled} error={!!problem} helperText={problem} required={field.required}
      slotProps={{
        htmlInput: { inputMode: 'url' },
        input: href ? {
          endAdornment: (
            <InputAdornment position="end">
              <Tooltip title={`Open ${label} in a new tab`}>
                <IconButton size="small" edge="end" component="a" sx={{ '@media (pointer: coarse)': { minWidth: 44, minHeight: 44, my: -0.5 } }} href={href} target="_blank" rel="noopener noreferrer" aria-label={`Open ${label} in a new tab`}>
                  <OpenInNewIcon fontSize="small" />
                </IconButton>
              </Tooltip>
            </InputAdornment>
          ),
        } : undefined,
      }}
      onChange={(e) => onChange(e.target.value === '' ? null : e.target.value)} onBlur={onCommit} onKeyDown={(e) => e.key === 'Enter' && (e.target as HTMLElement).tagName === 'INPUT' && onCommit?.()} />
  )
}

export function FieldInput(props: FieldInputProps) {
  const { field, value, onChange, onCommit, problem, disabled } = props
  const label = props.label ?? field.name
  const p = { ...props, label }
  // A rank (a position, forge 30a) is set by record.move, never typed
  if (isComputed(field) || field.type === 'rank') {
    return (
      <Box>
        <Typography variant="caption" color="text.secondary">{label}</Typography>
        <FieldDisplay field={field} value={value} entity={props.entity} record={props.record} />
      </Box>
    )
  }
  const text = (multiline: boolean, shown: string, set: (t: string) => unknown) => (
    <TextField size="small" fullWidth label={label} value={shown} multiline={multiline} minRows={multiline ? 3 : undefined}
      disabled={disabled} error={!!problem} helperText={problem} required={field.required}
      onChange={(e) => onChange(set(e.target.value))} onBlur={onCommit}
      onKeyDown={(e) => e.key === 'Enter' && (!multiline || e.ctrlKey || e.metaKey) && onCommit?.()} />
  )
  switch (field.type) {
    case 'text':
      if (field.format === 'url') return <UrlInput {...p} />
      return text(false, str(value), (t) => (t === '' ? null : t))
    case 'duration':
      return text(false, str(value), (t) => (t === '' ? null : t))
    case 'longText':
      return text(true, str(value), (t) => (t === '' ? null : t))
    case 'richText':
      // A record not saved yet has no room: its text goes with the form as paragraphs
      if (!props.entity || !props.record) return text(true, plainText(value as RichTextDoc), (t) => (t === '' ? null : docFromText(t)))
      return (
        <Suspense fallback={null}>
          <RichTextField entity={props.entity} id={props.record} field={field.id} label={label} disabled={disabled} mode="compact" />
        </Suspense>
      )
    case 'markdown':
      // A record not saved yet has no room: its text goes with the form
      if (!props.entity || !props.record) return text(true, str(value), (t) => (t === '' ? null : t))
      return (
        <Suspense fallback={null}>
          <MarkdownField entity={props.entity} id={props.record} field={field.id} label={label} disabled={disabled} />
        </Suspense>
      )
    case 'sheet':
      return (
        <Box>
          <Typography variant="caption" color="text.secondary">{label}</Typography>
          <Suspense fallback={null}>
            <SheetField entity={props.entity ?? ''} id={props.record ?? ''} field={field.id} label={label} disabled={disabled} height={420} quiet />
          </Suspense>
        </Box>
      )
    case 'number':
      return <NumberInput {...p} decimal={false} />
    case 'decimal':
      return <NumberInput {...p} decimal />
    case 'money':
      return <MoneyInput {...p} />
    case 'bool':
      return (
        <FormControl error={!!problem}>
          <FormControlLabel label={label} control={<Checkbox size="small" checked={value === true} disabled={disabled} onChange={(_, c) => onChange(c)} />} />
          {problem && <FormHelperText>{problem}</FormHelperText>}
        </FormControl>
      )
    case 'date':
      return (
        <TextField size="small" type="date" fullWidth label={label} value={str(value)} disabled={disabled} error={!!problem} helperText={problem}
          slotProps={{ inputLabel: { shrink: true } }} onChange={(e) => onChange(e.target.value || null)} />
      )
    case 'dateTime':
      return (
        <TextField size="small" type="datetime-local" fullWidth label={label} value={toLocal(value)} disabled={disabled} error={!!problem} helperText={problem}
          slotProps={{ inputLabel: { shrink: true } }} onChange={(e) => onChange(e.target.value ? new Date(e.target.value).toISOString() : null)} />
      )
    case 'enum':
    case 'multiEnum': {
      const many = field.type === 'multiEnum'
      const id = `field-${field.id}`
      return (
        <FormControl size="small" fullWidth error={!!problem} disabled={disabled}>
          <InputLabel id={id}>{label}</InputLabel>
          <Select labelId={id} label={label} multiple={many} value={many ? ((value as string[]) ?? []) : str(value)}
            defaultOpen={!many && props.open} onClose={!many && props.open ? onCommit : undefined}
            onChange={(e) => onChange(many ? e.target.value : e.target.value || null)}>
            {!many && <MenuItem value=""><em>None</em></MenuItem>}
            {(field.options ?? []).map((o) => <MenuItem key={o.id} value={o.id}>{o.name}</MenuItem>)}
          </Select>
          {problem && <FormHelperText>{problem}</FormHelperText>}
        </FormControl>
      )
    }
    case 'tags':
      return (
        <Autocomplete size="small" multiple freeSolo options={[]} disabled={disabled} value={(value as string[]) ?? []}
          onChange={(_, v) => onChange(v.map(String))}
          renderInput={(params) => <TextField {...params} label={label} error={!!problem} helperText={problem || 'Press Enter after each tag'} />} />
      )
    case 'relation':
      return <RelationInput {...p} />
    case 'user':
      return <UserInput {...p} />
    case 'file':
      return <FileInput {...p} />
    case 'connection':
      return <ConnectionInput {...p} />
  }
  if (field.type === 'list' && field.items?.type === 'file') return <FilesInput {...p} />
  // json, list, object, volumeFile and any type to come
  return <JsonInput {...p} />
}

// record.fieldEditor: on its own, a text-like field sends change when the
// user leaves it or presses Enter, the others at once
export function RecordFieldEditor(p: RendererProps) {
  const field = p.props.field as Field | undefined
  const server = p.props.value
  const [own, setOwn] = useState<unknown>(server)
  const [seen, setSeen] = useState<unknown>(server)
  if (!same(server, seen)) {
    setSeen(server)
    setOwn(server)
  }
  if (!field) return null
  const textual = ['text', 'longText', 'markdown', 'richText', 'number', 'decimal', 'money', 'duration', 'json', 'list', 'object', 'volumeFile'].includes(field.type) &&
    !(field.type === 'list' && field.items?.type === 'file')
  return (
    <FieldInput field={field} value={own} label={p.props.label as string | undefined} problem={str(p.props.problem) || undefined}
      disabled={!!p.props.disabled} entity={str(p.props.entity) || undefined} record={str(p.props.record) || undefined}
      onChange={(v) => {
        setOwn(v)
        // A value bound to local.* is kept there, as other inputs keep theirs
        // (forge 18e: the Import meeting dialog's file and people)
        if (!textual) {
          p.setLocal('value', v)
          p.emit('change', { value: v })
        }
      }}
      onCommit={() => {
        if (same(own, server)) return
        p.setLocal('value', own)
        p.emit('change', { value: own })
      }} />
  )
}

// A connection field picks among the connections the user may read, of
// types implementing the field's contract when it names one (forge 07c);
// the value is only the id.
function ConnectionInput({ field, value, onChange, label, problem, disabled }: FieldInputProps) {
  const { data } = useQuery<ConnectionList>('connections.list', field.contract ? { contract: field.contract } : {})
  const id = `field-${field.id}`
  const list = data?.connections ?? []
  const missing = !!value && !list.some((c) => c.id === value)
  return (
    <FormControl size="small" fullWidth error={!!problem || missing} disabled={disabled}>
      <InputLabel id={id}>{label}</InputLabel>
      <Select labelId={id} label={label} value={str(value)} onChange={(e) => onChange(e.target.value || null)}>
        <MenuItem value=""><em>None</em></MenuItem>
        {list.map((c) => (
          <MenuItem key={c.id} value={c.id}>
            {c.name}
            {c.status !== 'ok' && <Chip size="small" label={c.status} color={c.status === 'error' ? 'error' : 'default'} sx={{ ml: 1 }} />}
          </MenuItem>
        ))}
        {missing && <MenuItem value={str(value)}>Connection {str(value)}</MenuItem>}
      </Select>
      {(problem || missing) && <FormHelperText>{problem || 'This connection is gone, or you may not see it'}</FormHelperText>}
    </FormControl>
  )
}
