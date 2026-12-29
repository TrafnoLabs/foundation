// The guide player (forge 170k-3, 96b): drawn over the workbench while a
// guide plays in this tab. Each step's cues show at its anchor (a callout
// with the narration, a pointer, a soft spotlight, an arrow for drags and
// docks with the drop zone shown, a highlight ring on a field) while its
// narration plays; then it waits on the step's until, watched on what the
// browser already sees, and moves on with ✓ when it holds. The learner does
// every step; only a layout step may be done for them. At the end it lists
// what the lesson made, offers to remove it, and to keep or close the
// lesson's workspace.

import { keyframes } from '@emotion/react'
import CheckCircleIcon from '@mui/icons-material/CheckCircle'
import ClosedCaptionIcon from '@mui/icons-material/ClosedCaption'
import ClosedCaptionOffIcon from '@mui/icons-material/ClosedCaptionOff'
import PauseIcon from '@mui/icons-material/Pause'
import PlayArrowIcon from '@mui/icons-material/PlayArrow'
import ReplayIcon from '@mui/icons-material/Replay'
import SkipNextIcon from '@mui/icons-material/SkipNext'
import SkipPreviousIcon from '@mui/icons-material/SkipPrevious'
import VolumeOffIcon from '@mui/icons-material/VolumeOff'
import VolumeUpIcon from '@mui/icons-material/VolumeUp'
import { Box, Button, IconButton, Paper, Stack, ToggleButton, ToggleButtonGroup, Tooltip, Typography } from '@mui/material'
import { Actions, DockLocation } from 'flexlayout-react'
import { useEffect, useRef, useState } from 'react'
import { createPortal } from 'react-dom'
import { parseAnchor } from '../anchors.ts'
import { layoutModel } from '../layouts.ts'
import { findTab, findTabset, resolve, reveal, SHOW_ENTRY, type Rect } from '../resolve.ts'
import { holds } from '../until.ts'
import { guideClips, type StepClips } from './clips.ts'
import { calloutText, elapsed, inlineMarks, narrationText, plainMarks, nudgeDue, showing, speeds, uiOnly, waitsOnNext, type GuideStep, type Showing } from './machine.ts'
import { removalOf, removeMade } from './removers.ts'
import { dispatch, endGuide, guideRun, madeByRun, noteAudio, playerHost, useGuideRun, type Run } from './run.ts'

const TICK = 200
const HELD_MS = 900
const MISSING_AFTER = 3000
const Z = 2000

const pulse = keyframes`
  0% { transform: scale(0.8); opacity: 0.9 }
  70% { transform: scale(1.8); opacity: 0 }
  100% { transform: scale(0.8); opacity: 0 }
`
const march = keyframes`
  to { stroke-dashoffset: -24 }
`

interface Placed {
  anchor?: Rect
  to?: Rect
  // the rectangles of cues pointing elsewhere, by anchor
  cues: Record<string, Rect>
  element?: Element
}

const center = (r: Rect) => ({ x: r.x + r.width / 2, y: r.y + r.height / 2 })
const focusable = 'button, input, textarea, select, a[href], [tabindex], [contenteditable="true"]'

// The drop zone a dock step's to names, as flexlayout draws it (a dock
// anchor resolves to its zone's rectangle)
function dropZone(to: string | undefined): Rect | undefined {
  if (!to) return undefined
  const r = resolve(to)
  return r.found && r.rect && r.rect.width > 0 ? r.rect : undefined
}

// doForLearner does a layout step through the layout model: a dock moves
// the tab, a maximize toggles its tabset, an open presses the anchor
function doForLearner(step: GuideStep): string | undefined {
  try {
    if (step.do === 'open' && step.anchor) {
      const r = resolve(step.anchor)
      if (!(r.element instanceof HTMLElement)) return 'nothing to press'
      r.element.click()
      return undefined
    }
    if (!step.anchor) return 'no anchor'
    const a = parseAnchor(step.anchor)
    const model = layoutModel('layout' in a ? a.layout : undefined)
    if (!model) return 'the layout is not open'
    if (step.do === 'maximize') {
      const ref = a.kind === 'maximize' || a.kind === 'tabset' ? a.tabset : a.kind === 'tab' ? a.tab : 'active'
      const ts = findTabset(model, ref)
      if (!ts) return 'no such tabset'
      model.doAction(Actions.maximizeToggle(ts.getId()))
      return undefined
    }
    if (step.do === 'dock' && a.kind === 'tab' && step.to) {
      const to = parseAnchor(step.to)
      if (to.kind !== 'dock') return 'the step does not dock'
      const tab = findTab(model, a.tab, a.object)
      const ts = findTabset(model, to.tabset)
      if (!tab || !ts) return 'the tab or where it goes is not open'
      const where = { left: DockLocation.LEFT, right: DockLocation.RIGHT, top: DockLocation.TOP, bottom: DockLocation.BOTTOM, center: DockLocation.CENTER }[to.side]
      model.doAction(Actions.moveNode(tab.getId(), ts.getId(), where, -1))
      return undefined
    }
  } catch (err) {
    return (err as Error).message
  }
  return 'this step is yours to do'
}

export default function GuidePlayer() {
  const run = useGuideRun()
  useEffect(() => playerHost.hold(), [])
  if (!run) return null
  return createPortal(<Playing key={run.key} run={run} />, document.body)
}

function Playing({ run }: { run: Run }) {
  const { state, guide } = run
  const step = guide.steps[state.index]
  const [placed, setPlaced] = useState<Placed>({ cues: {} })
  const [now, setNow] = useState(() => Date.now())
  const [failed, setFailed] = useState<string>()
  const stepStart = useRef({ index: -1, at: 0, revealed: false, asked: false })
  const audio = useRef<HTMLAudioElement | null>(null)
  // The step's narration clips (170k-5): their lengths time the step's
  // cues and nudges, and they play in order
  const [clips, setClips] = useState<{ index: number; clips?: StepClips }>({ index: -1 })
  const durations = useRef<StepClips['durations']>({})
  durations.current = clips.index === state.index ? clips.clips?.durations ?? {} : {}

  // The watch: anchors, the until, nudges, each tick
  useEffect(() => {
    const tick = () => {
      const t = Date.now()
      setNow(t)
      const r = runNow()
      if (!r || r.key !== run.key) return
      const s = r.state
      const st = r.guide.steps[s.index]
      if (!st || (s.phase !== 'play' && s.phase !== 'missing' && s.phase !== 'held')) return
      if (stepStart.current.index !== s.index) stepStart.current = { index: s.index, at: t, revealed: false, asked: false }
      const next: Placed = { cues: {} }
      if (st.anchor) {
        let a = resolve(st.anchor)
        if (a.found && !a.visible && !stepStart.current.revealed) {
          stepStart.current.revealed = true
          a = reveal(st.anchor)
        }
        if (!a.found) {
          if (!stepStart.current.asked) {
            stepStart.current.asked = true
            window.dispatchEvent(new CustomEvent(SHOW_ENTRY, { detail: { anchor: st.anchor } }))
          }
          if (s.phase === 'play' && t - stepStart.current.at > MISSING_AFTER) dispatch({ type: 'missing', reason: a.reason ?? `${st.anchor} is not on the page` })
        } else {
          if (s.phase === 'missing') dispatch({ type: 'found', at: t })
          next.anchor = a.rect
          next.element = a.element
        }
      }
      next.to = st.do === 'dock' ? dropZone(st.to) : st.to ? resolve(st.to).rect : undefined
      for (const c of st.cues ?? []) {
        if (c.anchor && c.anchor !== st.anchor && !next.cues[c.anchor]) {
          const cr = resolve(c.anchor)
          if (cr.rect) next.cues[c.anchor] = cr.rect
        }
      }
      setPlaced(next)
      if (s.phase === 'play' && !waitsOnNext(st) && st.until && holds(st.until, r.stepSince)) {
        dispatch({ type: 'held', at: t })
        window.setTimeout(() => dispatch({ type: 'advance', at: Date.now() }), HELD_MS)
        return
      }
      if (nudgeDue(s, st, t, durations.current)) dispatch({ type: 'nudge', at: t })
    }
    tick()
    const id = window.setInterval(tick, TICK)
    return () => window.clearInterval(id)
  }, [run.key])

  // Focus moves to the anchor when a step begins; Esc leaves the guide
  useEffect(() => {
    setFailed(undefined)
    const el = step?.anchor ? resolve(step.anchor).element : undefined
    if (el instanceof HTMLElement && el.matches(focusable)) el.focus({ preventScroll: true })
  }, [state.index, step?.anchor])
  useEffect(() => {
    const onKey = (e: KeyboardEvent) => {
      if (e.key === 'Escape' && runNow()?.state.phase !== 'done' && runNow()?.state.phase !== 'exited') dispatch({ type: 'exit' })
    }
    window.addEventListener('keydown', onKey)
    return () => window.removeEventListener('keydown', onKey)
  }, [])

  // The step's clips, when it has them (170k-5): played in order, again on
  // Replay and on a nudge, at the bar's speed, paused with it
  const load = run.options.clips ?? (run.options.source ? guideClips(run.options.source) : undefined)
  const loadRef = useRef(load)
  loadRef.current = load
  useEffect(() => {
    let live = true
    const st = guide.steps[state.index]
    setClips({ index: state.index })
    if (!st || !loadRef.current || !st.narration?.segments.length) return
    loadRef.current(st).then((c) => {
      if (!live) return
      setClips({ index: state.index, clips: c })
      if (c.urls.length) dispatch({ type: 'narrate', at: Date.now() })
    }, () => undefined)
    return () => {
      live = false
    }
  }, [guide, state.index])
  const urls = clips.index === state.index ? clips.clips?.urls : undefined
  useEffect(() => {
    audio.current?.pause()
    audio.current = null
    noteAudio({ clips: urls?.length ?? 0 })
    if (!urls?.length || state.phase !== 'play') return
    let stopped = false
    const play = (i: number) => {
      if (stopped || i >= urls.length) {
        audio.current = null
        return
      }
      const a = new Audio(urls[i])
      a.playbackRate = runNow()?.state.speed ?? 1
      a.muted = !!runNow()?.state.muted
      a.onended = () => play(i + 1)
      audio.current = a
      noteAudio({ clips: urls.length, playing: i + 1 })
      if (!runNow()?.state.paused) void a.play().catch(() => undefined)
    }
    play(0)
    return () => {
      stopped = true
      audio.current?.pause()
    }
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [urls, state.index, state.nudges, state.replays])
  useEffect(() => {
    const a = audio.current
    if (!a) return
    a.playbackRate = state.speed
    a.muted = state.muted
    if (state.paused) a.pause()
    else void a.play().catch(() => undefined)
  }, [state.paused, state.speed, state.muted])

  if (state.phase === 'done' || state.phase === 'exited') return <Ending run={run} />
  if (!step) return null
  const ms = elapsed(state, now)
  const shows = state.phase === 'play' || state.phase === 'held' ? showing(step, ms, durations.current) : [{ show: 'callout' as const }]
  const has = (show: Showing['show']) => shows.some((s) => s.show === show)
  const rectFor = (s: Showing) => (s.anchor && s.anchor !== step.anchor ? placed.cues[s.anchor] : placed.anchor)
  const text = plainMarks(narrationText(step)) || step.title || ''
  return (
    <>
      {has('spotlight') && placed.anchor && <Spotlight rect={placed.anchor} />}
      {shows.filter((s) => s.show === 'highlight').map((s, i) => {
        const r = rectFor(s)
        return r ? <Ring key={`h${i}`} rect={r} /> : null
      })}
      {has('pointer') && placed.anchor && <Pointer rect={placed.anchor} />}
      {has('arrow') && placed.anchor && placed.to && <Arrow from={placed.anchor} to={placed.to} zone={step.do === 'dock'} dotted={step.do === 'connect'} />}
      <Callout run={run} step={step} rect={placed.anchor} failed={failed} />
      {state.captions && text && <Caption text={text} />}
      <Bar run={run} step={step} onFailed={setFailed} />
    </>
  )
}

const runNow = () => guideRun.get()

// Spotlight dims the page around the anchor: a full-screen path with the
// anchor's rectangle cut out (a huge box-shadow spread is not painted)
function Spotlight({ rect }: { rect: Rect }) {
  const pad = 6
  const vw = window.innerWidth
  const vh = window.innerHeight
  const x = rect.x - pad
  const y = rect.y - pad
  const w = rect.width + pad * 2
  const h = rect.height + pad * 2
  const r = 8
  const hole = `M${x + r} ${y} H${x + w - r} Q${x + w} ${y} ${x + w} ${y + r} V${y + h - r} Q${x + w} ${y + h} ${x + w - r} ${y + h} H${x + r} Q${x} ${y + h} ${x} ${y + h - r} V${y + r} Q${x} ${y} ${x + r} ${y} Z`
  return (
    <Box component="svg" aria-hidden data-guide-spotlight="" sx={{ position: 'fixed', inset: 0, width: '100vw', height: '100vh', pointerEvents: 'none', zIndex: Z }}>
      <path d={`M0 0 H${vw} V${vh} H0 Z ${hole}`} fill="rgba(0, 0, 0, 0.55)" fillRule="evenodd" />
    </Box>
  )
}

function Ring({ rect }: { rect: Rect }) {
  const pad = 4
  return (
    <Box
      aria-hidden
      sx={{
        position: 'fixed',
        left: rect.x - pad,
        top: rect.y - pad,
        width: rect.width + pad * 2,
        height: rect.height + pad * 2,
        borderRadius: 1.5,
        border: 2,
        borderColor: 'warning.main',
        pointerEvents: 'none',
        zIndex: Z + 1,
        transition: 'all 200ms ease',
      }}
    />
  )
}

function Pointer({ rect }: { rect: Rect }) {
  const c = center(rect)
  return (
    <Box aria-hidden data-guide-pointer sx={{ position: 'fixed', left: c.x - 10, top: c.y - 10, width: 20, height: 20, pointerEvents: 'none', zIndex: Z + 2 }}>
      <Box sx={{ position: 'absolute', inset: 0, borderRadius: '50%', bgcolor: 'warning.main', animation: `${pulse} 1.4s ease-out infinite` }} />
      <Box sx={{ position: 'absolute', inset: 6, borderRadius: '50%', bgcolor: 'warning.main' }} />
    </Box>
  )
}

function Arrow({ from, to, zone, dotted }: { from: Rect; to: Rect; zone: boolean; dotted: boolean }) {
  const a = center(from)
  const b = center(to)
  return (
    <>
      {zone && (
        <Box
          aria-hidden
          sx={{ position: 'fixed', left: to.x, top: to.y, width: to.width, height: to.height, border: 2, borderColor: 'primary.main', bgcolor: 'rgba(100, 150, 255, 0.18)', borderRadius: 1, pointerEvents: 'none', zIndex: Z + 1 }}
        />
      )}
      <Box component="svg" aria-hidden sx={{ position: 'fixed', inset: 0, width: '100vw', height: '100vh', pointerEvents: 'none', zIndex: Z + 2, color: 'warning.main' }}>
        <defs>
          <marker id="guide-arrowhead" markerWidth="10" markerHeight="8" refX="9" refY="4" orient="auto">
            <polygon points="0 0, 10 4, 0 8" fill="currentColor" />
          </marker>
        </defs>
        <Box
          component="line"
          x1={a.x}
          y1={a.y}
          x2={b.x}
          y2={b.y}
          stroke="currentColor"
          strokeWidth={3}
          strokeDasharray={dotted ? '3 6' : '12 12'}
          markerEnd="url(#guide-arrowhead)"
          sx={{ animation: `${march} 0.8s linear infinite` }}
        />
      </Box>
    </>
  )
}

const CALLOUT_W = 340

function Callout({ run, step, rect, failed }: { run: Run; step: GuideStep; rect?: Rect; failed?: string }) {
  const { state, guide } = run
  const vw = window.innerWidth
  const vh = window.innerHeight
  let left = vw / 2 - CALLOUT_W / 2
  let top = 80
  if (rect) {
    // beside the anchor when there is room, so the callout covers least of
    // what the learner works with (a dialog's buttons below a field); else
    // below it, else above
    const H = 170
    const sideTop = Math.min(Math.max(8, rect.y + rect.height / 2 - H / 2), vh - H - 90)
    if (rect.x + rect.width + 14 + CALLOUT_W < vw - 8 && rect.height < vh / 2) {
      left = rect.x + rect.width + 14
      top = sideTop
    } else if (rect.x - 14 - CALLOUT_W > 8 && rect.height < vh / 2) {
      left = rect.x - 14 - CALLOUT_W
      top = sideTop
    } else {
      left = Math.min(Math.max(8, rect.x + rect.width / 2 - CALLOUT_W / 2), vw - CALLOUT_W - 8)
      top = rect.y + rect.height + 14 + H < vh - 90 ? rect.y + rect.height + 14 : Math.max(8, rect.y - 14 - H)
    }
  }
  const held = state.phase === 'held'
  const missing = state.phase === 'missing'
  return (
    <Paper
      elevation={8}
      role="status"
      aria-live="polite"
      data-guide-callout=""
      sx={{ position: 'fixed', left, top, width: CALLOUT_W, p: 1.5, zIndex: Z + 3, transition: 'left 200ms ease, top 200ms ease', border: 1, borderColor: held ? 'success.main' : missing ? 'error.main' : 'divider' }}
    >
      <Stack direction="row" spacing={1} sx={{ alignItems: 'center', mb: 0.5 }}>
        {held && <CheckCircleIcon color="success" fontSize="small" />}
        <Typography variant="caption" color="text.secondary">
          Step {state.index + 1} of {guide.steps.length}
        </Typography>
      </Stack>
      <Typography variant="subtitle2">{step.title || guide.title}</Typography>
      {missing ? (
        <Typography variant="body2" color="error.main" sx={{ mt: 0.5 }}>
          This step cannot go on: {state.reason}
        </Typography>
      ) : (
        <Typography variant="body2" sx={{ mt: 0.5 }}>
          {inlineMarks(calloutText(step)).map((r, i) =>
            r.mark === 'strong' ? <strong key={i}>{r.text}</strong> : r.mark === 'em' ? <em key={i}>{r.text}</em> : r.mark === 'code' ? <code key={i}>{r.text}</code> : r.text,
          )}
          {state.nudges > 0 && !held && ' (Take your time.)'}
        </Typography>
      )}
      {failed && (
        <Typography variant="body2" color="error.main" sx={{ mt: 0.5 }}>
          {failed}
        </Typography>
      )}
      {waitsOnNext(step) && state.phase === 'play' && (
        <Stack direction="row" sx={{ justifyContent: 'flex-end', mt: 1 }}>
          <Button size="small" variant="contained" onClick={() => dispatch({ type: 'next', at: Date.now() })} autoFocus>
            Next
          </Button>
        </Stack>
      )}
    </Paper>
  )
}

function Caption({ text }: { text: string }) {
  return (
    <Box aria-hidden sx={{ position: 'fixed', left: '50%', bottom: 76, transform: 'translateX(-50%)', maxWidth: 720, px: 2, py: 0.75, borderRadius: 1, bgcolor: 'rgba(0, 0, 0, 0.78)', color: '#fff', zIndex: Z + 3, pointerEvents: 'none' }}>
      <Typography variant="body2" sx={{ textAlign: 'center' }}>
        {text}
      </Typography>
    </Box>
  )
}

function Bar({ run, step, onFailed }: { run: Run; step: GuideStep; onFailed: (why?: string) => void }) {
  const { state, guide } = run
  const at = () => Date.now()
  return (
    <Paper elevation={8} data-guide-bar="" sx={{ position: 'fixed', left: '50%', bottom: 16, transform: 'translateX(-50%)', zIndex: Z + 3, px: 1, py: 0.5 }}>
      <Stack direction="row" spacing={0.5} sx={{ alignItems: 'center' }}>
        <Typography variant="body2" sx={{ px: 1, maxWidth: 260, whiteSpace: 'nowrap', overflow: 'hidden', textOverflow: 'ellipsis' }} title={guide.title}>
          {guide.title}
        </Typography>
        <Tooltip title="Back">
          <span>
            <IconButton size="small" aria-label="Back" disabled={state.index === 0} onClick={() => dispatch({ type: 'back', at: at() })}>
              <SkipPreviousIcon fontSize="small" />
            </IconButton>
          </span>
        </Tooltip>
        <Tooltip title={state.paused ? 'Play' : 'Pause'}>
          <IconButton size="small" aria-label={state.paused ? 'Play' : 'Pause'} onClick={() => dispatch({ type: state.paused ? 'resume' : 'pause', at: at() })}>
            {state.paused ? <PlayArrowIcon fontSize="small" /> : <PauseIcon fontSize="small" />}
          </IconButton>
        </Tooltip>
        <Tooltip title="Replay step">
          <IconButton size="small" aria-label="Replay step" onClick={() => dispatch({ type: 'replay', at: at() })}>
            <ReplayIcon fontSize="small" />
          </IconButton>
        </Tooltip>
        <Tooltip title="Skip">
          <IconButton size="small" aria-label="Skip" onClick={() => dispatch({ type: 'next', at: at() })}>
            <SkipNextIcon fontSize="small" />
          </IconButton>
        </Tooltip>
        <ToggleButtonGroup size="small" exclusive value={state.speed} onChange={(_, v: number | null) => v && dispatch({ type: 'speed', speed: v, at: at() })} aria-label="Speed">
          {speeds.map((s) => (
            <ToggleButton key={s} value={s} sx={{ py: 0.25, px: 0.75, fontSize: 12 }}>
              {s}×
            </ToggleButton>
          ))}
        </ToggleButtonGroup>
        <Tooltip title={state.muted ? 'Unmute' : 'Mute'}>
          <IconButton size="small" aria-label={state.muted ? 'Unmute' : 'Mute'} onClick={() => dispatch({ type: 'mute' })}>
            {state.muted ? <VolumeOffIcon fontSize="small" /> : <VolumeUpIcon fontSize="small" />}
          </IconButton>
        </Tooltip>
        <Tooltip title={state.captions ? 'Hide captions' : 'Show captions'}>
          <IconButton size="small" aria-label={state.captions ? 'Hide captions' : 'Show captions'} onClick={() => dispatch({ type: 'captions' })}>
            {state.captions ? <ClosedCaptionIcon fontSize="small" /> : <ClosedCaptionOffIcon fontSize="small" />}
          </IconButton>
        </Tooltip>
        {uiOnly(step) && state.phase === 'play' && (
          <Button size="small" onClick={() => onFailed(doForLearner(step))}>
            Do this for me
          </Button>
        )}
        <Button size="small" color="inherit" onClick={() => dispatch({ type: 'exit' })}>
          Exit
        </Button>
      </Stack>
    </Paper>
  )
}

function Ending({ run }: { run: Run }) {
  const done = run.state.phase === 'done'
  const [made] = useState(() => madeByRun(run))
  const [removing, setRemoving] = useState(false)
  const [result, setResult] = useState<string>()
  const removable = made.filter((m) => removalOf(m))
  return (
    <Box sx={{ position: 'fixed', inset: 0, zIndex: Z + 4, display: 'flex', alignItems: 'center', justifyContent: 'center', bgcolor: 'rgba(0, 0, 0, 0.35)' }}>
      <Paper elevation={12} role="dialog" aria-label={done ? 'Lesson complete' : 'You left the lesson'} sx={{ p: 2.5, width: 440, maxWidth: '92vw' }}>
        <Stack direction="row" spacing={1} sx={{ alignItems: 'center' }}>
          {done && <CheckCircleIcon color="success" />}
          <Typography variant="h6">{done ? 'Lesson complete' : 'You left the lesson'}</Typography>
        </Stack>
        <Typography variant="body2" color="text.secondary" sx={{ mt: 0.5 }}>
          {run.guide.title}
        </Typography>
        {made.length > 0 && (
          <Box sx={{ mt: 2 }}>
            <Typography variant="subtitle2">What this lesson made</Typography>
            <Box component="ul" sx={{ m: 0, pl: 2.5 }}>
              {made.map((m, i) => (
                <li key={i}>
                  <Typography variant="body2">
                    {describe(m.command, m.args)}
                    {!removalOf(m) && <Typography component="span" variant="caption" color="text.secondary"> (kept)</Typography>}
                  </Typography>
                </li>
              ))}
            </Box>
          </Box>
        )}
        {result && (
          <Typography variant="body2" sx={{ mt: 1 }}>
            {result}
          </Typography>
        )}
        <Stack direction="row" spacing={1} sx={{ mt: 2.5, justifyContent: 'flex-end', flexWrap: 'wrap', rowGap: 1 }}>
          {removable.length > 0 && !result && (
            <Button
              color="warning"
              disabled={removing}
              onClick={async () => {
                setRemoving(true)
                const r = await removeMade(made)
                setRemoving(false)
                setResult(r.failed.length ? `Removed ${r.removed}; could not remove ${r.failed.length}.` : `Removed ${r.removed}.`)
              }}
            >
              Remove what this lesson made
            </Button>
          )}
          {run.workspace ? (
            <>
              <Button onClick={() => endGuide(true)}>Keep the workspace</Button>
              <Button variant="contained" onClick={() => endGuide(false)} autoFocus>
                Close the workspace
              </Button>
            </>
          ) : (
            <Button variant="contained" onClick={() => endGuide(true)} autoFocus>
              Close
            </Button>
          )}
        </Stack>
      </Paper>
    </Box>
  )
}

// describe names what a command made, for the end's list
function describe(command: string, args?: Record<string, unknown>): string {
  const title = args?.title ?? (args?.values as Record<string, unknown> | undefined)?.title ?? args?.name
  const what = command.replace(/^[a-z]+\./, '').replace(/\.(add|create)$/, '').replace(/([A-Z])/g, ' $1').toLowerCase()
  return typeof title === 'string' && title ? `${what} “${title}”` : what
}
