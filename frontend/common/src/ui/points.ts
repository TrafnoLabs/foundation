// Extension points owned by the server-driven UI renderer
import type { ComponentType, ReactNode } from 'react'
import { defineExtensionPoint, type Contribution } from '../workbench/extensions/index.ts'
import type { EditorRegistry } from '../pages/workbench/EditorRegistry.ts'
import type { UiAction, UiNode } from './types.ts'
import type { UiSession } from './UiSession.ts'

// What a primitive's renderer gets
export interface RendererProps {
  node: UiNode
  path: string[] // the node's key path, for its events
  // The node's props with its local.* bindings resolved
  props: Record<string, unknown>
  session: UiSession
  // Sends one of the node's events, when the tree maps it to a handler
  emit(event: string, data?: Record<string, unknown>): void
  // Whether the tree maps an event to a handler
  handles(event: string): boolean
  // Sets a prop bound to local state (a typed value); false when the prop
  // is not bound locally
  setLocal(prop: string, value: unknown): boolean
  // The rendered children, in order
  children: ReactNode[]
  // Renders one child by key (lazily rendered tabs, graph node bodies)
  renderChild(key: string): ReactNode
  // The rendered contents of a named slot
  slot(name: string): ReactNode[]
}

// The browser half of a primitive: its id is the component type on the
// server's ui.component point, e.g. "mui.button"
export interface RendererContribution extends Contribution {
  component: ComponentType<RendererProps>
}

export const renderers = defineExtensionPoint<RendererContribution>(
  'ui.renderer',
  'Renderers of server-described UI components, by component type (mui.*, layout.flex, graph.canvas)',
)

// What stands beside an app while its person points at things in it (forge
// 97c-1, Change this app): it leads what was pressed to what it is for
export interface InspectorProps {
  app: string
  // The app's name
  name: string
  // What was pressed; none while its viewer looks at their changes (forge
  // 97c-2)
  pointed?: PointedThing
  registry: EditorRegistry
  // Performs the client actions its own pages return, as the app's tab does
  perform(session: UiSession, actions: UiAction[]): void
  onClose(): void
}

export interface PointedThing {
  // Where it came from, innermost first (inspect/places.ts)
  places: string[]
  // What it shows, in a few words
  label: string
  // Which press this was: the same thing may be pressed again
  n: number
}

export interface InspectorContribution extends Contribution {
  // The app it needs installed and open to the viewer; Change this app is
  // not offered without it
  app?: string
  component: ComponentType<InspectorProps>
}

export const inspectors = defineExtensionPoint<InspectorContribution>('ui.inspector', 'What stands beside an app while a person points at things in it (Change this app); the first one is used')
