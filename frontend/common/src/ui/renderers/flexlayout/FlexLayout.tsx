// layout.flex: an application's own docked sub-tabs (flexlayout-react, as
// the workbench). The server sends the layout; each tab's content is the
// child keyed by the tab's id, rendered while shown. Selecting and closing
// tabs are events. The user's own arrangement is kept per user and page in
// the ui.layouts setting and used while its tabs are the server's; it says
// only where the tabs are (arranged.ts).

import { Actions, Layout, Model, TabNode, type IJsonModel, type IJsonRowNode } from 'flexlayout-react'
import { Box, Tab, Tabs } from '@mui/material'
import { Suspense, useEffect, useMemo, useRef, useState } from 'react'
import { useCompact } from '../../compact.ts'
import { Config } from '../../../services/Config.ts'
import { configStore, useSetting } from '../../../settings/configStore.ts'
import { log } from '../../../logging/index.ts'
import type { RendererProps } from '../../points.ts'
import { renderTabLabel } from '../../../workbench/renderTabLabel.tsx'
import { arranged } from './arranged.ts'
import { stackOf } from './stacked.ts'

const logger = log.In('ui').Tags('layout')

interface LayoutProp {
  row: IJsonRowNode
}

interface SavedLayout {
  id: string
  model: string
}

function tabIds(row: unknown): string[] {
  const ids: string[] = []
  const walk = (n: { type?: string; id?: string; children?: unknown[] }) => {
    if (n.type === 'tab' && n.id) ids.push(n.id)
    for (const c of n.children ?? []) walk(c as never)
  }
  walk(row as never)
  return ids.sort()
}

function selectedTabs(row: unknown): string[] {
  const out: string[] = []
  const walk = (n: { type?: string; selected?: number; children?: { id?: string }[] }) => {
    if (n.type === 'tabset') {
      const t = n.children?.[n.selected ?? 0]
      if (t?.id) out.push(t.id)
    }
    for (const c of n.children ?? []) walk(c as never)
  }
  walk(row as never)
  return out
}

async function save(id: string, model: Model) {
  if (!configStore.available) return // a client without settings (a guest's) keeps none
  try {
    const view = await Config.get({ section: 'ui.layouts', scope: 'user' })
    const layouts = ((view.value?.layouts as SavedLayout[]) ?? []).filter((l) => l.id !== id)
    layouts.push({ id, model: JSON.stringify(model.toJson().layout) })
    await Config.set({ section: 'ui.layouts', scope: 'user', patch: { layouts }, revision: view.revision })
  } catch (err) {
    logger.fromError(err).warn('cannot keep the arrangement of %s', id)
  }
}

// A phone stacks a layout's panes as tabs, one shown at a time (forge
// 87a-2); a single pane has no tab strip (forge 68w-2)
function StackedTabs(p: RendererProps) {
  const layout = p.props.layout as LayoutProp | undefined
  // the right-most tab set's choice: what a page opens beside its main
  // content (a channel's thread) comes on top on a phone (forge 68g-3)
  const fromServer = selectedTabs(layout?.row ?? {}).at(-1)
  const [own, setOwn] = useState<string | undefined>(fromServer)
  useEffect(() => setOwn(fromServer), [fromServer])
  const { tabs, shown, strip } = stackOf(layout?.row ?? {}, own)
  return (
    <Box data-compact="layout" sx={{ display: 'flex', flexDirection: 'column', height: '100%', minHeight: 240 }}>
      {strip && (
        <Tabs value={shown ?? false} variant="scrollable" scrollButtons="auto" sx={{ borderBottom: 1, borderColor: 'divider', flex: '0 0 auto' }}
          onChange={(_, id: string) => {
            setOwn(id)
            p.emit('select', { id })
          }}>
          {tabs.map((t) => (
            <Tab key={t.id} value={t.id} label={t.name} sx={{ minHeight: 44 }} />
          ))}
        </Tabs>
      )}
      <Box sx={{ flex: 1, minHeight: 0, overflow: 'auto' }}>
        <Suspense fallback={null}>{shown ? p.renderChild(shown) : null}</Suspense>
      </Box>
    </Box>
  )
}

function FlexLayout(p: RendererProps) {
  if (useCompact()) return <StackedTabs {...p} />
  return <DockedLayout {...p} />
}

function DockedLayout(p: RendererProps) {
  const layout = p.props.layout as LayoutProp | undefined
  const id = `${p.session.page}/${p.path.join('/') || p.node.key}`
  const saved = useSetting<SavedLayout[]>('ui.layouts', 'layouts')?.find((l) => l.id === id)
  const serverIds = JSON.stringify(tabIds(layout?.row ?? {}))
  const savedRow = useMemo(() => {
    if (!saved) return undefined
    try {
      const row = JSON.parse(saved.model) as IJsonRowNode
      return JSON.stringify(tabIds(row)) === serverIds ? row : undefined
    } catch {
      return undefined
    }
  }, [saved, serverIds])
  // The model is made again only when the set of tabs changes
  const model = useMemo(() => {
    const json: IJsonModel = {
      global: { tabSetEnableMaximize: false, tabEnableClose: false, tabSetEnableDeleteWhenEmpty: false },
      borders: [],
      layout: arranged(layout?.row ?? { type: 'row', children: [] }, savedRow),
    }
    return Model.fromJson(json)
    // Only a change in the tabs, or the saved arrangement first loading, makes a new model
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [serverIds, !!savedRow])
  // The server selecting a tab
  const selected = JSON.stringify(selectedTabs(layout?.row ?? {}))
  useEffect(() => {
    for (const tab of JSON.parse(selected) as string[]) {
      const node = model.getNodeById(tab)
      if (node instanceof TabNode && !node.isSelected()) model.doAction(Actions.selectTab(tab))
    }
  }, [model, selected])
  const timer = useRef<ReturnType<typeof setTimeout>>(undefined)

  return (
    <div style={{ position: 'relative', width: '100%', height: '100%', minHeight: 240 }}>
      <Layout
        model={model}
        onRenderTab={renderTabLabel}
        // Each tab waits for its own lazy renderers (a doc.markdown editor's
        // chunk): suspending to the page's boundary hid the whole layout,
        // which flexlayout never drew again (forge 7p-6)
        factory={(node) => (
          <div style={{ height: '100%', overflow: 'auto' }}>
            <Suspense fallback={null}>{p.renderChild(node.getId())}</Suspense>
          </div>
        )}
        onAction={(action) => {
          if (action.type === Actions.SELECT_TAB) p.emit('select', { id: action.data.tabNode })
          else if (action.type === Actions.DELETE_TAB) p.emit('close', { id: action.data.node })
          else if (action.type === Actions.MOVE_NODE) p.emit('move', { id: action.data.fromNode, to: action.data.toNode })
          return action
        }}
        onModelChange={(m, action) => {
          if (action.type !== Actions.MOVE_NODE && action.type !== Actions.ADJUST_WEIGHTS && action.type !== Actions.ADJUST_BORDER_SPLIT) return
          clearTimeout(timer.current)
          timer.current = setTimeout(() => void save(id, m), 800)
        }}
      />
    </div>
  )
}

export default FlexLayout
