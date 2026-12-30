// One section's form: the contributor's Editor or the generic form, with
// dirty tracking, Save and Discard, server errors shown at their paths, and
// a conflict when the section was saved elsewhere meanwhile.

import { Suspense, useEffect, useState } from 'react'
import { Alert, Box, Button, Chip, CircularProgress, IconButton, Paper, Stack, Tooltip, Typography } from '@mui/material'
import EditOutlinedIcon from '@mui/icons-material/EditOutlined'
import { SettingsObject } from '../../editors/settings/SettingsObject.ts'
import { log } from '../../logging/index.ts'
import { Config, ServiceError, type FieldError, type Scope, type View } from '../../services/Config.ts'
import { configStore, useConfig } from '../../settings/configStore.ts'
import { sectionFooters, type ConfigurationContribution } from '../../settings/points.ts'
import { getAt, leaves, patchFrom, rebase, setAt, type Schema, type Value } from '../../settings/schema.ts'
import { useContributions } from '../../workbench/extensions/index.ts'
import { SchemaField, type FieldContext } from './SchemaField.tsx'
import { withSecondStep } from '../../session/secondStep/needed.ts'

const settingsLog = log.In('settings')

// In a narrow card the id has a line of its own under the title and the
// buttons, and the buttons go under the title when they do not fit beside it:
// nothing is cut off or passes the card's edge (forge 099-136)
const narrow = '@container (max-width: 520px)'

// shown is the part of the section's schema to draw: what the user may change
// at the scope. open opens an editor tab: a list's item from its pencil, and
// the section from its own. page draws the section as that tab.
function SectionPanel({ section, shown, scope, open, page, onDirty }: {
  section: ConfigurationContribution
  shown: Schema
  scope: Scope
  open: (object: SettingsObject) => void
  page?: boolean
  onDirty?: (dirty: boolean) => void
}) {
  const schema = section.schema as Schema
  const entry = useConfig(section.id, scope)
  const Footer = useContributions(sectionFooters).find((f) => f.id === section.id)?.Footer
  // The view editing started from: its value is what the patch is computed
  // against and its revision what the server checks
  const [base, setBase] = useState<View>()
  const [draft, setDraft] = useState<Value>()
  const [resets, setResets] = useState<ReadonlySet<string>>(new Set())
  const [errors, setErrors] = useState<FieldError[]>([])
  const [conflict, setConflict] = useState(false)
  const [failure, setFailure] = useState<string>()
  const [saving, setSaving] = useState(false)

  // Saved elsewhere while editing here (an item of its list in a tab of its
  // own, another person): the changes made here move onto what was saved,
  // unless both changed the same thing
  const view = entry.view
  if (view && base && view.revision !== base.revision) {
    const moved = rebase(schema, base.value ?? {}, draft ?? base.value ?? {}, view.value ?? {})
    if (moved) {
      setBase(view)
      setDraft(moved)
      setConflict(false)
    }
  }
  const dirtyNow = !!view && Object.keys(patchFrom(schema, (base ?? view).value ?? {}, draft ?? (base ?? view).value ?? {}, resets)).length > 0
  useEffect(() => onDirty?.(dirtyNow), [onDirty, dirtyNow])

  if (!section.server) {
    return (
      <Panel section={section}>
        <Typography variant="body2" sx={{ color: 'text.secondary' }}>
          This section is declared in the browser only, and browser sections are not stored yet.
        </Typography>
      </Panel>
    )
  }
  if (!entry.view) {
    return <Panel section={section}>{entry.error ? <Alert severity="error">{entry.error}</Alert> : <CircularProgress size={20} />}</Panel>
  }

  const start = base ?? entry.view
  const original = start.value ?? {}
  const value = draft ?? original
  const patch = patchFrom(schema, original, value, resets)
  const dirty = dirtyNow
  const changedElsewhere = base !== undefined && entry.view.revision !== base.revision

  const edit = (next: Value) => {
    if (!base) setBase(entry.view)
    setDraft(next)
  }
  const discard = () => {
    setBase(undefined)
    setDraft(undefined)
    setResets(new Set())
    setErrors([])
    setConflict(false)
    setFailure(undefined)
  }
  const save = async (revision = start.revision) => {
    setSaving(true)
    setFailure(undefined)
    try {
      const secret = leaves(schema).some((l) => l.schema.type === 'secret' && typeof getAt(patch, l.path) === 'string')
      const resp = await withSecondStep(() => Config.set({ section: section.id, scope, patch, revision }, { secret }))
      if (resp.errors?.length) {
        setErrors(resp.errors)
        return
      }
      configStore.put(resp)
      discard()
      settingsLog.With('section', section.id).info('saved %s', section.title)
    } catch (err) {
      if (err instanceof ServiceError && err.status === 409) {
        setConflict(true)
        void configStore.refresh(section.id, scope)
      } else {
        settingsLog.fromError(err).With('section', section.id).warn('cannot save %s', section.title)
        setFailure(err instanceof Error ? err.message : String(err))
      }
    } finally {
      setSaving(false)
    }
  }
  // Saves this form's changes over whatever was saved elsewhere
  const overwrite = async () => {
    setConflict(false)
    try {
      const fresh = await Config.get({ section: section.id, scope })
      configStore.put(fresh)
      await save(fresh.revision)
    } catch (err) {
      setFailure(err instanceof Error ? err.message : String(err))
    }
  }

  const ctx: FieldContext = {
    sectionId: section.id,
    rootSchema: schema,
    sectionScopes: section.scopes,
    scope,
    original,
    draft: value,
    sources: start.sources ?? {},
    resets,
    toggleReset: (path) => {
      if (!base) setBase(entry.view)
      setResets((old) => {
        const next = new Set(old)
        if (!next.delete(path)) next.add(path)
        return next
      })
    },
    errors: Object.fromEntries(errors.map((e) => [e.path, e.message])),
    onChange: (path, v) => edit(setAt(value, path, v)),
    openItem: (list, item) => open(new SettingsObject(section, scope, list, item)),
    page,
  }
  const Editor = section.Editor

  return (
    <Panel
      section={section}
      sticky={page}
      actions={
          <Stack direction="row" spacing={0.25} useFlexGap sx={{ alignItems: 'center', justifyContent: 'flex-end', flexWrap: 'wrap', ml: 'auto', [narrow]: { '& .MuiButton-root': { minWidth: 0, px: 0.75 } } }}>
            {page && (errors.length > 0 || failure) && (
              <Typography variant="body2" role="alert" sx={{ color: 'error.main' }}>
                Not saved
              </Typography>
            )}
            {!section.savesItself && (
              <>
                <Button size="small" disabled={!dirty || saving} onClick={discard}>
                  Discard
                </Button>
                <Button size="small" variant="contained" disabled={!dirty || saving} onClick={() => void save()}>
                  Save
                </Button>
              </>
            )}
            {!page && (
              <Tooltip title="Edit in a tab">
                <IconButton size="small" onClick={() => open(new SettingsObject(section, scope))} aria-label={`Edit ${section.title}`}>
                  <EditOutlinedIcon fontSize="small" />
                </IconButton>
              </Tooltip>
            )}
          </Stack>
      }
    >
      {(conflict || changedElsewhere) && (
        <Alert
          severity="warning"
          sx={{ mb: 1.5 }}
          action={
            <Stack direction="row">
              <Button size="small" color="inherit" onClick={discard}>
                Reload
              </Button>
              {dirty && (
                <Button size="small" color="inherit" onClick={() => void overwrite()}>
                  Overwrite
                </Button>
              )}
            </Stack>
          }
        >
          Changed elsewhere since you started editing.
        </Alert>
      )}
      {failure && (
        <Alert severity="error" sx={{ mb: 1.5 }}>
          {failure}
        </Alert>
      )}
      {errors.length > 0 && (
        <Alert severity="error" sx={{ mb: 1.5 }}>
          {errors.map((e) => (
            <div key={e.path}>
              <code>{e.path || section.id}</code> {e.message}
            </div>
          ))}
        </Alert>
      )}
      {Editor ? (
        <Editor value={value} onChange={(v) => edit(v as Value)} schema={schema} errors={ctx.errors} scope={scope} />
      ) : (
        <SchemaField schema={shown} path="" value={value} ctx={ctx} />
      )}
      {Footer && (
        <Suspense>
          <Footer />
        </Suspense>
      )}
    </Panel>
  )
}

// sticky keeps the title and Save in sight while a long form scrolls
function Panel({ section, sticky, actions, children }: { section: ConfigurationContribution; sticky?: boolean; actions?: React.ReactNode; children: React.ReactNode }) {
  return (
    <Paper variant="outlined" sx={{ p: 1.5, mb: 2, containerType: 'inline-size' }}>
      <Box
        sx={{
          display: 'flex',
          flexWrap: 'wrap',
          alignItems: 'center',
          columnGap: 1,
          rowGap: 0.5,
          mb: 0.5,
          ...(sticky && { position: 'sticky', top: 0, zIndex: 2, bgcolor: 'background.paper', py: 0.5 }),
        }}
      >
        <Typography variant="subtitle1" sx={{ fontWeight: 600, lineHeight: 1.4, [narrow]: { flex: '1 1 130px' } }}>
          {section.title}
        </Typography>
        <Chip
          size="small"
          variant="outlined"
          label={section.id}
          sx={{
            height: 'auto',
            minHeight: 18,
            fontSize: 11,
            fontFamily: 'monospace',
            '& .MuiChip-label': { whiteSpace: 'normal', overflowWrap: 'anywhere' },
            [narrow]: { order: 1 },
          }}
        />
        {actions}
      </Box>
      {section.description && (
        <Typography variant="body2" sx={{ color: 'text.secondary', mb: 1.5 }}>
          {section.description}
        </Typography>
      )}
      {children}
    </Paper>
  )
}

export default SectionPanel
