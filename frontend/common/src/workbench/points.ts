// Extension points owned by the workbench

import type { ComponentType, ReactNode } from 'react'
import type { Favorite } from '../favorites/favorites.ts'
import type { EditorRegistry } from '../pages/workbench/EditorRegistry.ts'
import { defineExtensionPoint, type Contribution } from './extensions/index.ts'

export type BorderLocation = 'left' | 'right' | 'top' | 'bottom'

// A tab in one of the workbench's borders, collapsed until clicked
export interface BorderTabContribution extends Contribution {
  name: string
  helpText?: string
  location: BorderLocation
  size?: number // the border's size when open, in pixels; the largest of its tabs wins
  component: ComponentType // usually lazy(() => import(...)), so discovery stays light
}

export const borderTabs = defineExtensionPoint<BorderTabContribution>(
  'workbench.borderTab',
  'Tabs in the workbench borders, such as DevTools and Settings',
)

// What an editor tab edits: the object EditorRegistry.edit was given. An
// object may set its own tab text (name) and tab hover text (helpText).
export interface EditableObject {
  readonly kind: string // the workbench.editor contribution that edits it
  readonly id: string
  readonly name?: string
  readonly helpText?: string
}

export interface EditorProps<T extends EditableObject = EditableObject> {
  object: T
  registry: EditorRegistry // for editors that open other editors
  tabId: string // `<kind>:<id>`, e.g. for useWorkbenchSubject
}

// The editor for one kind of object; the contribution's id is the kind
export interface EditorContribution extends Contribution {
  name: string // e.g. 'Markdown'; a tab whose object has no name is '<name> <id>'
  // Usually lazy(() => import(...)). Typed for any object; the host passes
  // the tab's object, of the contribution's kind.
  component: ComponentType<EditorProps<never>>
  // Its tabs reopen after a reload, from the object saved in the tab; set it
  // only when the object is plain data (app tabs are)
  restorable?: boolean
}

export const editors = defineExtensionPoint<EditorContribution>(
  'workbench.editor',
  'Editors for the kinds of object a workbench tab can edit, such as Markdown and Chat',
)

// What a side view or a command gets: the registry, to open editors
export interface WorkbenchContext {
  registry: EditorRegistry
}

// What a side view gets: at is a place inside it, such as a space's id in
// Spaces; undefined is all of it
export interface SideViewProps extends WorkbenchContext {
  at?: string
}

// A section of the main menu (forge 89a); the contribution's id is the name
// commands and side views give as their section. Every section starts
// closed, and all but Apps are under Advanced (forge 89k)
export interface MenuSectionContribution extends Contribution {
  icon: ComponentType<{ fontSize?: 'small' | 'medium' }> // all that shows of it in the collapsed menu
}

export const menuSections = defineExtensionPoint<MenuSectionContribution>(
  'workbench.menuSection',
  'Sections of the main menu, such as Apps and Files and Notes',
)

// A view that opens in the main menu's place with a back arrow, such as the
// Context tree: an entry of its section, among the commands by order
export interface SideViewContribution extends Contribution {
  title: string
  icon: ComponentType<{ fontSize?: 'small' | 'medium' }>
  section: string // the id of a workbench.menuSection
  component: ComponentType<SideViewProps> // usually lazy(() => import(...))
}

export const sideViews = defineExtensionPoint<SideViewContribution>(
  'workbench.sideView',
  'Views that open inside the main menu, such as Context',
)

// A small item at the foot of the main menu, above the notification bell
// (forge 47c-4: Time tracking's running timer). It draws nothing when it
// has nothing to show. With collapsed the menu is 52 px wide: draw a
// MenuButton (workbench/MenuButton.tsx), which fits both.
export interface SideBarItemProps extends WorkbenchContext {
  collapsed?: boolean
}

export interface SideBarItemContribution extends Contribution {
  component: ComponentType<SideBarItemProps> // usually lazy(() => import(...))
}

export const sideBarItems = defineExtensionPoint<SideBarItemContribution>(
  'workbench.sideBarItem',
  'Small items at the foot of the main menu, such as a running timer',
)

// Something drawn over the workbench wherever it is asked for, on a phone
// too (forge 26m-4: the dialogs of a channel's menu). It draws nothing until
// then; a dialog of one editor belongs in that editor.
export interface OverlayContribution extends Contribution {
  component: ComponentType<WorkbenchContext> // usually lazy(() => import(...))
}

export const overlays = defineExtensionPoint<OverlayContribution>(
  'workbench.overlay',
  'Dialogs drawn over the workbench wherever they are asked for, on a phone too',
)

// A command, such as opening an editor. A command with a section is listed
// in the main menu under that section.
export interface CommandContribution extends Contribution {
  title: string
  icon?: ComponentType<{ fontSize?: 'small' | 'medium' }>
  section?: string // the id of a workbench.menuSection, e.g. 'AI Assistant', or 'Top of the menu' for one always in sight
  run: (ctx: WorkbenchContext) => void
}

export const commands = defineExtensionPoint<CommandContribution>(
  'workbench.command',
  'Commands, such as opening an editor; those with a section are listed in the main menu',
)

// Something to do with words a person reads or wrote: a chat reply, or the
// selected words of a document (forge 73b-1: Save as an idea). It is a
// button beside theirs; TextActionButtons.tsx draws them.
export interface PickedText {
  text: string // as Markdown where it is known, else plain
  title?: string // what the words are from, such as a document's name
}

export interface TextActionContribution extends Contribution {
  title: string // e.g. 'Save as an idea'
  icon: ComponentType<{ fontSize?: 'small' | 'medium' | 'inherit' }>
  run: (ctx: WorkbenchContext, picked: PickedText) => void
}

export const textActions = defineExtensionPoint<TextActionContribution>(
  'workbench.textAction',
  'What can be done with a chat reply or the selected words of a document, such as saving them as an idea',
)

// Opens a subject of one type in its editor, at a place inside it (forge
// 06g): the id is the subject type ('app', 'prefab', 'graph', 'entity'),
// at the link's query, such as { node: 'root/save' }. workbench: links
// (links.ts) and the workbench.open tool use it.
export interface SubjectOpenerContribution extends Contribution {
  open: (registry: EditorRegistry, id: string, at: Record<string, string>) => void | Promise<void>
}

export const subjectOpeners = defineExtensionPoint<SubjectOpenerContribution>(
  'workbench.subjectOpener',
  'Opens a subject type, such as a Forge app or prefab, in its editor from a workbench: link',
)

// Things the person may add to their favorites besides the menu's own
// entries (forge 89b), such as channels or mail folders: a group in the Edit
// favorites dialog. The component reads its list with its own hooks and
// hands it to children; it hands none where its app is not installed.
export interface FavoriteSourceContribution extends Contribution {
  title: string
  component: ComponentType<{ children: (items: readonly Favorite[]) => ReactNode }>
}

export const favoriteSources = defineExtensionPoint<FavoriteSourceContribution>(
  'workbench.favoriteSource',
  'Lists of things that can be favorites, such as channels, for the Edit favorites dialog',
)
