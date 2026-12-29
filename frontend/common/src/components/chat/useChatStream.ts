// The state of a chat surface: its conversations, oldest first, the last
// being the one new messages go to, and the reply streaming into it.

import { useCallback, useEffect, useRef, useState } from 'react'
import { useQuery } from '../../live/index.ts'
import { log } from '../../logging/index.ts'
import type { ChatClientToolContribution, ClientToolContext } from '../../editors/chat/points.ts'
import {
  Conversations,
  roundStopped,
  type ClientToolDeclaration,
  type Conversation,
  type Round,
  type RoundFeedback,
  type ToolCall,
} from '../../services/Conversation.ts'
import { mergeListed, mergeRounds, prependThreads, withoutGone } from './chatHistory.ts'
import type { ToolAnswer } from './ToolCallCard.tsx'

const chatLog = log.In('chat')

export interface ChatRound extends Round {
  note?: boolean // a local note, such as /help's, never sent
}

export interface ChatThread {
  key: string // the conversation's id, or a local key until it is stored
  conversation?: Conversation
  rounds: ChatRound[]
  contextSettings: Record<string, Record<string, unknown>> // this conversation's, by contribution id
}

export interface SendOptions {
  level?: string
  mode?: string // a chat.modes id
  workbench?: unknown
  contextSettings?: Record<string, unknown>
  // The chat.clientTool contributions the model may call, and what they run with
  clientTools?: readonly ChatClientToolContribution[]
  toolContext?: ClientToolContext
  // The pre-mode (forge 15f): the modes offered here, whether the person
  // chose this message's mode, the round an Undo runs again, and what to
  // do when the server switches the mode
  offered?: string[]
  modeChosen?: boolean
  undoes?: string
  workspace?: string // the tab's workspace (forge 16c)
  onMode?: (mode: string) => void
}

// A client tool as declared to the server: one with a card waits for the user
function declare(tool: ChatClientToolContribution): ClientToolDeclaration {
  return { name: tool.id, title: tool.title, description: tool.description, input: tool.input, effect: tool.effect, waitsForUser: !!tool.Card }
}

function upsertCall(calls: readonly ToolCall[] | undefined, call: ToolCall): ToolCall[] {
  const all = calls ?? []
  return all.some((c) => c.callId === call.callId) ? all.map((c) => (c.callId === call.callId ? call : c)) : [...all, call]
}

const waitingStatuses = ['running', 'awaiting', 'client']

let localKeys = 0

function newThread(): ChatThread {
  return { key: `new-${++localKeys}`, rounds: [], contextSettings: {} }
}

function threadOf(conversation: Conversation, rounds: Round[]): ChatThread {
  return {
    key: conversation.id,
    conversation,
    rounds,
    contextSettings: (conversation.contextSettings ?? {}) as ChatThread['contextSettings'],
  }
}

function localRound(conversationId: string, text: string, reply: string, extra: Partial<ChatRound> = {}): ChatRound {
  return {
    id: `local-${++localKeys}`, conversationId, time: new Date().toISOString(), text, reply, level: '', model: '', status: 0,
    inputTokens: 0, cachedTokens: 0, outputTokens: 0, thinkingTokens: 0, costMicros: 0, latencyMs: 0, ...extra,
  }
}

interface Loaded {
  threads: ChatThread[]
  more: boolean
  last?: string // the page's last conversation: where the next page starts
}

async function load(workspace: string | undefined, before?: string, limit = 1): Promise<Loaded> {
  const list = await Conversations.list({ before, limit, workspace })
  const conversations = [...(list.conversations ?? [])].reverse() // the latest last
  const threads = await Promise.all(
    conversations.map(async (c) => threadOf(c, (await Conversations.rounds({ conversationId: c.id })).rounds ?? [])),
  )
  return { threads, more: !!list.more, last: conversations[0]?.id }
}

// One conversation from the history (forge 15m), alone in the scroll: the
// history is the way to the others
async function loadOne(id: string): Promise<Loaded> {
  const list = await Conversations.list({ ids: [id], limit: 1 })
  const conversation = list.conversations?.[0]
  if (!conversation) throw new Error('This chat is no longer there.')
  const rounds = (await Conversations.rounds({ conversationId: id })).rounds ?? []
  return { threads: [threadOf(conversation, rounds)], more: false }
}

// Where a conversation is listed (forge 16d): Move to… and Show in…
export interface WorkspacesChange {
  move?: string
  shownIn?: string[]
}

// workspace is the tab's workspace (forge 16d): only its conversations are
// listed, and a switch loads the other's. Nothing loads until ready (the
// workspaces are known), so the first list is the right one. With only, the
// surface holds that one conversation, whatever its workspace (forge
// 099-115).
export function useChatStream(workspace?: string, ready = true, only?: string) {
  const [threads, setThreads] = useState<ChatThread[]>(() => [newThread()])
  const [more, setMore] = useState(false)
  const [loading, setLoading] = useState(true)
  const [pending, setPending] = useState(false)
  const [error, setError] = useState<string>()
  const abort = useRef<AbortController | undefined>(undefined)
  const loaded = useRef<string | undefined>(undefined) // the workspace the scroll shows, '' for none
  const generation = useRef(0) // a load for a workspace since left is dropped
  const cursor = useRef<string | undefined>(undefined) // where the page of earlier conversations starts
  const wanted = useRef<string | undefined>(undefined) // a conversation asked for before the workspaces are known

  const update = useCallback((key: string, fn: (t: ChatThread) => ChatThread) => {
    setThreads((all) => all.map((t) => (t.key === key ? fn(t) : t)))
  }, [])

  // Fills an empty scroll, or with replace puts what loads in its place
  const start = useCallback((loading: Promise<Loaded>, replace: boolean) => {
    const gen = ++generation.current
    setLoading(true)
    return loading
      .then(({ threads: latest, more, last }) => {
        if (gen !== generation.current) return
        cursor.current = last
        setMore(more)
        setThreads((all) => (latest.length > 0 && (replace || (all.length === 1 && all[0].rounds.length === 0)) ? latest : all))
      })
      .catch((err: unknown) => {
        if (gen !== generation.current) return
        chatLog.fromError(err).warn('cannot load the conversation')
        setError(err instanceof Error ? err.message : String(err))
      })
      .finally(() => {
        if (gen === generation.current) setLoading(false)
      })
  }, [])

  // Opens on the workspace's latest conversation, so it can be continued;
  // a switch starts the scroll again on the other's (forge 16d)
  useEffect(() => {
    if (!ready) return
    const key = only ? `chat:${only}` : (workspace ?? '')
    if (loaded.current === key) return
    const switched = loaded.current !== undefined
    loaded.current = key
    if (switched) {
      setThreads([newThread()])
      setMore(false)
      setError(undefined)
    }
    const id = only ?? wanted.current
    wanted.current = undefined
    void start(id ? loadOne(id) : load(workspace), !!id)
  }, [workspace, ready, only, start])

  const loadEarlier = useCallback(async () => {
    if (!more || loading || !cursor.current) return
    const gen = generation.current
    setLoading(true)
    try {
      const earlier = await load(workspace, cursor.current, 3)
      if (gen !== generation.current) return
      setMore(earlier.more)
      if (earlier.last) cursor.current = earlier.last
      // One continued since is listed again: the scroll already has it
      setThreads((all) => prependThreads(earlier.threads, all))
    } catch (err) {
      chatLog.fromError(err).warn('cannot load earlier conversations')
      setError(err instanceof Error ? err.message : String(err))
    } finally {
      if (gen === generation.current) setLoading(false)
    }
  }, [more, loading, workspace])

  const current = threads[threads.length - 1]

  const send = useCallback(
    async (text: string, options: SendOptions = {}) => {
      if (pending) return
      const key = current.key
      const placeholder = localRound(current.conversation?.id ?? '', text, '', { level: options.level ?? '' })
      let roundId = placeholder.id
      const patchRound = (fn: (r: ChatRound) => ChatRound) =>
        update(key, (t) => ({ ...t, rounds: t.rounds.map((r) => (r.id === roundId ? fn(r) : r)) }))
      // An Undo's round leaves the history, as the server marks it
      update(key, (t) => ({
        ...t,
        rounds: [...t.rounds.map((r) => (options.undoes && r.id === options.undoes ? { ...r, feedback: 'ignore' as const } : r)), placeholder],
      }))
      setPending(true)
      setError(undefined)
      const controller = new AbortController()
      abort.current = controller
      chatLog.With('level', options.level ?? 'default').info('sending a message')
      try {
        await Conversations.send(
          {
            conversationId: current.conversation?.id, text, level: options.level, mode: options.mode, workbench: options.workbench, contextSettings: options.contextSettings,
            clientTools: options.clientTools?.map(declare), offered: options.offered, modeChosen: options.modeChosen || undefined, undoes: options.undoes, workspace: options.workspace,
          },
          {
            signal: controller.signal,
            onStarted: (conversation, round) => {
              const previous = roundId
              roundId = round.id
              update(key, (t) => ({ ...t, conversation: { ...t.conversation, ...conversation }, rounds: t.rounds.map((r) => (r.id === previous ? round : r)) }))
            },
            onSources: (segments) => patchRound((r) => ({ ...r, segments })),
            onDelta: (delta) => patchRound((r) => ({ ...r, reply: r.reply + delta })),
            onTool: (call) => {
              patchRound((r) => ({ ...r, toolCalls: upsertCall(r.toolCalls, call) }))
              if (call.status !== 'client') return
              // A client tool runs here, unless its card waits for the user
              const tool = options.clientTools?.find((t) => t.id === call.name)
              if (tool?.Card) return
              const run = async () => {
                if (!tool?.run || !options.toolContext) throw new Error(`this browser has no tool ${call.name}`)
                return await tool.run(call.args, options.toolContext)
              }
              const id = roundId
              void run()
                .then((result) => Conversations.answer({ roundId: id, callId: call.callId, result }))
                .catch((err: unknown) => {
                  chatLog.fromError(err).With('tool', call.name).warn('client tool %s failed', call.name)
                  return Conversations.answer({ roundId: id, callId: call.callId, error: err instanceof Error ? err.message : String(err) })
                })
                .catch((err: unknown) => chatLog.fromError(err).With('tool', call.name).warn('cannot answer tool call %s', call.callId))
            },
            onDone: (round) => {
              patchRound((r) => ({ ...round, segments: r.segments, toolCalls: r.toolCalls, retry: r.retry }))
              setPending(false)
              if (round.status >= 300) chatLog.With('status', round.status).warn('the reply failed: %s', round.error ?? '')
            },
            onTitle: (conversation) => update(key, (t) => ({ ...t, conversation: { ...t.conversation, ...conversation } })),
            onFollowed: (followed) => patchRound((r) => ({ ...r, followed: [...(r.followed ?? []), followed] })),
            onRetry: (retry) => patchRound((r) => ({ ...r, retry })),
            onMode: (change) => {
              patchRound((r) => ({ ...r, mode: change.to }))
              update(key, (t) => ({ ...t, conversation: t.conversation ? { ...t.conversation, mode: change.to } : t.conversation }))
              options.onMode?.(change.to)
            },
          },
        )
      } catch (err) {
        if (controller.signal.aborted) {
          // The server keeps the reply as far as it got, and denies the calls still waiting
          patchRound((r) => ({
            ...r, status: roundStopped, finishReason: 'stopped',
            toolCalls: r.toolCalls?.map((c) => (waitingStatuses.includes(c.status) ? { ...c, status: 'denied', error: 'Stopped' } : c)),
          }))
        } else {
          chatLog.fromError(err).warn('cannot send the message')
          const message = err instanceof Error ? err.message : String(err)
          patchRound((r) => ({ ...r, status: (err as { status?: number }).status || 500, error: message }))
        }
      } finally {
        setPending(false)
        if (abort.current === controller) abort.current = undefined
      }
    },
    [current, pending, update],
  )

  const stop = useCallback(() => abort.current?.abort(), [])

  // Ends the current conversation; the next message starts a new one
  const newConversation = useCallback(() => {
    setThreads((all) => (all[all.length - 1].rounds.some((r) => !r.note) ? [...all, newThread()] : all))
  }, [])

  // A note in the transcript, shown but never sent
  const say = useCallback(
    (markdown: string) => {
      update(current.key, (t) => ({ ...t, rounds: [...t.rounds, localRound('', '', markdown, { note: true, status: 200 })] }))
    },
    [current.key, update],
  )

  // The verdict on a round, shown at once and undone if the server refuses it
  const setFeedback = useCallback(
    async (round: ChatRound, feedback: RoundFeedback | undefined) => {
      const key = threads.find((t) => t.rounds.some((r) => r.id === round.id))?.key
      if (!key) return
      const patch = (value: RoundFeedback | undefined) =>
        update(key, (t) => ({ ...t, rounds: t.rounds.map((r) => (r.id === round.id ? { ...r, feedback: value } : r)) }))
      const previous = round.feedback
      patch(feedback)
      try {
        await Conversations.feedback({ roundId: round.id, feedback: feedback ?? '' })
      } catch (err) {
        chatLog.fromError(err).With('roundId', round.id).warn('cannot store the feedback')
        setError(err instanceof Error ? err.message : String(err))
        patch(previous)
      }
    },
    [threads, update],
  )

  // Answers a tool call the round waits on: the user's approval, or a card's result
  const answerTool = useCallback(async (round: ChatRound, callId: string, answer: ToolAnswer) => {
    try {
      await Conversations.answer({ roundId: round.id, callId, ...answer })
    } catch (err) {
      chatLog.fromError(err).With('roundId', round.id).warn('cannot answer tool call %s', callId)
      setError(err instanceof Error ? err.message : String(err))
    }
  }, [])

  const setContextSetting = useCallback(
    (id: string, value: Record<string, unknown>) => {
      update(current.key, (t) => ({ ...t, contextSettings: { ...t.contextSettings, [id]: value } }))
    },
    [current.key, update],
  )

  // Switches the current conversation's mode (forge 15e): at once here,
  // and stored on the server once the conversation exists, so a reload or
  // another device opens it in that mode. A new conversation takes it with
  // its first message.
  const setMode = useCallback(
    async (mode: string) => {
      const key = current.key
      const id = current.conversation?.id
      update(key, (t) => ({ ...t, conversation: t.conversation ? { ...t.conversation, mode } : t.conversation }))
      if (!id) return
      try {
        const res = await Conversations.setMode({ conversationId: id, mode })
        if (res.conversation) update(key, (t) => ({ ...t, conversation: { ...t.conversation, ...res.conversation! } }))
      } catch (err) {
        chatLog.fromError(err).With('mode', mode).warn('cannot switch the mode')
        setError(err instanceof Error ? err.message : String(err))
      }
    },
    [current, update],
  )

  // Moves a conversation to another workspace or sets those it is shown
  // in (forge 16d); it stays in this scroll until the next load
  const setWorkspaces = useCallback(
    async (thread: ChatThread, change: WorkspacesChange) => {
      const id = thread.conversation?.id
      if (!id) return
      try {
        const res = await Conversations.setWorkspaces({ conversationId: id, ...change })
        if (res.conversation) {
          const c = res.conversation
          update(thread.key, (t) => ({ ...t, conversation: { ...t.conversation, ...c, shownIn: c.shownIn ?? [] } }))
        }
      } catch (err) {
        chatLog.fromError(err).With('conversationId', id).warn('cannot change where the conversation is listed')
        setError(err instanceof Error ? err.message : String(err))
      }
    },
    [update],
  )

  // Opens a conversation from the history (forge 15m), so it can be
  // continued
  const open = useCallback(
    (id: string) => {
      if (current.conversation?.id === id) return
      if (pending) {
        setError('Wait for the reply, or stop it, before opening another chat.')
        return
      }
      setError(undefined)
      if (!ready) wanted.current = id
      else void start(loadOne(id), true)
    },
    [current.conversation?.id, pending, ready, start],
  )

  // Names a conversation; false when the server refuses it
  const rename = useCallback(
    async (id: string, title: string) => {
      setError(undefined)
      try {
        const res = await Conversations.rename({ conversationId: id, title })
        setThreads((all) => all.map((t) => (t.conversation?.id === id ? { ...t, conversation: { ...t.conversation, title: res.conversation?.title ?? title } } : t)))
        return true
      } catch (err) {
        chatLog.fromError(err).With('conversationId', id).warn('cannot rename the conversation')
        setError(err instanceof Error ? err.message : String(err))
        return false
      }
    },
    [],
  )

  // Starts a conversation from a round and goes on in it, here unless
  // onBranched takes it elsewhere
  const branch = useCallback(
    async (roundId: string, onBranched?: (c: Conversation) => void) => {
      if (pending) return
      setError(undefined)
      try {
        const res = await Conversations.branch({ roundId, workspace })
        if (!res.conversation) return
        if (onBranched) onBranched(res.conversation)
        else await start(loadOne(res.conversation.id), true)
      } catch (err) {
        chatLog.fromError(err).With('roundId', roundId).warn('cannot branch the conversation')
        setError(err instanceof Error ? err.message : String(err))
      }
    },
    [pending, workspace, start],
  )

  // A conversation renamed, moved, deleted or gone on in elsewhere (the
  // history, another tab or window) shows it here
  const changes = useQuery<Record<string, string>>('conversation.changes').data
  const shownIds = useRef<string[]>([])
  const latestId = useRef<string | undefined>(undefined)
  const threadsNow = useRef(threads)
  const pendingNow = useRef(pending)
  useEffect(() => {
    threadsNow.current = threads
    pendingNow.current = pending
    shownIds.current = threads.flatMap((t) => (t.conversation ? [t.conversation.id] : [])).slice(-50)
    latestId.current = threads.at(-1)?.conversation?.id
  }, [threads, pending])
  useEffect(() => {
    const ids = [...new Set([...shownIds.current, ...(only ? [only] : [])])].filter((id) => changes?.[id])
    if (ids.length === 0) return
    let stale = false
    Conversations.list({ ids, limit: 50 })
      .then(async (list) => {
        // The rounds of those with more than is shown, but for the one a
        // reply is streaming into here
        const news = (list.conversations ?? []).filter((c) => {
          const t = threadsNow.current.find((x) => x.conversation?.id === c.id)
          if (!t || (pendingNow.current && t === threadsNow.current.at(-1))) return false
          return t.conversation?.lastRoundAt !== c.lastRoundAt || t.rounds.some((r) => r.status === 0)
        })
        const rounds = new Map(await Promise.all(news.map(async (c) => [c.id, (await Conversations.rounds({ conversationId: c.id })).rounds ?? []] as const)))
        if (stale) return
        const listed = list.conversations ?? []
        // One deleted here or elsewhere leaves the scroll, its reply stopped (forge 15n)
        const last = latestId.current
        if (last && ids.includes(last) && !listed.some((c) => c.id === last)) abort.current?.abort()
        setThreads((all) =>
          mergeListed(withoutGone(all, ids, listed, newThread), listed).map((t) => {
            const stored = t.conversation && rounds.get(t.conversation.id)
            return stored ? { ...t, rounds: mergeRounds<ChatRound>(t.rounds, stored) } : t
          }),
        )
        // The surface's one conversation was deleted and is back
        if (only && listed.some((c) => c.id === only) && !shownIds.current.includes(only)) void start(loadOne(only), true)
      })
      .catch((err: unknown) => chatLog.fromError(err).warn('cannot read the changed conversations'))
    return () => {
      stale = true
    }
  }, [changes, only, start])

  return { open, rename, branch, threads, current, more, loading, pending, error, send, stop, newConversation, say, loadEarlier, setContextSetting, setFeedback, answerTool, setMode, setWorkspaces }
}
