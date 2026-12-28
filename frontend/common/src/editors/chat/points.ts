// Extension points owned by the chat surfaces (documentation/ChatCompletion.md)

import type { ComponentType } from 'react'
import type { EditorRegistry } from '../../pages/workbench/EditorRegistry.ts'
import type { ChatMode, ToolCall } from '../../services/Conversation.ts'
import type { WorkbenchContextStore } from '../../workbench/context/WorkbenchContextStore.ts'
import { defineExtensionPoint, type Contribution } from '../../workbench/extensions/index.ts'

export type ChatSurface = 'chat' | 'document'

export interface ContextControlProps {
  value: Record<string, unknown> // the conversation's settings for this contribution
  onChange: (value: Record<string, unknown>) => void
  mode?: string // the conversation's chat mode
}

// A control in the composer's ⚙ settings popover. Its id pairs it with the
// server's chat.contextProvider of the same id, which reads the settings;
// the popover hides a control the server has no provider for. Defaults are
// the server's chat.context.defaults.<id> section, edited in Settings.
export interface ChatContextSettingsContribution extends Contribution {
  title: string
  icon?: ComponentType<{ fontSize?: 'small' }>
  Control: ComponentType<ContextControlProps>
  // when(ctx) sees { surface: ChatSurface }
}

export const chatContextSettings = defineExtensionPoint<ChatContextSettingsContribution>(
  'chat.contextSettings',
  'Controls in the chat settings popover, each paired with a server chat.contextProvider',
)

// What a /command can do to the chat it was typed in
export interface ChatCommandContext {
  newConversation: () => void
  // The current conversation (forge 15m): named, gone on with in a new one
  // from its last reply, deleted (forge 15n), and every one listed. The
  // first three are false when nothing has been said yet.
  rename: (title: string) => boolean
  branch: () => boolean
  remove: () => boolean
  showHistory: () => void
  setLevel: (id: string) => boolean // false when there is no such level
  levels: readonly { id: string; label: string }[]
  say: (markdown: string) => void // a note in the transcript, not sent to the model
  commands: readonly ChatCommandContribution[]
  // The current conversation's context settings over their defaults, by
  // chat.contextSettings id, and a change to one of them, sent with the
  // next message as the ⚙ does (forge 15d)
  contextSettings: Record<string, Record<string, unknown>>
  setContextSetting: (id: string, value: Record<string, unknown>) => void
  // The chat modes (forge 15e): those offered on this tab (the mode menu's
  // list), every configured one, the conversation's, a switch to an offered
  // one (stored once the conversation exists), the mode list opened above
  // the composer (false when there is no choice to make), and an editor
  // kind's name, to say where a mode not offered here is
  modes: readonly ChatMode[]
  allModes: readonly ChatMode[]
  mode?: ChatMode
  setMode: (id: string) => void
  newMode: () => boolean // switch to the mode that makes modes (forge 15h: /mode new); false when there is none
  pickMode: () => boolean
  kindName: (kind: string) => string | undefined
  // Sends text as the person's message, in mode when given and configured
  // (forge 35f-3: /continuity)
  send: (text: string, mode?: string) => void
  // The tab's editor registry, to open editors and workbench links
  // (forge 49g-2: /assign opens the agent's conversation)
  registry: EditorRegistry
}

// A /command typed in the composer; the id is the command's name
export interface ChatCommandContribution extends Contribution {
  description: string
  usage?: string // e.g. '<level>'
  run: (arg: string, ctx: ChatCommandContext) => void
}

export const chatCommands = defineExtensionPoint<ChatCommandContribution>(
  'chat.command',
  'Slash commands in the chat composer, such as /new and /level',
)

// What a client tool runs with: the workbench it may read and act on
export interface ClientToolContext {
  registry: EditorRegistry
  store: WorkbenchContextStore
  tabId: string // the chat surface's tab
}

// The card of a client tool that asks the user, such as chat.askChoice
export interface ClientToolCardProps {
  call: ToolCall
  answer: (result: Record<string, unknown>) => void
}

// A tool the model calls that runs in this browser
// (documentation/WorkbenchContext.md › Client tools). The id is the
// tool's name. It may only read the workbench or change what the user sees
// (ui); changing data is for server tools, which ask first. A tool with a
// Card waits for the user to answer it there instead of running.
export interface ChatClientToolContribution extends Contribution {
  title: string
  description: string // for the model
  input?: Record<string, unknown> // the arguments' JSON Schema
  effect: 'read' | 'ui'
  run?: (args: Record<string, unknown>, ctx: ClientToolContext) => Promise<Record<string, unknown>> | Record<string, unknown>
  Card?: ComponentType<ClientToolCardProps>
  // when(ctx) sees { surface: ChatSurface }
}

export const chatClientTools = defineExtensionPoint<ChatClientToolContribution>(
  'chat.clientTool',
  'Tools the model calls that run in the browser, such as workbench.open and chat.askChoice',
)
