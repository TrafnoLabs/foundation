// One item of a settings list, such as a model of the catalog, edited and
// saved on its own (forge 89f). The section keeps its list as one value, so
// a save puts the item into the list as it is at that moment: other items
// changed meanwhile, in another tab or by someone else, stay as they are.

import { useEffect, useMemo, useState } from 'react'
import { Alert, Box, Button, CircularProgress, Stack, Typography } from '@mui/material'
import { log } from '../../logging/index.ts'
import type { EditorRegistry } from '../../pages/workbench/EditorRegistry.ts'
import { Config, ServiceError, type FieldError, type View } from '../../services/Config.ts'
import { configStore, useConfig } from '../../settings/configStore.ts'
import type { ConfigurationContribution } from '../../settings/points.ts'
import { deepEqual, emptyValue, getAt, indexOfItem, join, keyOf, schemaAt, setAt, type Schema, type Value } from '../../settings/schema.ts'
import { SchemaField, type FieldContext } from '../../tabs/settings/SchemaField.tsx'
import { SettingsObject, scopeNames } from './SettingsObject.ts'
import { withSecondStep } from '../../session/secondStep/needed.ts'

const settingsLog = log.In('settings')

interface Props {
  section: ConfigurationContribution
  object: SettingsObject
  list: string
  registry: EditorRegistry
  tabId: string
  onDirty: (dirty: boolean) => void
}

export function ItemEditor({ section, object, list, registry, tabId, onDirty }: Props) {
  const { scope, key } = object
  const schema = section.schema as Schema
  const listSchema = schemaAt(schema, list)
  const itemSchema = listSchema?.items
  const keyName = keyOf(listSchema)
  const entry = useConfig(section.id, scope)
  const blank = useMemo(() => (itemSchema ? emptyValue(itemSchema) : {}) as Value, [itemSchema])
  // While editing: the item as it was when editing started, and as it is now
  const [edit, setEdit] = useState<{ base: unknown; draft: Value }>()
  const [errors, setErrors] = useState<FieldError[]>([])
  const [failure, setFailure] = useState<string>()
  const [saving, setSaving] = useState(false)
  const [saved, setSaved] = useState(false)

  const itemsOf = (view: View | undefined) => {
    const items = getAt(view?.value, list)
    return Array.isArray(items) ? (items as unknown[]) : []
  }
  const places = (items: unknown[]) => (key === undefined ? -1 : indexOfItem(items, keyName, key))

  const items = itemsOf(entry.view)
  const index = places(items)
  const stored = key === undefined ? blank : items[index]
  const draft = edit?.draft ?? (stored as Value | undefined)
  const dirty = !!edit && !deepEqual(edit.draft, edit.base)
  useEffect(() => onDirty(dirty), [onDirty, dirty])

  if (!entry.view) return entry.error ? <Alert severity="error">{entry.error}</Alert> : <CircularProgress size={24} />
  if (!itemSchema || !draft) return <Typography color="text.secondary">“{object.name}” is no longer in {listSchema?.title ?? section.title}.</Typography>

  const gone = key !== undefined && index < 0
  const changedElsewhere = dirty && key !== undefined && !deepEqual(stored, edit.base)
  const discard = () => {
    setEdit(undefined)
    setErrors([])
    setFailure(undefined)
  }

  // Puts the item into the list as the server has it now. A list saved
  // elsewhere at the same moment is read again and the item put into that,
  // unless the item itself changed there; force saves over that too.
  const save = async (force = false) => {
    if (!edit) return
    setSaving(true)
    setFailure(undefined)
    setErrors([])
    try {
      let view = entry.view!
      for (let attempt = 0; ; attempt++) {
        const now = itemsOf(view)
        const at = places(now)
        if (key !== undefined && !force && !deepEqual(now[at], edit.base)) return // the warning says so
        const next = at < 0 ? [...now, edit.draft] : now.map((item, i) => (i === at ? edit.draft : item))
        try {
          const resp = await withSecondStep(() => Config.set({ section: section.id, scope, patch: setAt({}, list, next), revision: view.revision }))
          if (resp.errors?.length) {
            setErrors(resp.errors)
            return
          }
          configStore.put(resp)
          break
        } catch (err) {
          if (!(err instanceof ServiceError && err.status === 409) || attempt === 2) throw err
          view = await Config.get({ section: section.id, scope })
          configStore.put(view)
        }
      }
      settingsLog.With('section', section.id).info('saved %s in %s', object.name, section.title)
      const now = new SettingsObject(section, scope, list, edit.draft)
      discard()
      setSaved(true)
      if (now.id === object.id) {
        registry.rename(tabId, now.name)
      } else {
        // it has a key now, or another one: the tab becomes that item's
        registry.edit(now)
        registry.close(tabId)
      }
    } catch (err) {
      settingsLog.fromError(err).With('section', section.id).warn('cannot save %s', section.title)
      setFailure(err instanceof Error ? err.message : String(err))
    } finally {
      setSaving(false)
    }
  }

  const position = index < 0 ? items.length : index
  const path = join(list, position)
  const whole = entry.view.value ?? {}
  const source = entry.view.sources?.[list]
  const ctx: FieldContext = {
    sectionId: section.id,
    rootSchema: schema,
    sectionScopes: section.scopes,
    scope,
    original: whole,
    draft: setAt(whole, path, draft),
    sources: {},
    resets: new Set(),
    toggleReset: () => {},
    errors: Object.fromEntries(errors.map((e) => [e.path, e.message])),
    onChange: (p, value) => {
      setSaved(false)
      setEdit((old) => ({ base: old ? old.base : stored, draft: setAt(old?.draft ?? draft, p.slice(path.length + 1), value) }))
    },
    page: true,
  }
  // Errors are shown at their fields; the others are listed
  const others = errors.filter((e) => !e.path.startsWith(path + '.'))

  return (
    <Stack spacing={2}>
      {/* Save stays in sight while a long form scrolls */}
      <Stack direction="row" spacing={1} sx={{ alignItems: 'center', position: 'sticky', top: 0, zIndex: 2, bgcolor: 'background.default', py: 1 }}>
        <Box sx={{ flex: 1, minWidth: 0 }}>
          <Typography variant="h6" component="h2" noWrap>
            {object.name}
          </Typography>
          <Typography variant="caption" sx={{ color: 'text.secondary' }}>
            {object.helpText}
          </Typography>
        </Box>
        {saved && !dirty && (
          <Typography variant="body2" role="status" sx={{ color: 'text.secondary' }}>
            Saved
          </Typography>
        )}
        {(errors.length > 0 || failure) && (
          <Typography variant="body2" role="alert" sx={{ color: 'error.main' }}>
            {errors.length > others.length ? 'Not saved: see the fields in red' : 'Not saved'}
          </Typography>
        )}
        <Button size="small" disabled={!dirty || saving} onClick={discard}>
          Discard
        </Button>
        <Button size="small" variant="contained" disabled={!dirty || saving || changedElsewhere} onClick={() => void save()}>
          Save
        </Button>
      </Stack>
      {changedElsewhere && (
        <Alert
          severity="warning"
          action={
            <Stack direction="row">
              <Button size="small" color="inherit" onClick={discard}>
                {gone ? 'Discard' : 'Reload'}
              </Button>
              <Button size="small" color="inherit" onClick={() => void save(true)}>
                {gone ? 'Add it again' : 'Overwrite'}
              </Button>
            </Stack>
          }
        >
          {gone ? 'Removed elsewhere since you started editing.' : 'Changed elsewhere since you started editing.'}
        </Alert>
      )}
      {source && source !== scope && (
        <Alert severity="info">
          “{listSchema?.title ?? section.title}” comes from the {source === 'default' ? 'defaults' : `${source} level`}. Saving keeps a copy of the whole list at the {scopeNames[scope]} level.
        </Alert>
      )}
      {failure && <Alert severity="error">{failure}</Alert>}
      {others.length > 0 && (
        <Alert severity="error">
          {others.map((e) => (
            <div key={e.path}>
              <code>{e.path || section.id}</code> {e.message}
            </div>
          ))}
        </Alert>
      )}
      <SchemaField schema={itemSchema} path={path} value={draft} ctx={ctx} inList />
    </Stack>
  )
}
