// AgentOS › Chat: one tab holding a continuous scroll of conversations,
// and a tab for each conversation opened by itself (forge 099-115)
export class ChatObject {
  readonly kind = 'chat'
  readonly id: string
  readonly name: string
  readonly helpText: string
  readonly conversation?: string // the one conversation the tab holds; the Chat tab has none

  constructor(conversation?: { id: string; title?: string }) {
    this.id = conversation?.id ?? 'main'
    this.name = conversation ? conversation.title || 'Untitled chat' : 'Chat'
    this.helpText = conversation?.title || 'Chat with the assistant, which can see what you have open'
    if (conversation) this.conversation = conversation.id
  }
}
