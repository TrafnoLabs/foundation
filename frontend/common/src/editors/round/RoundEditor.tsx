// What one chat round did (forge 15l, documentation/ChatCompletion.md):
// what filled its input, every model call with its whole prompt, tools and
// reply, and the steps of the graphs that ran

import { useCallback, useEffect, useMemo, useState, type ReactNode } from 'react'
import { Accordion, AccordionDetails, AccordionSummary, Alert, Box, Button, Chip, CircularProgress, IconButton, Stack, Tab, Table, TableBody, TableCell, TableHead, TableRow, Tabs, Tooltip, Typography, useTheme } from '@mui/material'
import ContentCopyIcon from '@mui/icons-material/ContentCopy'
import ExpandMoreIcon from '@mui/icons-material/ExpandMore'
import RefreshIcon from '@mui/icons-material/Refresh'
import { seriesColors } from '../../components/charts/palette.ts'
import { formatCost, formatTokens } from '../../components/chat/levels.ts'
import { log } from '../../logging/index.ts'
import type { Step } from '../../services/Cognition.ts'
import { Conversations, type DebugRoundResponse, type DebugRun, type ModelCall } from '../../services/Conversation.ts'
import { openWorkbenchLink } from '../../workbench/links.ts'
import type { EditorProps } from '../../workbench/points.ts'
import type { RoundObject } from './RoundObject.ts'
import { messageText, partsOf, promptCalls, promptOf, saySize, toolSize, totalParts, type Part, type Prompt } from './view.ts'

const mono = 'ui-monospace, SFMono-Regular, Menlo, Consolas, monospace'

function Text({ children, label }: { children: string; label: string }) {
  return (
    <Box sx={{ position: 'relative' }}>
      <Tooltip title="Copy">
        <IconButton size="small" aria-label={`Copy ${label}`} onClick={() => void navigator.clipboard?.writeText(children)} sx={{ position: 'absolute', top: 4, right: 4, bgcolor: 'background.paper' }}>
          <ContentCopyIcon sx={{ fontSize: 14 }} />
        </IconButton>
      </Tooltip>
      <Box component="pre" aria-label={label} tabIndex={0} sx={{ m: 0, p: 1, pr: 5, bgcolor: 'action.hover', fontFamily: mono, fontSize: 12, whiteSpace: 'pre-wrap', overflowWrap: 'anywhere', maxHeight: 480, overflow: 'auto' }}>
        {children}
      </Box>
    </Box>
  )
}

function Figure({ label, value, note }: { label: string; value: string; note?: string }) {
  return (
    <Box>
      <Typography variant="caption" color="text.secondary">{label}</Typography>
      <Typography sx={{ fontSize: 20, lineHeight: 1.3 }}>{value}</Typography>
      {note && <Typography variant="caption" color="text.secondary">{note}</Typography>}
    </Box>
  )
}

function useColors(): Record<Part['id'], string> {
  const theme = useTheme()
  const [messages, tools, results, system] = seriesColors(theme.palette.mode, theme.look?.tokens.chart)
  return { messages, tools, results, system }
}

function Bar({ parts, height }: { parts: readonly Part[]; height: number }) {
  const colors = useColors()
  const total = parts.reduce((n, p) => n + p.bytes, 0)
  return (
    <Stack direction="row" aria-hidden sx={{ height, gap: '2px', minWidth: 60 }}>
      {parts.filter((p) => p.bytes > 0).map((p) => (
        <Tooltip key={p.id} title={`${p.label}: about ${formatTokens(p.tokens)} tokens, ${saySize(p.bytes)}`}>
          <Box sx={{ width: `${(p.bytes / total) * 100}%`, minWidth: 2, bgcolor: colors[p.id], borderRadius: '2px' }} />
        </Tooltip>
      ))}
    </Stack>
  )
}

// What filled the round's input, the largest part first in words
function Filled({ parts }: { parts: readonly Part[] }) {
  const colors = useColors()
  const total = parts.reduce((n, p) => n + p.bytes, 0)
  return (
    <Stack spacing={1} aria-label="What filled the input">
      <Typography variant="subtitle2">What filled the input</Typography>
      <Bar parts={parts} height={16} />
      <Stack direction="row" sx={{ flexWrap: 'wrap', columnGap: 3, rowGap: 0.5 }}>
        {parts.map((p) => (
          <Stack key={p.id} direction="row" spacing={0.75} sx={{ alignItems: 'center' }}>
            <Box aria-hidden sx={{ width: 10, height: 10, borderRadius: '2px', bgcolor: colors[p.id] }} />
            <Typography variant="body2">
              {p.label}: {Math.round((p.bytes / total) * 100)}% <Box component="span" sx={{ color: 'text.secondary' }}>(about {formatTokens(p.tokens)} tokens, {saySize(p.bytes)})</Box>
            </Typography>
          </Stack>
        ))}
      </Stack>
    </Stack>
  )
}

function Tools({ prompt, sent }: { prompt: Prompt; sent?: number }) {
  const [open, setOpen] = useState<string>()
  const tools = useMemo(() => prompt.tools.map((t) => ({ t, size: toolSize(t) })).sort((a, b) => b.size - a.size), [prompt.tools])
  return (
    <Stack spacing={1}>
      {prompt.waiting > 0 && (
        <Typography variant="body2" color="text.secondary">
          {prompt.waiting} more tools were not sent: the model finds them with tools.find when it needs one.
        </Typography>
      )}
      {prompt.from === 'trace' && sent !== undefined && sent > tools.length && (
        <Typography variant="body2" color="text.secondary">
          {sent} were sent: these, and {sent - tools.length} for finding tools or found with it. Debug capture lists them all.
        </Typography>
      )}
      {tools.length === 0 && <Typography variant="body2" color="text.secondary">This call was offered no tools.</Typography>}
      <Box component="ul" sx={{ m: 0, p: 0, listStyle: 'none' }}>
        {tools.map(({ t, size }) => (
          <Box component="li" key={t.name} sx={{ borderBottom: 1, borderColor: 'divider' }}>
            <Box
              component="button"
              type="button"
              aria-expanded={open === t.name}
              onClick={() => setOpen(open === t.name ? undefined : t.name)}
              sx={{ display: 'flex', gap: 2, width: '100%', py: 0.75, px: 1, border: 0, bgcolor: 'transparent', color: 'inherit', font: 'inherit', fontSize: 13, textAlign: 'left', cursor: 'pointer', '&:hover': { bgcolor: 'action.hover' } }}
            >
              <Box component="span" sx={{ fontFamily: mono, flexShrink: 0 }}>{t.name}</Box>
              <Box component="span" sx={{ flex: 1, minWidth: 0, color: 'text.secondary', overflow: 'hidden', textOverflow: 'ellipsis', whiteSpace: 'nowrap' }}>{t.description}</Box>
              <Box component="span" sx={{ flexShrink: 0, fontVariantNumeric: 'tabular-nums' }}>{saySize(size)}</Box>
            </Box>
            {open === t.name && <Text label={t.name}>{`${t.description}\n\n${JSON.stringify(t.parameters ?? {}, null, 2)}`}</Text>}
          </Box>
        ))}
      </Box>
    </Stack>
  )
}

function CallView({ call, debug }: { call: ModelCall; debug: DebugRoundResponse }) {
  const [tab, setTab] = useState<'system' | 'messages' | 'tools' | 'reply'>('system')
  const prompt = useMemo(() => promptOf(call, debug), [call, debug])
  if (!prompt) {
    return (
      <Alert severity="info">
        This call's text was not kept. Turn on Settings › System › Debug capture and send the message again to see it.
      </Alert>
    )
  }
  return (
    <Stack spacing={1}>
      {prompt.from === 'trace' && (
        <Typography variant="body2" color="text.secondary">
          Put together from what the mode's steps kept{prompt.cut ? ', where long text is cut short' : ''}. For the exact text of each call, turn on Settings › System › Debug capture and send the message again.
        </Typography>
      )}
      <Tabs value={tab} onChange={(_, t: typeof tab) => setTab(t)} variant="scrollable" sx={{ minHeight: 36, '& .MuiTab-root': { minHeight: 36, py: 0.5 } }}>
        <Tab value="system" label="Instructions" />
        <Tab value="messages" label={`Messages (${prompt.messages.length})`} />
        <Tab value="tools" label={`Tools (${call.toolCount ?? prompt.tools.length})`} />
        <Tab value="reply" label="Reply" />
      </Tabs>
      {tab === 'system' && (prompt.system ? <Text label="the instructions">{prompt.system}</Text> : <Typography variant="body2" color="text.secondary">No instructions.</Typography>)}
      {tab === 'messages' &&
        prompt.messages.map((m, i) => (
          <Box key={i}>
            <Typography variant="overline">{m.role}</Typography>
            <Text label={`message ${i + 1}`}>{messageText(m)}</Text>
          </Box>
        ))}
      {tab === 'tools' && <Tools prompt={prompt} sent={call.toolCount} />}
      {tab === 'reply' && (prompt.reply ? <Text label="the reply">{prompt.reply}</Text> : <Typography variant="body2" color="text.secondary">No text: the call asked for tools, or it failed.</Typography>)}
    </Stack>
  )
}

function StepRow({ step }: { step: Step }) {
  const [open, setOpen] = useState(false)
  return (
    <>
      <TableRow hover onClick={() => setOpen(!open)} sx={{ cursor: 'pointer' }}>
        <TableCell align="right">{step.seq}</TableCell>
        <TableCell>
          <Box component="button" type="button" aria-expanded={open} sx={{ border: 0, p: 0, bgcolor: 'transparent', color: 'inherit', font: 'inherit', cursor: 'pointer' }}>{step.nodeId}</Box>
        </TableCell>
        <TableCell sx={{ color: 'text.secondary' }}>{step.nodeType}</TableCell>
        <TableCell align="right">{step.durationMs}</TableCell>
        <TableCell sx={{ color: 'error.main', whiteSpace: 'normal !important' }}>{step.error}</TableCell>
      </TableRow>
      {open && (
        <TableRow>
          <TableCell colSpan={5} sx={{ whiteSpace: 'normal !important' }}>
            <Typography variant="overline">In</Typography>
            <Text label={`what went into ${step.nodeId}`}>{JSON.stringify(step.inputs ?? {}, null, 2)}</Text>
            <Typography variant="overline">Out</Typography>
            <Text label={`what came out of ${step.nodeId}`}>{JSON.stringify(step.outputs ?? {}, null, 2)}</Text>
          </TableCell>
        </TableRow>
      )}
    </>
  )
}

function RunView({ run, onOpenGraph }: { run: DebugRun; onOpenGraph: () => void }) {
  return (
    <Accordion disableGutters elevation={0} slotProps={{ transition: { unmountOnExit: true } }} sx={{ border: 1, borderColor: 'divider', '&::before': { display: 'none' } }}>
      <AccordionSummary expandIcon={<ExpandMoreIcon />}>
        <Stack direction="row" spacing={1.5} sx={{ alignItems: 'center', flexWrap: 'wrap' }}>
          <Typography variant="body2">{run.graphId}</Typography>
          <Typography variant="body2" color="text.secondary">{run.trace?.length ?? 0} steps, {run.durationMs} ms</Typography>
          {run.error && <Typography variant="body2" color="error">{run.error}</Typography>}
        </Stack>
      </AccordionSummary>
      <AccordionDetails sx={{ overflowX: 'auto' }}>
        <Button size="small" onClick={onOpenGraph}>Open the graph</Button>
        <Dense>
          <TableHead>
            <TableRow>
              <TableCell align="right">#</TableCell>
              <TableCell>Step</TableCell>
              <TableCell>Kind</TableCell>
              <TableCell align="right">ms</TableCell>
              <TableCell sx={{ width: '50%' }} />
            </TableRow>
          </TableHead>
          <TableBody>{run.trace?.map((s) => <StepRow key={s.seq} step={s} />)}</TableBody>
        </Dense>
      </AccordionDetails>
    </Accordion>
  )
}

const Dense = ({ children }: { children: ReactNode }) => (
  <Table size="small" sx={{ '& td, & th': { fontSize: 12.5, whiteSpace: 'nowrap', px: 1, fontVariantNumeric: 'tabular-nums' } }}>{children}</Table>
)

function RoundEditor({ object, registry }: EditorProps<RoundObject>) {
  const [debug, setDebug] = useState<DebugRoundResponse>()
  const [error, setError] = useState<string>()
  const [picked, setPicked] = useState<string>()

  const load = useCallback(() => {
    Conversations.debugRound({ roundId: object.id })
      .then((resp) => {
        setError(undefined)
        setDebug(resp)
      })
      .catch((err: unknown) => {
        log.In('chat').fromError(err).With('roundId', object.id).warn('cannot read what the round did')
        setError(err instanceof Error ? err.message : String(err))
      })
  }, [object.id])
  useEffect(load, [load])

  const round = debug?.round
  const calls = useMemo(() => promptCalls(debug?.calls ?? []), [debug])
  const parts = useMemo(() => totalParts(calls), [calls])
  // The call that sent the most is the one to look into first
  const call = calls.find((c) => c.id === picked) ?? calls.reduce<ModelCall | undefined>((most, c) => (!most || c.inputTokens > most.inputTokens ? c : most), undefined)

  if (error) return <Alert severity="warning" sx={{ m: 2 }} action={<Button color="inherit" size="small" onClick={load}>Try again</Button>}>{error}</Alert>
  if (!debug || !round) return <CircularProgress size={24} sx={{ m: 2 }} aria-label="Loading" />

  const sum = (of: (c: ModelCall) => number) => calls.reduce((n, c) => n + of(c), 0)
  const cached = sum((c) => c.cachedTokens)
  const others = (debug.calls?.length ?? 0) - calls.length
  return (
    <Box sx={{ height: '100%', overflow: 'auto' }}>
      <Stack spacing={2.5} sx={{ p: 2, maxWidth: 1200 }}>
        <Stack direction="row" spacing={1} sx={{ alignItems: 'flex-start' }}>
          <Box sx={{ flex: 1, minWidth: 0 }}>
            <Typography variant="h6" component="h1" sx={{ overflow: 'hidden', display: '-webkit-box', WebkitLineClamp: 2, WebkitBoxOrient: 'vertical', overflowWrap: 'anywhere' }}>{round.text}</Typography>
            <Typography variant="body2" color="text.secondary">
              {new Date(round.time).toLocaleString()}{round.mode ? `, mode ${round.mode === 'personal' ? 'default' : round.mode}` : ''}
            </Typography>
          </Box>
          <Tooltip title="Reload: a call shows a second or two after it ends">
            <IconButton size="small" onClick={load} aria-label="Reload">
              <RefreshIcon fontSize="small" />
            </IconButton>
          </Tooltip>
        </Stack>
        <Stack direction="row" sx={{ flexWrap: 'wrap', columnGap: 5, rowGap: 1.5 }}>
          <Figure label="Input tokens" value={formatTokens(sum((c) => c.inputTokens))} note={cached ? `${formatTokens(cached)} of them cached` : undefined} />
          <Figure label="Output tokens" value={formatTokens(sum((c) => c.outputTokens + c.thinkingTokens))} />
          <Figure label="Cost" value={formatCost(sum((c) => c.costMicros), calls.find((c) => c.currency)?.currency)} />
          <Figure label="Model calls" value={String(calls.length)} note={others ? `and ${others} for search` : undefined} />
          <Figure label="Reply took" value={`${(round.latencyMs / 1000).toFixed(1)} s`} />
        </Stack>
        {parts.length > 0 ? (
          <Filled parts={parts} />
        ) : (
          <Alert severity="info">{calls.length > 0 ? 'What filled the input was not kept for this round. Send a new message to see it.' : 'No model calls are kept for this round yet. They show a second or two after the reply.'}</Alert>
        )}
        {calls.length > 0 && (
          <Box sx={{ overflowX: 'auto' }}>
            <Typography variant="subtitle2" gutterBottom>Model calls</Typography>
            <Dense>
              <TableHead>
                <TableRow>
                  <TableCell>For</TableCell>
                  <TableCell>Model</TableCell>
                  <TableCell align="right">Input</TableCell>
                  <TableCell sx={{ width: '30%' }}>Filled by</TableCell>
                  <TableCell align="right">Tools</TableCell>
                  <TableCell align="right">Output</TableCell>
                  <TableCell align="right">Cost</TableCell>
                  <TableCell align="right">ms</TableCell>
                </TableRow>
              </TableHead>
              <TableBody>
                {calls.map((c) => (
                  <TableRow key={c.id} hover selected={c === call} onClick={() => setPicked(c.id)} sx={{ cursor: 'pointer' }}>
                    <TableCell>
                      <Box component="button" type="button" aria-pressed={c === call} sx={{ border: 0, p: 0, bgcolor: 'transparent', color: 'inherit', font: 'inherit', cursor: 'pointer' }}>{c.feature}</Box>
                      {c.status >= 400 && <Chip size="small" color="error" label={c.status} sx={{ ml: 1, height: 18 }} />}
                    </TableCell>
                    <TableCell>{c.model}</TableCell>
                    <TableCell align="right">{formatTokens(c.inputTokens)}</TableCell>
                    <TableCell><Bar parts={partsOf(c)} height={10} /></TableCell>
                    <TableCell align="right">{c.toolCount ?? ''}</TableCell>
                    <TableCell align="right">{formatTokens(c.outputTokens + c.thinkingTokens)}</TableCell>
                    <TableCell align="right">{c.currency ? formatCost(c.costMicros, c.currency) : ''}</TableCell>
                    <TableCell align="right">{c.latencyMs}</TableCell>
                  </TableRow>
                ))}
              </TableBody>
            </Dense>
          </Box>
        )}
        {call && <CallView key={call.id} call={call} debug={debug} />}
        <Stack spacing={1}>
          <Typography variant="subtitle2">What ran</Typography>
          {!debug.runs?.length && <Typography variant="body2" color="text.secondary">The steps are no longer kept: Settings › Cognition says for how long they are.</Typography>}
          {debug.runs?.map((r) => (
            <RunView key={r.id} run={r} onOpenGraph={() => void openWorkbenchLink(registry, `workbench:graph/${r.graphId}`).catch((err: unknown) => log.In('chat').fromError(err).warn('cannot open the graph'))} />
          ))}
        </Stack>
      </Stack>
    </Box>
  )
}

export default RoundEditor
