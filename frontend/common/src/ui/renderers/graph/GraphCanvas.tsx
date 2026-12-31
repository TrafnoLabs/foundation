// graph.canvas: a graph editor on React Flow, for graphs an application
// keeps in its records (not the Cognition canvas). Nodes and edges come
// from props; positions live here while dragging and are sent on drag end
// (move). Connecting, deleting, selecting, dropping from the palette and
// double-clicking are events. A child keyed by a node's id is that node's
// body. Other users' selections are outlined in their colour, from the
// tab's presence. A node may also have an icon, a second line, a state's
// colour, a count and what is wrong with it, and ways out with labels; and
// where the page maps add, a + on a way out and on a line asks for a node
// there (forge 50c-2).

import {
  applyNodeChanges,
  Background,
  BaseEdge,
  ControlButton,
  Controls,
  EdgeLabelRenderer,
  getBezierPath,
  Handle,
  MiniMap,
  Position as Side,
  ReactFlow,
  ReactFlowProvider,
  useNodesInitialized,
  useReactFlow,
  useUpdateNodeInternals,
  type Edge,
  type EdgeProps,
  type Node,
  type NodeChange,
  type NodeProps,
} from '@xyflow/react'
import '@xyflow/react/dist/style.css'
import { Badge, Box, IconButton, Paper, Stack, Tooltip, Typography, useTheme, type Theme } from '@mui/material'
import AddIcon from '@mui/icons-material/Add'
import AutoFixHighIcon from '@mui/icons-material/AutoFixHigh'
import CloseIcon from '@mui/icons-material/Close'
import WarningAmberIcon from '@mui/icons-material/WarningAmber'
import { createContext, useContext, useEffect, useMemo, useRef, useState, type DragEvent, type KeyboardEvent, type ReactNode } from 'react'
import { presentName } from '../../../live/PresenceAvatars.tsx'
import type { RendererProps } from '../../points.ts'
import { useUiHost } from '../../UiHostContext.ts'
import { useFlowTheme } from '../../../theme/context.ts'
import { FlowSurface } from '../../../theme/FlowSurface.tsx'
import { NamedIcon } from '../mui/icons.tsx'
import { addAt, portsOf, selectionToSend, type Port, type Ports } from './canvas.ts'

interface GraphNodeProp {
  id: string
  position?: { x: number; y: number }
  label?: string
  type?: string
  ports?: { in?: (string | Port)[]; out?: (string | Port)[] }
  strong?: boolean
  icon?: string
  subtitle?: string
  tone?: Tone
  badge?: string
  problem?: string
  fixed?: boolean
}

// The state a node or a line is in, as one of the theme's colours
type Tone = 'primary' | 'success' | 'error' | 'warning' | 'info'
const toneColor = (theme: Theme, tone?: Tone) => (tone && theme.palette[tone] ? theme.palette[tone].main : undefined)

interface GraphEdgeProp {
  id: string
  source: string
  target: string
  sourceHandle?: string
  targetHandle?: string
  label?: string
  dashed?: boolean
  tone?: Tone
}

interface NodeData extends Record<string, unknown> {
  label: string
  ports: Ports
  free: string[] // the ways out nothing follows, which offer +
  outline?: string // another user's colour, when they have it selected
  outlineBy?: string
  strong?: boolean
  icon?: string
  subtitle?: string
  tone?: Tone
  badge?: string
  problem?: string
}

interface LineData extends Record<string, unknown> {
  tone?: Tone
}

// What a + or a × on the canvas asks for; none where the page has no use
interface Asks {
  add?: (at: { source: string; sourceHandle?: string; edge?: string; target?: string }) => void
  cut?: (edge: string) => void
}
const AskContext = createContext<Asks>({})

// Node bodies are the canvas's children, rendered by key
const BodyContext = createContext<(key: string) => ReactNode>(() => null)

function UiGraphNode({ id, data, selected }: NodeProps<Node<NodeData>>) {
  const renderBody = useContext(BodyContext)
  const { add } = useContext(AskContext)
  const theme = useTheme()
  const update = useUpdateNodeInternals()
  const { in: ins, out: outs } = data.ports
  const rows = outs.some((o) => o.label)
  const shape = JSON.stringify(data.ports)
  // React Flow measures where the lines leave once, unless it is told
  useEffect(() => update(id), [id, shape, update])
  const body = renderBody(id)
  const tone = toneColor(theme, data.tone)
  const plus = (port: Port) => add && data.free.includes(port.id) && (
    <Tooltip title={port.label ? `Add a step: ${port.label}` : 'Add a step'}>
      <IconButton
        size="small" className="nodrag nopan" aria-label={port.label ? `Add a step to ${data.label}: ${port.label}` : `Add a step after ${data.label}`}
        onClick={(e) => { e.stopPropagation(); add({ source: id, sourceHandle: port.id }) }}
        sx={{ position: 'absolute', right: -40, top: '50%', transform: 'translateY(-50%)', p: 0.25, border: 1, borderColor: 'divider', bgcolor: 'background.paper', '&:hover': { bgcolor: 'action.hover' } }}
      >
        <AddIcon sx={{ fontSize: 16 }} />
      </IconButton>
    </Tooltip>
  )
  return (
    <Paper
      variant="outlined"
      title={data.outlineBy ? `Selected by ${data.outlineBy}` : undefined}
      sx={{
        position: 'relative',
        minWidth: 120,
        maxWidth: data.icon || data.subtitle ? 230 : undefined,
        px: 1.5,
        py: 1,
        borderWidth: 2,
        borderColor: selected ? theme.palette.primary.main : (data.outline ?? tone ?? theme.palette.divider),
        boxShadow: data.outline ? `0 0 0 2px ${data.outline}55` : selected && tone ? `0 0 0 2px ${tone}55` : undefined,
      }}
    >
      {ins.map((port, i) => (
        <Handle key={port.id} type="target" id={port.id} position={Side.Left} style={{ top: `${((i + 1) * 100) / (ins.length + 1)}%` }} />
      ))}
      <Stack direction="row" spacing={1} sx={{ alignItems: 'center' }}>
        {data.icon && <NamedIcon name={data.icon} fontSize="small" sx={{ color: tone ?? 'text.secondary' }} />}
        <Box sx={{ minWidth: 0, flex: 1 }}>
          <Typography variant="body2" noWrap={!!data.icon} title={data.icon ? data.label : undefined} sx={{ fontWeight: 500 }}>
            {data.label}
          </Typography>
          {data.subtitle && (
            <Typography variant="caption" noWrap component="div" title={data.subtitle} sx={{ color: 'text.secondary' }}>
              {data.subtitle}
            </Typography>
          )}
        </Box>
        {data.problem && (
          <Tooltip title={data.problem}>
            <WarningAmberIcon aria-label={data.problem} fontSize="small" color="warning" />
          </Tooltip>
        )}
      </Stack>
      {data.badge && <Badge badgeContent={data.badge} color={data.tone ?? 'primary'} max={9999} sx={{ position: 'absolute', right: 10, top: 0 }} />}
      {body && <Box sx={{ mt: 1 }} className="nodrag">{body}</Box>}
      {rows ? (
        <Box sx={{ mt: 0.5, mr: -1.5 }}>
          {outs.map((port) => (
            <Box key={port.id} sx={{ position: 'relative', pr: 1.5, textAlign: 'right' }}>
              <Typography variant="caption" noWrap component="div" title={port.label} sx={{ color: toneColor(theme, port.tone as Tone) ?? 'text.secondary' }}>
                {port.label || port.id}
              </Typography>
              <Handle type="source" id={port.id} position={Side.Right} />
              {plus(port)}
            </Box>
          ))}
        </Box>
      ) : outs.length === 1 ? (
        <>
          <Handle type="source" id={outs[0].id} position={Side.Right} />
          {plus(outs[0])}
        </>
      ) : (
        outs.map((port, i) => (
          <Handle key={port.id} type="source" id={port.id} position={Side.Right} style={{ top: `${((i + 1) * 100) / (outs.length + 1)}%` }} />
        ))
      )}
    </Paper>
  )
}

// A line with its label, and at its middle a + to put a step in it and,
// while it is selected, a × to take it out
function UiEdge({ id, source, target, sourceHandleId, sourceX, sourceY, targetX, targetY, sourcePosition, targetPosition, label, style, markerEnd, selected, data }: EdgeProps<Edge<LineData>>) {
  const { add, cut } = useContext(AskContext)
  const theme = useTheme()
  const [path, x, y] = getBezierPath({ sourceX, sourceY, sourcePosition, targetX, targetY, targetPosition })
  const tone = toneColor(theme, data?.tone)
  const button = { p: 0.125, border: 1, borderColor: 'divider', bgcolor: 'background.paper', '&:hover': { bgcolor: 'action.hover' } } as const
  return (
    <>
      <BaseEdge id={id} path={path} markerEnd={markerEnd} style={{ ...style, ...(tone && !selected ? { stroke: tone, strokeWidth: 2 } : {}) }} />
      <EdgeLabelRenderer>
        <Stack
          direction="row" spacing={0.5} className="nodrag nopan"
          sx={{ position: 'absolute', transform: `translate(-50%, -50%) translate(${x}px, ${y}px)`, alignItems: 'center', pointerEvents: 'all' }}
        >
          {label && (
            <Typography variant="caption" sx={{ px: 0.5, borderRadius: 1, bgcolor: 'background.default', color: tone ?? 'text.secondary' }}>{label}</Typography>
          )}
          {add && (
            <Tooltip title="Add a step here">
              <IconButton size="small" aria-label="Add a step here" sx={{ ...button, opacity: selected ? 1 : 0.6, '&:hover, &:focus-visible': { opacity: 1, bgcolor: 'background.paper' } }}
                onClick={(e) => { e.stopPropagation(); add({ source, sourceHandle: sourceHandleId ?? undefined, edge: id, target }) }}>
                <AddIcon sx={{ fontSize: 14 }} />
              </IconButton>
            </Tooltip>
          )}
          {selected && cut && (
            <Tooltip title="Take this line out">
              <IconButton size="small" aria-label="Take this line out" sx={button} onClick={(e) => { e.stopPropagation(); cut(id) }}>
                <CloseIcon sx={{ fontSize: 14 }} />
              </IconButton>
            </Tooltip>
          )}
        </Stack>
      </EdgeLabelRenderer>
    </>
  )
}

// A thing on a map (mode map, forge 81b-1): lines reach its middle from any
// side and are drawn behind it, so it needs no ports
const middle = { left: '50%', top: '50%', opacity: 0, pointerEvents: 'none' as const, border: 0, minWidth: 0, minHeight: 0, width: 1, height: 1 }
function UiMapNode({ data, selected }: NodeProps<Node<NodeData>>) {
  return (
    <Paper
      variant="outlined"
      sx={{ px: 1.25, py: 0.5, borderRadius: 4, maxWidth: 200, cursor: 'pointer', borderWidth: data.strong ? 2 : 1, borderColor: selected || data.strong ? 'primary.main' : 'divider' }}
    >
      <Handle type="target" position={Side.Top} style={middle} isConnectable={false} />
      <Typography variant="body2" noWrap title={data.label} sx={{ fontWeight: data.strong ? 600 : 500 }}>
        {data.label}
      </Typography>
      <Handle type="source" position={Side.Top} style={middle} isConnectable={false} />
    </Paper>
  )
}

const nodeTypes = { ui: UiGraphNode, map: UiMapNode }
const edgeTypes = { ui: UiEdge }

// The smallest scale a readable canvas opens at
const READABLE = 0.5

function Canvas(p: RendererProps) {
  const flowTheme = useFlowTheme()
  const host = useUiHost()
  const flow = useReactFlow()
  const propNodes = useMemo(() => (p.props.nodes as GraphNodeProp[]) ?? [], [p.props.nodes])
  const propEdges = useMemo(() => (p.props.edges as GraphEdgeProp[]) ?? [], [p.props.edges])
  const map = p.props.mode === 'map'
  const readOnly = map || p.props.readOnly === true
  const theme = useTheme()
  const palette = (p.props.palette as { id: string; label?: string }[]) ?? []

  // Who else has which node selected
  const outlines = useMemo(() => {
    const out = new Map<string, { color: string; name: string }>()
    for (const u of host.others) {
      const sel = (u.state?.selected as string[] | undefined) ?? []
      for (const id of sel) if (!out.has(id)) out.set(id, { color: u.color, name: presentName(u) })
    }
    return out
  }, [host.others])

  const [nodes, setNodes] = useState<Node<NodeData>[]>([])
  const dragging = useRef(new Set<string>())
  // The selection last sent: React Flow reports an empty one each time the
  // canvas mounts or shows again, which is no one's gesture (forge 15c)
  const lastSelection = useRef('{"nodes":[],"edges":[]}')
  // Where a node was dropped, until the page says where it is
  const dropped = useRef(new Map<string, { was: string; to: { x: number; y: number }; at: number }>())
  // Arranged: the canvas is fitted once the nodes have moved
  const fitNext = useRef(false)
  // The selections sent, whose echo from the page is no news
  const sent = useRef<string[]>([])
  // The server's nodes, keeping positions being dragged and the selection
  useEffect(() => {
    setNodes((current) => {
      const byId = new Map(current.map((n) => [n.id, n]))
      return propNodes.map((n) => {
        const old = byId.get(n.id)
        const o = outlines.get(n.id)
        const drop = dropped.current.get(n.id)
        if (drop && (JSON.stringify(n.position) !== drop.was || Date.now() - drop.at > 5000)) dropped.current.delete(n.id)
        const ports = portsOf(n.ports)
        return {
          id: n.id,
          type: map ? 'map' : 'ui',
          position: dragging.current.has(n.id) && old ? old.position : (dropped.current.get(n.id)?.to ?? n.position ?? { x: 0, y: 0 }),
          selected: old?.selected,
          deletable: !n.fixed,
          measured: old?.measured,
          data: {
            label: n.label ?? n.id, ports, free: ports.out.map((x) => x.id).filter((x) => !propEdges.some((e) => e.source === n.id && (e.sourceHandle ?? ports.out[0].id) === x)),
            outline: o?.color, outlineBy: o?.name, strong: n.strong, icon: n.icon, subtitle: n.subtitle, tone: n.tone, badge: n.badge, problem: n.problem,
          },
        }
      })
    })
    if (fitNext.current) {
      fitNext.current = false
      setTimeout(() => void flow.fitView({ duration: 300 }), 50)
    }
  }, [propNodes, propEdges, outlines, map, flow])

  // The page selects: what it names is selected here, unless it only says
  // back what was selected here
  const wanted = p.props.selected ? JSON.stringify(p.props.selected) : undefined
  useEffect(() => {
    if (wanted === undefined) return
    if (sent.current.includes(wanted)) {
      sent.current = sent.current.slice(sent.current.indexOf(wanted) + 1)
      return
    }
    sent.current = []
    const ids = JSON.parse(wanted) as string[]
    lastSelection.current = JSON.stringify({ nodes: ids, edges: [] })
    host.setPresence({ selected: ids })
    setNodes((ns) => ns.map((n) => (!!n.selected === ids.includes(n.id) ? n : { ...n, selected: ids.includes(n.id) })))
    // host is a new object each time the tab's presence changes
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [wanted])

  const [line, setLine] = useState('') // the line selected
  const edges: Edge[] = useMemo(
    () => propEdges.map((e) => ({
      id: e.id, source: e.source, target: e.target, sourceHandle: e.sourceHandle, targetHandle: e.targetHandle, label: e.label || undefined,
      ...(e.dashed ? { style: { strokeDasharray: '5 4' } } : {}),
      ...(map ? {} : { type: 'ui', selected: e.id === line, data: { tone: e.tone } }),
      ...(map ? {
        type: 'straight',
        labelStyle: { fill: theme.palette.text.secondary, fontSize: 11 },
        labelBgStyle: { fill: theme.palette.background.default },
        labelBgPadding: [4, 2] as [number, number],
      } : {}),
    })),
    [propEdges, map, theme, line],
  )

  // The whole graph is shown once, when its nodes are there and measured
  const measured = useNodesInitialized()
  const readable = p.props.tall === true || p.props.readable === true
  const shown = useRef(false)
  const pane = useRef<HTMLDivElement>(null)
  useEffect(() => {
    if (shown.current || !measured || nodes.length === 0) return
    shown.current = true
    void flow.fitView({ maxZoom: 1, ...(readable ? { minZoom: READABLE } : {}) }).then(() => {
      // A readable canvas starts large enough to read: when not all of it
      // fits so, it starts at its beginning, or at what is selected
      const el = pane.current
      const box = flow.getNodesBounds(flow.getNodes())
      const { y, zoom } = flow.getViewport()
      if (!readable || !el || box.width * zoom <= el.clientWidth) return
      const one = flow.getNodes().find((n) => n.selected)
      const left = one ? one.position.x + (one.measured?.width ?? 0) - (el.clientWidth - 24) / zoom : box.x
      void flow.setViewport({ x: 24 - Math.max(box.x, left) * zoom, y, zoom })
    })
  }, [measured, nodes.length, flow, readable])

  // Something opened beside the canvas: the node it is about stays in view
  useEffect(() => {
    const el = pane.current
    if (!el) return
    let width = el.clientWidth
    const watch = new ResizeObserver(() => {
      const narrower = el.clientWidth < width
      width = el.clientWidth
      const [one, more] = narrower ? flow.getNodes().filter((n) => n.selected) : []
      if (!one || more) return
      const w = one.measured?.width ?? 0, h = one.measured?.height ?? 0
      const { x, y, zoom } = flow.getViewport()
      const left = one.position.x * zoom + x
      if (left >= 0 && left + w * zoom <= width) return
      void flow.setViewport({ x: width / 2 - (one.position.x + w / 2) * zoom, y: Math.min(Math.max(y, -one.position.y * zoom), el.clientHeight - (one.position.y + h) * zoom), zoom }, { duration: 200 })
    })
    watch.observe(el)
    return () => watch.disconnect()
  }, [flow])

  const onNodesChange = (changes: NodeChange<Node<NodeData>>[]) => {
    for (const c of changes) {
      if (c.type === 'position') {
        if (c.dragging) dragging.current.add(c.id)
      }
    }
    // A node that is deleted goes when the page says so: it may refuse
    setNodes((ns) => applyNodeChanges(changes.filter((c) => c.type !== 'remove'), ns))
  }

  const cut = (ids: string[]) => {
    if (p.handles('delete')) p.emit('delete', { nodes: [], edges: ids })
    else for (const id of ids) p.emit('disconnect', { id })
  }
  const asks: Asks = {
    add: !readOnly && p.handles('add') ? (at) => p.emit('add', at) : undefined,
    cut: !readOnly && (p.handles('delete') || p.handles('disconnect')) ? (id) => cut([id]) : undefined,
  }

  const onKeyDown = (e: KeyboardEvent) => {
    if (readOnly || !p.handles('undo') || !(e.ctrlKey || e.metaKey) || e.shiftKey || e.key.toLowerCase() !== 'z') return
    if ((e.target as HTMLElement).closest('input, textarea, [contenteditable=true]')) return
    e.preventDefault()
    p.emit('undo')
  }

  const onDrop = (e: DragEvent) => {
    const item = e.dataTransfer.getData('application/x-ui-palette')
    if (!item) return
    e.preventDefault()
    p.emit('drop', { item, position: flow.screenToFlowPosition({ x: e.clientX, y: e.clientY }) })
  }

  return (
    <Stack direction="row" sx={{ height: p.props.tall === true ? 'max(420px, calc(100dvh - 300px))' : ((p.props.height as number) ?? '100%'), minHeight: 240, ...(p.props.tall === true && { border: 1, borderColor: 'divider', borderRadius: 1, overflow: 'hidden' }) }}>
      {palette.length > 0 && (
        <Stack spacing={0.5} sx={{ p: 1, borderRight: 1, borderColor: 'divider', width: 140 }}>
          {palette.map((item) => (
            <Paper key={item.id} variant="outlined" draggable sx={{ px: 1, py: 0.5, cursor: 'grab' }}
              onDragStart={(e) => e.dataTransfer.setData('application/x-ui-palette', item.id)}>
              <Typography variant="body2">{item.label ?? item.id}</Typography>
            </Paper>
          ))}
        </Stack>
      )}
      <Box ref={pane} sx={{ flex: 1, minWidth: 0 }} onDragOver={(e) => e.preventDefault()} onDrop={onDrop} onKeyDown={onKeyDown}>
        <AskContext.Provider value={asks}>
        <BodyContext.Provider value={p.renderChild}>
          <ReactFlow
            nodes={nodes}
            edges={edges}
            nodeTypes={nodeTypes}
            edgeTypes={edgeTypes}
            {...flowTheme}
            fitViewOptions={{ maxZoom: 1 }}
            minZoom={0.2}
            nodesConnectable={!readOnly}
            nodesDraggable={map || !readOnly}
            // Dragging a node does not select it, so nothing opens under the
            // pointer while it moves
            selectNodesOnDrag={false}
            onNodesChange={onNodesChange}
            onNodeDragStop={(_, node, dragged) => {
              const moved = (dragged.length ? dragged : [node]).map((n) => ({ id: n.id, position: { x: Math.round(n.position.x), y: Math.round(n.position.y) } }))
              for (const m of moved) {
                dragging.current.delete(m.id)
                const was = propNodes.find((n) => n.id === m.id)?.position
                if (!map) dropped.current.set(m.id, { was: JSON.stringify(was), to: m.position, at: Date.now() })
              }
              if (p.handles('moved')) p.emit('moved', { nodes: moved })
              else for (const m of moved) p.emit('move', m)
            }}
            onConnect={(c) => p.emit('connect', { source: c.source, sourceHandle: c.sourceHandle ?? undefined, target: c.target, targetHandle: c.targetHandle ?? undefined })}
            onConnectEnd={(e, c) => {
              // Let go over nothing: a node is wanted there
              const at = addAt(c, e)
              if (at && asks.add) p.emit('add', { source: at.source, sourceHandle: at.sourceHandle, position: flow.screenToFlowPosition(at.point) })
            }}
            isValidConnection={(c) => c.source !== c.target}
            onDelete={({ nodes: gone, edges: lines }) => {
              // A node's own lines go with it; the page knows them
              const ids = gone.map((n) => n.id)
              if (ids.length) p.emit('delete', { nodes: ids, edges: lines.filter((e) => e.selected && !ids.includes(e.source) && !ids.includes(e.target)).map((e) => e.id) })
              else if (lines.length) cut(lines.map((e) => e.id))
            }}
            onEdgeClick={(_, e) => setLine(e.id)}
            onEdgesChange={(changes) => {
              for (const c of changes) if (c.type === 'select' && !c.selected) setLine((l) => (l === c.id ? '' : l))
            }}
            onPaneClick={() => setLine('')}
            onSelectionChange={({ nodes: sel, edges: selEdges }) => {
              const { key, selection, ids } = selectionToSend(sel, selEdges)
              if (key === lastSelection.current) return
              lastSelection.current = key
              if (p.props.selected) sent.current = [...sent.current, JSON.stringify(ids)].slice(-20)
              host.setPresence({ selected: ids })
              p.emit('select', selection)
            }}
            onNodeDoubleClick={(_, node) => p.emit('open', { id: node.id })}
            deleteKeyCode={readOnly ? null : ['Backspace', 'Delete']}
          >
            <Background />
            <Controls showInteractive={false}>
              {!readOnly && p.handles('arrange') && (
                <ControlButton title="Arrange the steps" aria-label="Arrange the steps" onClick={() => { fitNext.current = true; p.emit('arrange') }}>
                  <AutoFixHighIcon />
                </ControlButton>
              )}
            </Controls>
            {p.props.minimap === true && <MiniMap pannable zoomable />}
          </ReactFlow>
        </BodyContext.Provider>
        </AskContext.Provider>
      </Box>
    </Stack>
  )
}

function GraphCanvas(p: RendererProps) {
  return (
    <FlowSurface>
      <ReactFlowProvider>
        <Canvas {...p} />
      </ReactFlowProvider>
    </FlowSurface>
  )
}

export default GraphCanvas
