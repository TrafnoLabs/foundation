import { useRef } from 'react'
import { Alert, Box, Button, Chip, CircularProgress, Divider, IconButton, Paper, Stack, Tooltip, Typography } from '@mui/material'
import BugReportOutlinedIcon from '@mui/icons-material/BugReportOutlined'
import CallSplitIcon from '@mui/icons-material/CallSplit'
import ContentCopyIcon from '@mui/icons-material/ContentCopy'
import { roundStopped, type ChatMode, type RoundFeedback, type RoundSegment } from '../../services/Conversation.ts'
import { claimFor } from '../markdown/claim.ts'
import MarkdownText from '../markdown/MarkdownText.tsx'
import FeedbackButtons from './FeedbackButtons.tsx'
import { formatCost, formatTokens, type ChatLevel } from './levels.ts'
import { modeTitle } from './modeMatch.ts'
import RoundSources from './RoundSources.tsx'
import SearchSuggestions from './SearchSuggestions.tsx'
import RoundUndo, { changedSomething } from './RoundUndo.tsx'
import ToolCallCard, { type ToolAnswer } from './ToolCallCard.tsx'
import type { ChatRound } from './useChatStream.ts'
import type { ChatClientToolContribution } from '../../editors/chat/points.ts'
import { ActivityLines } from '../../activity/ActivityLines.tsx'
import { TimeStamp } from '../../time/TimeStamp.tsx'
import { PeopleName } from '../../people/PeopleName.tsx'
import { useSession } from '../../session/session.ts'
import { TextActionButtons } from '../../workbench/TextActionButtons.tsx'
import { pickedIn } from '../../workbench/pickedIn.ts'

// When the reply finished (forge 26l-1): the round's time and its latency
function answeredAt(round: ChatRound): string | undefined {
  const t = Date.parse(round.time)
  if (Number.isNaN(t)) return undefined
  return new Date(t + (round.latencyMs ?? 0)).toISOString()
}

// The footer shown on hover: level, model, tokens, cost and latency
function footer(round: ChatRound, levels: readonly ChatLevel[]): string {
  const level = levels.find((l) => l.id === round.level)
  const parts = [level ? `${level.icon ?? ''} ${level.label}`.trim() : round.level, round.model]
  if (round.status === 200 || round.inputTokens > 0) {
    let tokens = `${formatTokens(round.inputTokens)} in`
    if (round.cachedTokens) tokens += ` (${formatTokens(round.cachedTokens)} cached)`
    tokens += ` · ${formatTokens(round.outputTokens)} out`
    if (round.thinkingTokens) tokens += ` · ${formatTokens(round.thinkingTokens)} thinking`
    parts.push(tokens)
    if (round.currency) parts.push(formatCost(round.costMicros, round.currency))
  }
  if (round.latencyMs) parts.push(`${(round.latencyMs / 1000).toFixed(1)} s`)
  // What the pre-mode decided (forge 15f), for whoever wonders why a round ran where it did
  const pre = round.preMode
  if (pre) parts.push(`mode check: ${pre.outcome}${pre.decision ? ` (${pre.decision} ${pre.mode} ${pre.confidence.toFixed(2)})` : ''}, ${pre.ms} ms`)
  return parts.filter(Boolean).join(' · ')
}

export interface RoundActions {
  onOpenSegment?: (segment: RoundSegment, claim?: string) => void // claim: what the citation pressed was given for
  onFeedback?: (round: ChatRound, feedback: RoundFeedback | undefined) => void
  onAnswerTool?: (round: ChatRound, callId: string, answer: ToolAnswer) => Promise<void>
  clientTools?: readonly ChatClientToolContribution[] // for their titles and cards
  onOpenLink?: (href: string) => boolean // a click on a reply's link; true when followed (workbench: links)
  onDebug?: (round: ChatRound) => void // opens what the round did; given only to who may (forge 15l)
  onUndoSwitch?: (round: ChatRound) => void // runs a round the pre-mode switched again in the mode it left (forge 15f)
  onBranch?: (round: ChatRound) => void // starts a chat holding everything up to this round (forge 15m)
}


// One round: the user's message, the reply as it streams with its
// citations, its sources and Context inspector, feedback, and its footer
// modes name its mode badge; switched shows "Switched to …" above it, its
// mode differing from the round before (forge 15e)
function RoundView({
  round,
  levels,
  modes,
  switched,
  onOpenSegment,
  onFeedback,
  onAnswerTool,
  onUndoSwitch,
  onBranch,
  clientTools,
  onOpenLink,
  onDebug,
}: { round: ChatRound; levels: readonly ChatLevel[]; modes?: readonly ChatMode[]; switched?: boolean } & RoundActions) {
  // the person's own name opens their card (forge 26l-3d)
  const me = useSession().account?.user
  const replyBox = useRef<HTMLDivElement>(null)
  if (round.note) {
    return (
      <Box sx={{ px: 2, py: 1, color: 'text.secondary', borderLeft: 3, borderColor: 'divider', mx: 2, my: 1 }}>
        <MarkdownText text={round.reply} />
      </Box>
    )
  }
  const streaming = round.status === 0
  const failed = round.status >= 300 && round.status !== roundStopped
  const failure = round.error || `The reply failed (${round.status}).`
  const segments = round.segments ?? []
  const citations = segments.length > 0 ? { titles: segments.map((s) => s.title), onCite: (n: number, claim?: string) => onOpenSegment?.(segments[n - 1], claimFor(round.text, claim)) } : undefined
  const ignored = round.feedback === 'ignore'
  const roundMode = modes?.find((m) => m.id === round.mode)
  const modeName = roundMode ? modeTitle(roundMode) : round.mode
  // The pre-mode switched this round (forge 15f): Undo runs it again where it was
  const preSwitched = round.preMode?.outcome === 'switched' || round.preMode?.outcome === 'asked-switched'
  const judgeable = !streaming && !failed && !!round.reply && !round.id.startsWith('local-')
  return (
    <Stack
      sx={{ px: 2, py: 1, opacity: ignored ? 0.5 : 1, '&:hover .round-footer, &:hover .round-feedback': { opacity: 1 }, '@media (hover: none)': { '& .round-feedback': { opacity: 1 } } }}
      spacing={1}
      title={ignored ? 'Ignored: this exchange is left out of the rest of the conversation' : undefined}
    >
      {switched && modeName && (
        <Divider aria-label="Mode switch" sx={{ typography: 'caption', color: 'text.secondary' }}>
          <Tooltip title={preSwitched && round.preMode?.reason ? round.preMode.reason : ''}>
            <span>Switched to {modeName}</span>
          </Tooltip>
          {preSwitched && onUndoSwitch && !streaming && !ignored && (
            <Button size="small" onClick={() => onUndoSwitch(round)} sx={{ ml: 1, py: 0, minWidth: 0, typography: 'caption' }} aria-label={`Undo the switch to ${modeName}`}>
              Undo
            </Button>
          )}
        </Divider>
      )}
      {round.activity && round.activity.length > 0 && <ActivityLines gestures={round.activity} label="What you did, sent with this message" />}
      <Paper
        elevation={0}
        sx={{ alignSelf: 'flex-end', maxWidth: '80%', px: 1.5, py: 1, bgcolor: 'action.selected', whiteSpace: 'pre-wrap', wordBreak: 'break-word' }}
      >
        <Typography variant="body2">{round.text}</Typography>
      </Paper>
      {!round.id.startsWith('local-') && (
        <Stack direction="row" spacing={0.75} sx={{ alignSelf: 'flex-end', alignItems: 'center', mt: '2px !important' }} aria-label="Sent">
          {me && <PeopleName user={me.id} name={me.displayName || me.username} variant="caption" color="text.secondary" />}
          <TimeStamp value={round.time} />
        </Stack>
      )}
      {round.mode && (
        <Chip size="small" variant="outlined" color="primary" label={modeName} sx={{ alignSelf: 'flex-start' }} aria-label="Mode" />
      )}
      {round.toolCalls && round.toolCalls.length > 0 && (
        <Stack spacing={0.5} aria-label="Tool calls">
          {round.toolCalls.map((call) => (
            <ToolCallCard
              key={call.callId}
              call={call}
              clientTool={clientTools?.find((t) => t.id === call.name)}
              onAnswer={streaming && onAnswerTool ? (answer) => onAnswerTool(round, call.callId, answer) : undefined}
            />
          ))}
        </Stack>
      )}
      {round.reply && (
        <Box ref={replyBox}>
          <MarkdownText text={round.reply} citations={citations} onLink={onOpenLink} />
        </Box>
      )}
      {segments.some((s) => s.sourceId === 'chronicle' && s.pinned) && (
        <Stack direction="row" sx={{ flexWrap: 'wrap', gap: 0.5, alignItems: 'center' }} aria-label="Chronicle entries used">
          <Typography variant="caption" color="text.secondary">
            Chronicles:
          </Typography>
          {segments
            .filter((s) => s.sourceId === 'chronicle' && s.pinned)
            .map((s) => (
              <Tooltip key={s.number} title={`[${s.number}] ${s.reason ?? ''}`}>
                <Chip size="small" variant="outlined" label={s.title} onClick={onOpenSegment ? () => onOpenSegment(s) : undefined} />
              </Tooltip>
            ))}
        </Stack>
      )}
      {round.suggestions && <SearchSuggestions html={round.suggestions} />}
      {segments.length > 0 && <RoundSources segments={segments} onOpen={onOpenSegment} />}
      {round.followed?.map((f, i) => (
        <Box key={i} sx={{ typography: 'caption', color: 'text.secondary', '& p': { m: 0 } }}>
          <MarkdownText text={f.summary} />
        </Box>
      ))}
      {streaming && round.retry && (
        <Typography variant="caption" color="text.secondary" aria-label="Retrying">
          The model is busy ({round.retry.status}); trying again in {Math.round(round.retry.waitMs / 1000)} s (try {round.retry.try})…
        </Typography>
      )}
      {streaming && !round.reply && !round.toolCalls?.some((c) => c.status === 'awaiting' || c.status === 'client') && (
        <CircularProgress size={16} sx={{ ml: 0.5 }} aria-label="Waiting for the reply" />
      )}
      {round.status === roundStopped && (
        <Typography variant="caption" color="text.secondary">
          Stopped
        </Typography>
      )}
      {round.finishReason === 'length' && (
        <Typography variant="caption" color="warning.main">
          The reply reached the level's output limit.
        </Typography>
      )}
      {failed && (
        <Alert
          severity="error"
          action={
            <Tooltip title="Copy the error">
              <IconButton size="small" color="inherit" aria-label="Copy the error" onClick={() => void navigator.clipboard?.writeText(failure)}>
                <ContentCopyIcon sx={{ fontSize: 16 }} />
              </IconButton>
            </Tooltip>
          }
        >
          {failure}
        </Alert>
      )}
      {streaming && (
        <Typography variant="caption" color="text.secondary" aria-label="Answering">
          now
        </Typography>
      )}
      {!streaming && (
        <Stack direction="row" spacing={1} sx={{ alignItems: 'center' }}>
          {(round.reply || ((onBranch || onDebug) && !round.id.startsWith('local-'))) && (
            <Stack
              direction="row"
              className="round-feedback"
              sx={{ alignItems: 'center', opacity: round.feedback === 'down' || ignored ? 1 : 0, transition: 'opacity 120ms', '&:focus-within': { opacity: 1 } }}
            >
              {round.reply && (
                <Tooltip title="Copy the reply">
                  <IconButton size="small" aria-label="Copy the reply" onClick={() => void navigator.clipboard?.writeText(round.reply)} sx={{ opacity: 0.6 }}>
                    <ContentCopyIcon sx={{ fontSize: 16 }} />
                  </IconButton>
                </Tooltip>
              )}
              {round.reply && !round.grounded && <TextActionButtons quiet pick={() => ({ text: pickedIn(replyBox.current) || round.reply })} />}
              {onBranch && !round.id.startsWith('local-') && (
                <Tooltip title="Branch from here: a new chat with everything up to this reply">
                  <IconButton size="small" aria-label="Branch from here" onClick={() => onBranch(round)} sx={{ opacity: 0.6 }}>
                    <CallSplitIcon sx={{ fontSize: 16 }} />
                  </IconButton>
                </Tooltip>
              )}
              {onDebug && !round.id.startsWith('local-') && (
                <Tooltip title="Debug this round: every model call, its prompt and tools">
                  <IconButton size="small" aria-label="Debug this round" onClick={() => onDebug(round)} sx={{ opacity: 0.6 }}>
                    <BugReportOutlinedIcon sx={{ fontSize: 16 }} />
                  </IconButton>
                </Tooltip>
              )}
              {judgeable && onFeedback && <FeedbackButtons round={round} onChange={(f) => onFeedback(round, f)} />}
            </Stack>
          )}
          {changedSomething(round) && <RoundUndo round={round} />}
          {round.reply && <TimeStamp value={answeredAt(round)} more={round.latencyMs ? `Answered in ${(round.latencyMs / 1000).toFixed(1)} s` : undefined} />}
          <Typography className="round-footer" variant="caption" color="text.secondary" sx={{ opacity: 0, transition: 'opacity 120ms' }}>
            {footer(round, levels)}
          </Typography>
        </Stack>
      )}
    </Stack>
  )
}

export default RoundView
