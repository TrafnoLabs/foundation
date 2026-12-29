// Messages another editor sends to the chat (forge 35b-5: the rich-text
// editor's AI actions): the chat tab opens and sends each one as the
// person's message, in the mode it names, as if typed there. Requests made
// before the chat tab has mounted wait for it.

import { tabIdOf, type EditorRegistry } from '../../pages/workbench/EditorRegistry.ts'
import { ChatObject } from './ChatObject.ts'

export interface ChatRequest {
  text: string
  mode?: string // a chat mode's id; the conversation's when unset
}

// Which conversation the chat tab is to show (forge 15m): one from the
// history, or a new one
export interface ShowRequest {
  conversation?: string // its id; a new one when unset
  mode?: string // the mode a new one starts in (forge 81c-1); as always when unset
}

type Request = ChatRequest | ShowRequest
type Handler = (r: Request) => void

const waiting: Request[] = []
let handler: Handler | undefined

// askChat opens the chat and sends text as the person's message
export function askChat(registry: EditorRegistry, request: ChatRequest) {
  hand(registry, request)
}

// openChat opens the chat at one of the person's conversations, to go on in
// it: in the tab it has to itself when there is one, else in the Chat tab
export function openChat(registry: EditorRegistry, conversation: string) {
  const own = new ChatObject({ id: conversation })
  if (registry.isOpen(tabIdOf(own))) registry.edit(own)
  else hand(registry, { conversation })
}

// openChatTab opens one of the person's conversations in a tab of its own,
// beside the Chat tab (forge 099-115)
export function openChatTab(registry: EditorRegistry, conversation: { id: string; title?: string }) {
  registry.edit(new ChatObject(conversation))
}

// startChat opens the chat at a new conversation, in mode when one is named
export function startChat(registry: EditorRegistry, mode?: string) {
  hand(registry, { mode })
}

function hand(registry: EditorRegistry, request: Request) {
  registry.edit(new ChatObject())
  if (handler) handler(request)
  else waiting.push(request)
}

// onChatRequest is the chat tab taking requests, those waiting first;
// it returns the function that stops it
export function onChatRequest(h: Handler): () => void {
  handler = h
  for (const r of waiting.splice(0)) h(r)
  return () => {
    if (handler === h) handler = undefined
  }
}
