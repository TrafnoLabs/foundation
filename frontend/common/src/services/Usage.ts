// Client for the backend Usage REST handlers (backend/features/usage/rest)

import { http, type ResponseStatus } from './http/client.ts'

export { ServiceError } from './http/client.ts'

// Wire DTOs mirroring backend/features/usage/rest/usagedto. uint64 IDs are
// strings, since a JavaScript number cannot hold every uint64.

export interface UsageRecord {
  id: string
  time: string // RFC 3339
  userId?: string // absent for background work
  feature: string // chat, embed, embed-index, embed-query, ...
  provider: string
  model: string
  level?: string
  temperature?: number
  conversationId?: string
  roundId?: string
  fileId?: string
  inputTokens: number // includes cachedTokens
  cachedTokens: number
  outputTokens: number
  thinkingTokens: number
  embedTokens: number
  quantity?: number // what was used where it is not tokens: messages, megabytes (forge 23k-3)
  estimated?: boolean // the provider reported no count, so it was estimated from the text
  costMicros: number // millionths of currency
  currency?: string // absent when the model is not in the catalog; 'credits' for what prepaid credits paid, 10 000 micros to one
  keySource?: 'own' | 'credits' | 'free' // whose AI key it was made with (forge 250b-1)
  priceMicros?: number // what credits paid
  latencyMs: number
  status: number
  captured?: boolean // Usage.capture has its text, until it expires
  classes?: string // the data classes the call held, comma separated (forge 64f-2)
  fallback?: string // the model the policy moved the call from
  runId?: string // the Cognition run and node that made the call
  nodeId?: string
  // What a chat call's input was made of, in bytes; absent before forge 15l
  systemBytes?: number
  messageBytes?: number // the messages and the tool calls they made
  resultBytes?: number // the tools' results
  toolBytes?: number // the toolCount tools' names, descriptions and schemas
  toolCount?: number
}

export interface RecordsRequest {
  from?: string // RFC 3339
  to?: string
  feature?: string
  page?: number // from 0
  pageSize?: number // 50 by default, at most 500
}

export interface RecordsResponse extends ResponseStatus {
  records?: UsageRecord[]
  total: number
}

export type SummaryBucket = 'hour' | 'day' | 'month'
export type SummaryGroup = 'feature' | 'model' | 'level' | 'conversation'

export interface SummaryRequest {
  from?: string // RFC 3339
  to?: string
  bucket?: SummaryBucket
  groupBy?: SummaryGroup
  feature?: string
  tzOffsetMinutes?: number // minutes east of UTC, so buckets are the viewer's days
  limit?: number // keep the costliest groups
}

export interface UsageTotals {
  requests: number
  inputTokens: number // includes cachedTokens
  cachedTokens: number
  outputTokens: number
  thinkingTokens: number
  embedTokens: number
  costMicros: number // millionths of USD (Usage.md question 1), without what credits paid unless you may see that
  priceMicros: number // what prepaid credits paid, 10 000 to a credit
}

export interface SummaryRow extends UsageTotals {
  bucket?: string // "2026-10-23" (day), "2026-10-23 14" (hour), "2026-10" (month)
  group?: string // the feature, model, level or conversation id
}

export interface SummaryResponse extends ResponseStatus {
  totals: UsageTotals
  rows?: SummaryRow[] // bucket order, the costliest group first
}

export interface CaptureRequest {
  recordId: string
}

export interface CapturedMessage {
  role: 'user' | 'assistant' | 'tool'
  content: string
  toolCalls?: { name: string; args?: unknown }[] // the calls an assistant message made
  results?: { name: string; result?: unknown }[] // what a tool message carries
}

// A tool a call was offered, as the model was sent it
export interface CapturedTool {
  name: string
  description: string
  parameters?: unknown
}

// The prompt and reply of one chat call, kept while Settings › System ›
// Debug capture is on; 404 capture_not_found once it has expired
export interface CaptureResponse extends ResponseStatus {
  recordId?: string
  time?: string
  system?: string
  messages?: CapturedMessage[]
  tools?: CapturedTool[] // absent before forge 15l
  reply?: string
}

export const Usage = {
  async summary(request: SummaryRequest): Promise<SummaryResponse> {
    const response = await http.post<SummaryResponse>('/usage/summary', request)
    return response.data
  },

  async records(request: RecordsRequest): Promise<RecordsResponse> {
    const response = await http.post<RecordsResponse>('/usage/records', request)
    return response.data
  },

  async capture(request: CaptureRequest): Promise<CaptureResponse> {
    const response = await http.post<CaptureResponse>('/usage/capture', request)
    return response.data
  },
}
