// form.fill (forge 45c): a form or an entity type's fields to fill in, from
// the forms.fill query's view. It keeps the answers while they are typed,
// shows each field whose condition holds, walks the steps of a form with
// pages, checks required fields and emits submit {answers}; the prefab
// around it sends form.submit or record.create and gives back problems,
// error and done. The logic is forms/fill.ts.

import { useMemo, useState } from 'react'
import { Alert, Box, Button, Link, Stack, Typography } from '@mui/material'
import type { RendererProps } from '../../points.ts'
import type { Field } from '../record/fields.ts'
import { FieldInput } from '../record/FieldEditor.tsx'
import { Forms } from '../../../services/Forms.ts'
import type { Answers } from '../../../forms/conditions.ts'
import { initial, isEmpty, isLayout, missing, nextText, problemsOf, shown, stepOf, steps, type FillField, type FillView } from '../../../forms/fill.ts'

const str = (v: unknown) => (v === undefined || v === null ? '' : String(v))

function isFile(f: FillField): boolean {
  const e = f.editor
  if (!e) return false
  return e.type === 'file' || (e.type === 'list' && (e.items as { type?: string } | undefined)?.type === 'file')
}

function problemsProp(v: unknown): { byField: Record<string, string>; error: string } {
  if (Array.isArray(v)) return problemsOf(v as { path?: string; message?: string }[])
  if (v && typeof v === 'object') return { byField: v as Record<string, string>, error: '' }
  return { byField: {}, error: '' }
}

export function FormFill(p: RendererProps) {
  const view = p.props.view as FillView | null | undefined
  if (!view) return <Typography variant="body2" color="text.secondary">Loading…</Typography>
  if (view.problem) return <Alert severity="warning">{view.problem}</Alert>
  // a new view (another form) starts afresh
  return <Filling key={`${view.mode}:${view.form ?? view.entity ?? ''}`} {...p} view={view} />
}

function Filling(p: RendererProps & { view: FillView }) {
  const { view } = p
  const groups = useMemo(() => steps(view), [view])
  const [values, setValues] = useState<Answers>(() => initial(view.fields, p.props.values as Answers | undefined))
  const [step, setStep] = useState(() => Math.min(Math.max(Number(p.props.page) || 0, 0), Math.max(groups.length - 1, 0)))
  const [required, setRequired] = useState<Set<string>>(new Set())
  const given = problemsProp(p.props.problems)
  const [seenProblems, setSeenProblems] = useState(p.props.problems)
  if (p.props.problems !== seenProblems) {
    // the server refused: open the step of the first field it named
    setSeenProblems(p.props.problems)
    const first = Object.keys(given.byField)[0]
    if (first !== undefined) {
      const at = stepOf(groups, first)
      if (at >= 0) setStep(at)
    }
  }
  const disabled = !!p.props.disabled
  const done = !!p.props.done
  const error = str(p.props.error) || given.error
  const { ids } = shown(view.fields, values)

  if (done) {
    const next = view.next && { ...view.next, ...nextText(view.next, !!view.draft) }
    return (
      <Stack spacing={2} sx={{ alignItems: 'flex-start' }}>
        <Alert severity="success" sx={{ alignSelf: 'stretch' }}>{view.confirmation || 'Thanks, your answers were sent.'}</Alert>
        {next && <Typography variant="body2">{next.before}<Link href={next.url} target="_blank" rel="noopener">{next.site}</Link>{next.after}</Typography>}
        {p.handles('again') && (
          <Button variant="outlined" onClick={() => {
            setValues(initial(view.fields, p.props.values as Answers | undefined))
            setStep(0)
            setRequired(new Set())
            p.emit('again')
          }}>Fill in again</Button>
        )}
      </Stack>
    )
  }

  const last = groups.length === 0 || step >= groups.length - 1
  const group = groups[step]
  const send = () => {
    const absent = missing(view.fields, values)
    if (absent.length) {
      setRequired(new Set(absent))
      const at = stepOf(groups, absent[0])
      if (at >= 0) setStep(at)
      return
    }
    p.emit('submit', { answers: shown(view.fields, values).answers })
  }
  const next = () => {
    const absent = missing(group?.fields ?? [], values).filter((id) => ids.has(id))
    if (absent.length) {
      setRequired(new Set(absent))
      return
    }
    setStep(step + 1)
  }

  return (
    <Box component="form" noValidate onSubmit={(e) => { e.preventDefault(); if (last) send(); else next() }} sx={{ minWidth: 0 }}>
      <Stack spacing={2}>
        {!p.props.hideTitle && (
          <Box>
            <Typography variant="h5" component="h2">{view.title}</Typography>
            {view.description && <Typography variant="body2" color="text.secondary" sx={{ mt: 0.5, whiteSpace: 'pre-wrap' }}>{view.description}</Typography>}
          </Box>
        )}
        {groups.length > 1 && (
          <Box>
            <Typography variant="overline" color="text.secondary">Step {step + 1} of {groups.length}</Typography>
            {group?.title && <Typography variant="h6" component="h3">{group.title}</Typography>}
          </Box>
        )}
        {(group?.fields ?? []).filter((f) => ids.has(f.id)).map((f) => {
          if (isLayout(f)) {
            if (f.kind === 'heading') return <Typography key={f.id} variant="h6" component="h3">{f.label}</Typography>
            if (f.kind === 'pageBreak') return null
            return <Typography key={f.id} variant="body2" sx={{ whiteSpace: 'pre-wrap' }}>{f.label || f.help}</Typography>
          }
          const editor = { ...f.editor, name: f.label || f.editor!.name, required: f.required } as unknown as Field
          const file = isFile(f) && view.mode === 'form'
          const problem = given.byField[f.id] || (required.has(f.id) && isEmpty(values[f.id]) ? 'Required' : '')
          return (
            <Box key={f.id}>
              <FieldInput field={editor} value={values[f.id]} problem={problem || undefined} disabled={disabled}
                entity={view.mode === 'entity' ? view.entity : undefined}
                upload={file && view.form ? (picked) => Forms.upload(view.form!, f.id, picked) : undefined}
                onChange={(v) => setValues((old) => ({ ...old, [f.id]: v }))} />
              {f.help && <Typography variant="caption" color="text.secondary" sx={{ display: 'block', mt: 0.5 }}>{f.help}</Typography>}
            </Box>
          )
        })}
        {error && <Alert severity="error">{error}</Alert>}
        <Stack direction="row" spacing={1}>
          {step > 0 && <Button onClick={() => setStep(step - 1)} disabled={disabled}>Back</Button>}
          <Button type="submit" variant="contained" disabled={disabled}>{last ? (view.submitText || str(p.props.submitLabel) || 'Send') : 'Next'}</Button>
        </Stack>
      </Stack>
    </Box>
  )
}
