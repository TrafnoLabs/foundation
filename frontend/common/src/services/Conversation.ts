// Client for the backend Conversation handlers
// (backend/features/conversation/rest/conversationhandlers): REST, and
// send as a live call

import { live } from '../live/LiveConnection.ts'
import type { Run, Step } from './Cognition.ts'
import { http, type ResponseStatus, ServiceError } from './http/client.ts'
import type { CaptureResponse, UsageRecord } from './Usage.ts'

export { ServiceError } from './http/client.ts'

// Wire DTOs mirroring backend/features/conversation/rest/conversationdto.
// uint64 IDs are strings, since a JavaScript number cannot hold every uint64.

export interface Conversation {
  id: string
  created: string // RFC 3339
  title?: string // generated after the first round, or the person's own (forge 15m)
  mode?: string // the chat.modes id its rounds run in (forge 06i)
  lastRoundAt: string
  contextSettings?: Record<string, unknown> // by chat.contextSettings id
  // Forge 16d: the workspace it belongs to, and the others it is shown in
  workspace?: string
  shownIn?: string[]
  branched?: Branched // what it was branched from (forge 15m)
  match?: string // of a search: a piece of the message or reply that holds the text
  deleted?: string // when it was deleted (forge 15n)
  removedFrom?: string // when a deleted one is removed for good
}

// Where a branch comes from (forge 15m)
export interface Branched {
  conversationId: string
  roundId: string // the round it was branched after
  title?: string // the conversation's name now
}

// Where a cited segment opens: a Chronicle entry, a Volume file's lines,
// or a record (entity and recordId).
// For a Volume chunk the offsets and lines are exact while the file is
// unchanged since it was indexed.
export interface SegmentLocation {
  entryId?: string // a Chronicle entry
  volumeId?: string
  path?: string // relative to the knowledge base root, with '/' and the extension
  start?: number
  end?: number
  startLine?: number
  endLine?: number
  page?: number // the pages of a PDF it is on, from 1 (forge 84b-3)
  pageEnd?: number
  scan?: boolean // an AI model read a page of it from its picture (forge 84c-2)
  heading?: string
  entity?: string // a record: its entity type and id
  recordId?: string
  board?: string // a Blackboards section's board and version (forge 18f)
  version?: string
  link?: string // a workbench: link that opens it (forge 18f)
}

// One segment a round injected, cited as [number], with the numbers the
// Context inspector shows: score = rrf · axisMult · grounding
export interface RoundSegment {
  number: number
  sourceId: string // library or chronicle
  key: string // what feedback counts against: a chunk's content hash, an entry's id
  title: string
  snippet: string
  location: SegmentLocation
  also?: string[] // other paths holding the same text
  score: number
  rrf: number
  axisMult: number
  grounding: number
  vectorRank?: number // 1-based; absent when the vector search missed it
  keywordRank?: number
  pinned?: boolean // put in before the rest, such as the Chronicle entries chosen for the round
  reason?: string // why a pinned segment is in: checked, parent, stage 1 · retrieved, …
  tokens: number
}

// The verdict on a reply: 👍 up, 👎 down, 🚫 ignore; absent is neutral
export type RoundFeedback = 'up' | 'down' | 'ignore'

// 0 while the reply streams, 200 when done, 499 stopped by the user, else the failure's status
export const roundStopped = 499

export interface Round {
  id: string
  conversationId: string
  time: string
  text: string // the user's message
  reply: string
  level: string
  model: string
  status: number
  finishReason?: string
  error?: string // the failure's message
  workbench?: unknown // the workbench snapshot sent with the message
  mode?: string // the chat.modes id it ran in (forge 06i)
  activity?: RoundGesture[] // the person's gestures sent with the message, oldest first (forge 15d)
  preMode?: PreModeDecision // what the pre-mode decided before the round ran (forge 15f)
  inputTokens: number // includes cachedTokens
  cachedTokens: number
  outputTokens: number // excludes thinkingTokens
  thinkingTokens: number
  costMicros: number // millionths of currency; 10 000 to a credit when it is 'credits'
  currency?: string
  grounded?: 'google' // the reply rests on Google Search: it is shown here and used nowhere else (forge 67d)
  suggestions?: string // Google's HTML to show with it, unchanged
  latencyMs: number
  feedback?: RoundFeedback
  segments?: RoundSegment[] // what the round injected, [1] first
  toolCalls?: ToolCall[] // in the order the model made them
  followed?: Followed[] // what the round followers did, as the reply streamed (not stored)
  retry?: Retry // the last busy provider's retry, as the reply streamed (not stored)
}

export interface DebugRoundRequest {
  roundId: string
}

// One call to a model a round made, with its text while Debug capture
// keeps it
export interface ModelCall extends UsageRecord {
  capture?: CaptureResponse
}

// One of a round's runs with its steps
export interface DebugRun extends Run {
  trace?: Step[]
}

export interface DebugRoundResponse extends ResponseStatus {
  round?: Round // with its tool calls
  calls?: ModelCall[] // oldest first
  runs?: DebugRun[] // oldest first
}

// What the pre-mode decided for a round (forge 15f)
export interface PreModeDecision {
  decision: string // what its graph said: stay, switch or ask
  mode: string // the mode it named
  confidence: number
  reason: string
  ms: number
  from: string // the mode the round was in before
  outcome: 'stayed' | 'switched' | 'asked-switched' | 'asked-stayed' | 'timeout' | 'failed'
  error?: string
}

// The data of a send's mode event: the pre-mode switched the round (forge 15f)
export interface ModeSwitch {
  from: string
  to: string
  reason?: string
  round: Round
}

// One of the person's gestures a round was sent with (forge 15d): what
// activity.mine gave, kept with the round after the stream drops it
export interface RoundGesture {
  id: string
  start: string
  time: string
  app?: string
  summary: string
  repeats?: number
  asks?: { name: string; question: string; default?: unknown }[] // values to ask for each run (forge 15g)
}

// A model call tried again because the provider was busy (429 or 503)
export interface Retry {
  try: number // from 1
  waitMs: number
  status: number
}

export type ToolEffect = 'none' | 'read' | 'write' | 'external' | 'ui'

// running: a server tool runs; awaiting: waits for the user's approval;
// client: waits for this browser to run it (or the user to answer it);
// planned: a write a planning run held (forge 26j-3b, a bot's plan)
export type ToolCallStatus = 'running' | 'awaiting' | 'client' | 'done' | 'failed' | 'denied' | 'timeout' | 'planned'

export type ToolApproval = 'auto' | 'approved' | 'always' | 'denied' | 'agent' | 'planned'

// One tool call of a round. A "tool" event brings it each time its status
// changes; awaiting and client calls wait for Conversations.answer.
export interface ToolCall {
  callId: string // unique in its round
  step: number
  name: string // e.g. kb.search
  title?: string
  effect?: ToolEffect
  location?: 'server' | 'client'
  args: Record<string, unknown>
  status: ToolCallStatus
  approval?: ToolApproval
  summary?: string // one line of markdown
  error?: string
  result?: unknown // what the model saw, once it ended
  cited?: number[] // the citations the result added
  durationMs?: number
  time?: string
}

// A chat.clientTool contribution as declared with a message
export interface ClientToolDeclaration {
  name: string
  title?: string
  description: string
  input?: Record<string, unknown> // the arguments' JSON Schema
  effect: 'read' | 'ui'
  waitsForUser?: boolean
}

// What a round follower did after the reply, such as Chronicle's memory update
export interface Followed {
  follower: string // the server's chat.roundFollower id, e.g. chronicle
  summary: string // one line of markdown
  data?: unknown // the follower's details, e.g. { updated, proposed } entry refs
}

export interface ListRequest {
  before?: string // only conversations after this one in the list
  limit?: number // 5 by default, at most 50
  ids?: string[] // only these conversations
  workspace?: string // one of the caller's workspaces (forge 16d); empty is Default unless ids are given
  allWorkspaces?: boolean // every workspace's (forge 15m)
  search?: string // only those whose name, messages or replies hold this text (forge 15m)
  deleted?: boolean // the deleted ones instead, of every workspace, the last deleted first (forge 15n)
}

export interface ListResponse extends ResponseStatus {
  conversations?: Conversation[] // the latest round first
  more?: boolean
}

export interface RoundsRequest {
  conversationId: string
}

export interface RoundsResponse extends ResponseStatus {
  rounds?: Round[] // oldest first
}

export interface SendRequest {
  conversationId?: string // omitted starts a new conversation
  text: string
  level?: string // the default level when omitted
  mode?: string // a chat.modes id; the conversation's, else the default, when omitted
  workbench?: unknown // the workbench snapshot
  contextSettings?: Record<string, unknown>
  clientTools?: ClientToolDeclaration[] // the tools the model may call in this browser
  offered?: string[] // the chat.modes ids offered here, which the pre-mode chooses among (forge 15f)
  modeChosen?: boolean // the person chose mode for this message: no pre-mode
  undoes?: string // a round this message runs again, which leaves the history (Undo of a switch)
  workspace?: string // the tab's workspace (forge 16c): its active Volumes and entries; the caller's Default when omitted
}

// Answers a waiting tool call: approval for an awaiting one, result or
// error for a client one
export interface AnswerRequest {
  roundId: string
  callId: string
  approval?: Exclude<ToolApproval, 'auto'>
  result?: unknown // a JSON object
  error?: string
}

export interface FeedbackRequest {
  roundId: string
  feedback: RoundFeedback | '' // '' is neutral
}

export interface FeedbackResponse extends ResponseStatus {
  round?: Round
}

// Switches a conversation's mode (forge 15e)
export interface ModeRequest {
  conversationId: string
  mode: string // a chat.modes id
}

export interface ModeResponse extends ResponseStatus {
  conversation?: Conversation
}

// Move to… and Show in… (forge 16d)
export interface WorkspacesRequest {
  conversationId: string
  move?: string // the workspace it now belongs to
  shownIn?: string[] // every workspace it is shown in besides its own; left out keeps them
}

export interface WorkspacesResponse extends ResponseStatus {
  conversation?: Conversation
}

// Names a conversation for good (forge 15m)
export interface DeleteRequest {
  conversationId: string
  forever?: boolean // at once, with everything said in it; else it can be restored for a month
}

export interface RestoreRequest {
  conversationId: string
}

export interface RestoreResponse extends ResponseStatus {
  conversation?: Conversation
}

export interface RenameRequest {
  conversationId: string
  title: string // at most maxTitle characters
}

export const maxTitle = 120

export interface RenameResponse extends ResponseStatus {
  conversation?: Conversation
}

// Starts a conversation holding another's rounds up to one (forge 15m)
export interface BranchRequest {
  roundId: string // the last round the branch keeps
  workspace?: string // the workspace the branch belongs to; Default when omitted
}

export interface BranchResponse extends ResponseStatus {
  conversation?: Conversation
}

export interface ProviderInfo {
  id: string
  title: string
}

export interface ContextProvidersResponse extends ResponseStatus {
  providers?: ProviderInfo[]
}

// A chat mode as GET /conversation/modes gives it (forge 06i): each runs a
// mode graph for every round.
export interface ModeFocus {
  kinds?: string[] // a kind ending in * matches every kind it begins (app:*, forge 7p-6)
  subjects?: string[]
  offerOnly?: boolean // offered there, never chosen for a new conversation started there
  offerIn?: string[] // more kind patterns where it is offered, never chosen ('*' every tab; forge 18f)
}

export interface ChatMode {
  id: string
  label: string
  icon?: string
  graphRef: string
  default?: boolean
  focus?: ModeFocus // offered only while the editor the user was in matches
  description?: string
  settings?: string[] // the context settings its graph uses; empty uses them all
  missing?: boolean // its graph does not exist
  makesModes?: boolean // the mode New mode… and /mode new switch to (forge 15h)
  made?: boolean // a person made it (forge 15h)
  mine?: boolean // you made it: the menu offers to edit its graph
  shared?: boolean // shared with everyone in the tenant
}

export interface ModesResponse extends ResponseStatus {
  modes: ChatMode[]
}

export interface SendOptions {
  onStarted?: (conversation: Conversation, round: Round) => void
  onSources?: (segments: RoundSegment[]) => void // before the reply, when the round injected citable context
  onDelta?: (text: string) => void
  onTool?: (call: ToolCall) => void // each change of a tool call's status
  onDone?: (round: Round) => void // before a title, which can follow
  onTitle?: (conversation: Conversation) => void
  onFollowed?: (followed: Followed) => void // after done and any title
  onRetry?: (retry: Retry) => void // the provider was busy: the step is tried again after a wait
  onMode?: (change: ModeSwitch) => void // the pre-mode switched the round's mode, before it runs (forge 15f)
  signal?: AbortSignal
}

export const Conversations = {
  async list(request: ListRequest): Promise<ListResponse> {
    const response = await http.post<ListResponse>('/conversation/list', request)
    return response.data
  },

  async rounds(request: RoundsRequest): Promise<RoundsResponse> {
    const response = await http.post<RoundsResponse>('/conversation/rounds', request)
    return response.data
  },

  // Everything one of the caller's rounds did (forge 15l); needs
  // conversation.debug on the tenant
  async debugRound(request: DebugRoundRequest): Promise<DebugRoundResponse> {
    const response = await http.post<DebugRoundResponse>('/conversation/round/debug', request)
    return response.data
  },

  // Sets the verdict on a round: 👍/👎 reweight the segments it used for
  // later retrievals, 🚫 drops it from later rounds' history
  async feedback(request: FeedbackRequest): Promise<FeedbackResponse> {
    const response = await http.post<FeedbackResponse>('/conversation/feedback', request)
    return response.data
  },

  // Hands a waiting tool call its approval or its client result; 404 when
  // the call is no longer waiting
  async answer(request: AnswerRequest): Promise<ResponseStatus> {
    const response = await http.post<ResponseStatus>('/conversation/answer', request)
    return response.data
  },

  // Stores the mode a conversation's next rounds run in, on every tab and
  // device; 400 unknown_mode, 404 for another's conversation (forge 15e)
  async setMode(request: ModeRequest): Promise<ModeResponse> {
    const response = await http.post<ModeResponse>('/conversation/mode', request)
    return response.data
  },

  async setWorkspaces(request: WorkspacesRequest): Promise<WorkspacesResponse> {
    const response = await http.post<WorkspacesResponse>('/conversation/workspaces', request)
    return response.data
  },

  // Deletes a conversation; it can be restored for a month unless forever,
  // which is refused with 409 round_running while a reply is written
  async remove(request: DeleteRequest): Promise<ResponseStatus> {
    const response = await http.post<ResponseStatus>('/conversation/delete', request)
    return response.data
  },

  // Brings a deleted conversation back as it was
  async restore(request: RestoreRequest): Promise<RestoreResponse> {
    const response = await http.post<RestoreResponse>('/conversation/restore', request)
    return response.data
  },

  // 400 empty_title or title_too_long, 404 for another's conversation
  async rename(request: RenameRequest): Promise<RenameResponse> {
    const response = await http.post<RenameResponse>('/conversation/rename', request)
    return response.data
  },

  // 404 round_not_found, 409 round_running while its reply streams
  async branch(request: BranchRequest): Promise<BranchResponse> {
    const response = await http.post<BranchResponse>('/conversation/branch', request)
    return response.data
  },

  async modes(): Promise<ModesResponse> {
    const response = await http.get<ModesResponse>('/conversation/modes')
    return response.data
  },

  async contextProviders(): Promise<ContextProvidersResponse> {
    const response = await http.get<ContextProvidersResponse>('/conversation/context-providers')
    return response.data
  },

  // Sends a message and streams its round over the live connection (the
  // conversation.send call), resolving with the completed round once the
  // call ends (after the title, when one is generated). A failed reply
  // resolves too, with its status and error; only a refused message throws.
  // Aborting the signal stops the reply.
  async send(request: SendRequest, { onStarted, onSources, onDelta, onTool, onDone, onTitle, onFollowed, onRetry, onMode, signal }: SendOptions = {}): Promise<Round> {
    let done: Round | undefined
    await live.call(
      'conversation.send',
      request,
      (event, data) => {
        switch (event) {
          case 'started': {
            const started = data as { conversation: Conversation; round: Round }
            onStarted?.(started.conversation, started.round)
            break
          }
          case 'sources':
            onSources?.((data as { segments: RoundSegment[] }).segments)
            break
          case 'delta':
            onDelta?.((data as { text: string }).text)
            break
          case 'tool':
            onTool?.(data as ToolCall)
            break
          case 'done':
            done = (data as { round: Round }).round
            onDone?.(done)
            break
          case 'title':
            onTitle?.((data as { conversation: Conversation }).conversation)
            break
          case 'followed':
            onFollowed?.(data as Followed)
            break
          case 'retry':
            onRetry?.(data as Retry)
            break
          case 'mode':
            onMode?.(data as ModeSwitch)
            break
        }
      },
      signal,
    )
    if (!done) throw new ServiceError(0, 'the reply ended early')
    return done
  },
}
