// Settings › Appearance › Theme: a row of cards for the app, for tabs and
// borders and for canvases, each drawn in its theme. A click saves at once, for the workspace
// this tab shows or as the person's default for their others (forge 82j).

import { useEffect, useState, type ReactNode } from 'react'
import { Alert, Box, Button, ButtonBase, IconButton, Stack, ToggleButton, ToggleButtonGroup, Tooltip, Typography } from '@mui/material'
import CheckCircleIcon from '@mui/icons-material/CheckCircle'
import ContentCopyIcon from '@mui/icons-material/ContentCopy'
import EditOutlinedIcon from '@mui/icons-material/EditOutlined'
import PaletteOutlinedIcon from '@mui/icons-material/PaletteOutlined'
import { useConfig } from '../settings/configStore.ts'
import type { SectionEditorProps } from '../settings/points.ts'
import { currentRegistry } from '../workbench/currentRegistry.ts'
import { useContributions } from '../workbench/extensions/index.ts'
import { useWorkspace } from '../workspace/workspaceStore.ts'
import { useDrawnThemes, type DrawnThemes } from './context.ts'
import { flowVars, layoutVars } from './derive.ts'
import { fontsReady } from './fonts.ts'
import { madeIdOf } from './made.ts'
import { appThemes, flowThemes, layoutThemes, themeEditors, type AppTheme, type SurfaceTheme, type ThemeEditorContribution } from './points.ts'
import { choiceIn, matchTheme, systemTheme, type ThemeChoice } from './resolve.ts'
import { chooseThemes, resetThemes, themeSection, type ThemePlace } from './setting.ts'
import ThemePreview from './ThemePreview.tsx'

export default function ThemeSettings({ value, scope }: SectionEditorProps) {
  const app = useContributions(appThemes)
  const layout = useContributions(layoutThemes)
  const flow = useContributions(flowThemes)
  const drawn = useDrawnThemes()
  const { view } = useConfig(themeSection, scope)
  const [error, setError] = useState('')
  const { current } = useWorkspace()
  const [everywhere, setEverywhere] = useState(false)
  const here = scope === 'user' && !everywhere ? current : undefined
  const place: ThemePlace = here ? 'workspace' : scope
  const choice = choiceIn(value, here?.theme)
  const own = here ? !!here.theme : Object.values(view?.sources ?? {}).includes(scope)

  const run = (saving: Promise<void>) => {
    setError('')
    saving.catch((err: Error) => setError(err.message))
  }
  const choose = (patch: Partial<ThemeChoice>) => run(chooseThemes(patch, place))
  const editor = useContributions(themeEditors)[0]
  const open = (what?: Parameters<ThemeEditorContribution['open']>[1]) => {
    const registry = currentRegistry()
    if (registry) editor.open(registry, what)
  }
  const owner = (t: AppTheme | SurfaceTheme) => (t.owner === 'team' ? 'Shared by your team' : t.owner === 'mine' ? 'Made by you' : undefined)

  return (
    <Stack spacing={2.5}>
      {error && <Alert severity="error">The theme was not saved: {error}</Alert>}
      {scope === 'user' && current && (
        <Stack spacing={0.75}>
          <ToggleButtonGroup exclusive size="small" color="primary" value={here ? 'here' : 'everywhere'} onChange={(_, v) => v && setEverywhere(v === 'everywhere')} aria-label="Where this theme is seen" sx={{ '& > *': { textTransform: 'none' } }}>
            <ToggleButton value="here">This workspace: {current.name}</ToggleButton>
            <ToggleButton value="everywhere">My default</ToggleButton>
          </ToggleButtonGroup>
          <Typography variant="body2" sx={{ color: 'text.secondary' }}>
            {here ? 'Give each workspace its own theme, and you can tell at a glance which one you are in.' : 'Your workspaces look like this until you choose a theme for one of them.'}
          </Typography>
        </Stack>
      )}
      <Row title="App" about="Pages, editors and dialogs">
        <Card title="System" about="Light or dark, as this computer is" chosen={choice.app === systemTheme} onChoose={() => choose({ app: systemTheme })}>
          <Box sx={{ position: 'relative' }}>
            {(['light', 'dark'] as const).map((id) => {
              const t = app.find((a) => a.id === id)
              return t && <Box key={id} sx={id === 'dark' ? { position: 'absolute', inset: 0, clipPath: 'polygon(62% 0, 100% 0, 100% 100%, 38% 100%)' } : undefined}><AppSample theme={t} /></Box>
            })}
          </Box>
        </Card>
        {app.map((t) => (
          <Card key={t.id} title={t.title} about={owner(t) ?? t.description} chosen={choice.app === t.id} onChoose={() => choose({ app: t.id })}
            action={editor && (t.owner === 'mine'
              ? { label: `Edit ${t.title}`, icon: <EditOutlinedIcon fontSize="small" />, run: () => open({ id: madeIdOf(t.id)! }) }
              : { label: `Make a copy of ${t.title}`, icon: <ContentCopyIcon fontSize="small" />, run: () => open({ from: { title: `${t.title} copy`, tokens: t.tokens } }) })}>
            <AppSample theme={t} />
          </Card>
        ))}
      </Row>
      <Row title="Tabs and borders" about="The workbench's tabs, and the tabs inside editors and apps">
        <Card title="Match app theme" chosen={choice.layout === matchTheme} onChoose={() => choose({ layout: matchTheme })}>
          {drawn && <LayoutSample vars={layoutVars(drawn.app.tokens)} own={layout.find((l) => l.id === drawn.app.id)} />}
        </Card>
        {layout.map((t) => (
          <Card key={t.id} title={t.title} about={owner(t)} chosen={choice.layout === t.id} onChoose={() => choose({ layout: t.id })}>
            <LayoutSample vars={t.vars} />
          </Card>
        ))}
      </Row>
      <Row title="Blueprints and diagrams" about="The canvases graphs and diagrams are drawn on">
        <Card title="Match app theme" chosen={choice.flow === matchTheme} onChoose={() => choose({ flow: matchTheme })}>
          {drawn && <FlowSample vars={flowVars(drawn.app.tokens)} own={flow.find((l) => l.id === drawn.app.id)} />}
        </Card>
        {flow.map((t) => (
          <Card key={t.id} title={t.title} about={owner(t)} chosen={choice.flow === t.id} onChoose={() => choose({ flow: t.id })}>
            <FlowSample vars={t.vars} />
          </Card>
        ))}
      </Row>
      {editor && scope === 'user' && (
        <Stack direction="row" spacing={1.5} sx={{ alignItems: 'center', flexWrap: 'wrap' }}>
          <Button variant="outlined" startIcon={<PaletteOutlinedIcon />} onClick={() => open()} data-guide="theme-make">Make your own</Button>
          <Typography variant="body2" sx={{ color: 'text.secondary' }}>Start from one colour, a picture or a few words.</Typography>
        </Stack>
      )}
      <Stack direction="row" spacing={1} sx={{ alignItems: 'center', flexWrap: 'wrap' }}>
        <Typography variant="body2" sx={{ color: 'text.secondary' }}>
          {here
            ? own ? `You chose these for ${here.name}.` : `${here.name} looks like your default until you choose here.`
            : scope === 'user' ? (own ? 'You chose these yourself.' : "You see your team's themes until you choose your own.") : 'Everyone on the team sees these until they choose their own.'}
        </Typography>
        {own && <Button size="small" onClick={() => run(resetThemes(place))}>{here ? 'Use my default' : scope === 'user' ? "Use the team's" : 'Back to the defaults'}</Button>}
      </Stack>
    </Stack>
  )
}

function Row({ title, about, children }: { title: string; about: string; children: ReactNode }) {
  return (
    <Box role="group" aria-label={title}>
      <Typography variant="subtitle2">{title}</Typography>
      <Typography variant="body2" sx={{ color: 'text.secondary', mb: 1 }}>{about}</Typography>
      <Box sx={{ display: 'grid', gridTemplateColumns: 'repeat(auto-fill, minmax(168px, 1fr))', gap: 1.5 }}>{children}</Box>
    </Box>
  )
}

interface CardProps {
  title: string
  about?: string
  chosen: boolean
  onChoose: () => void
  action?: { label: string; icon: ReactNode; run: () => void }
  children: ReactNode
}

function Card({ action, ...card }: CardProps) {
  return (
    <Box sx={{ position: 'relative', display: 'flex', '@media (hover: hover)': { '& > .action': { opacity: 0 }, '&:hover > .action, &:focus-within > .action': { opacity: 1 } } }}>
      <CardButton {...card} />
      {action && (
        <Tooltip title={action.label}>
          <IconButton className="action" size="small" aria-label={action.label} onClick={action.run} sx={{ position: 'absolute', top: 4, right: 4, bgcolor: 'background.paper', border: 1, borderColor: 'divider', '&:hover': { bgcolor: 'background.paper', borderColor: 'text.secondary' } }}>
            {action.icon}
          </IconButton>
        </Tooltip>
      )}
    </Box>
  )
}

function CardButton({ title, about, chosen, onChoose, children }: Omit<CardProps, 'action'>) {
  return (
    <ButtonBase
      onClick={onChoose}
      aria-pressed={chosen}
      aria-label={title}
      sx={{
        display: 'flex', flexDirection: 'column', alignItems: 'stretch', justifyContent: 'flex-start', textAlign: 'left', width: 1, borderRadius: 1, overflow: 'hidden',
        border: 1, borderColor: chosen ? 'primary.main' : 'divider', outline: (t) => (chosen ? `1px solid ${t.palette.primary.main}` : 'none'),
        '&:hover': { borderColor: chosen ? 'primary.main' : 'text.secondary' }, '&:focus-visible': { outline: (t) => `2px solid ${t.palette.primary.main}`, outlineOffset: 2 },
      }}
    >
      <Box aria-hidden sx={{ height: 92, overflow: 'hidden', borderBottom: 1, borderColor: 'divider' }}>{children}</Box>
      <Stack direction="row" spacing={0.5} sx={{ px: 1, py: 0.75, alignItems: 'flex-start' }}>
        <Box sx={{ flex: 1, minWidth: 0 }}>
          <Typography variant="body2" sx={{ fontWeight: 500 }}>{title}</Typography>
          {about && <Typography variant="caption" sx={{ color: 'text.secondary', display: 'block', lineHeight: 1.35 }}>{about}</Typography>}
        </Box>
        {chosen && <CheckCircleIcon color="primary" sx={{ fontSize: 18 }} />}
      </Stack>
    </ButtonBase>
  )
}

// A corner of a page: its heading, some text and a button
function AppSample({ theme }: { theme: AppTheme }) {
  useEffect(() => void fontsReady(theme.tokens, theme.fonts), [theme])
  const themes: DrawnThemes = { app: theme, layout: { id: '', source: '', title: '', mode: theme.tokens.mode, vars: {} }, flow: { id: '', source: '', title: '', mode: theme.tokens.mode, vars: {} } }
  return (
    <ThemePreview themes={themes} style={{ height: 92, display: 'flex' }}>
      <Box sx={{ width: 34, flexShrink: 0, bgcolor: 'var(--theme-bar)', borderRight: 1, borderColor: 'divider', p: 0.75, display: 'flex', flexDirection: 'column', gap: 0.75 }}>
        {[1, 0.35, 0.35].map((opacity, i) => <Box key={i} sx={{ height: 6, borderRadius: 1, bgcolor: i ? 'text.primary' : 'primary.main', opacity }} />)}
      </Box>
      <Box sx={{ p: 1, minWidth: 0, flex: 1 }}>
        <Typography variant="h6" noWrap sx={{ fontSize: 17, lineHeight: 1.2 }}>Good morning</Typography>
        <Typography noWrap sx={{ fontSize: 11, color: 'text.secondary' }}>Three things to look at</Typography>
        <Stack direction="row" spacing={0.75} sx={{ mt: 1, alignItems: 'center' }}>
          <Button component="span" tabIndex={-1} variant="contained" size="small" disableElevation sx={{ fontSize: 10, py: 0.1, px: 1, minWidth: 0 }}>Open</Button>
          <Typography component="span" sx={{ fontSize: 11, color: 'primary.main' }}>Later</Typography>
        </Stack>
      </Box>
    </ThemePreview>
  )
}

type Sample = { vars: Record<string, string>; own?: SurfaceTheme }

const style = ({ vars, own }: Sample) => (own?.vars ?? vars) as React.CSSProperties

function LayoutSample(p: Sample) {
  const tab = (label: string, selected?: boolean) => (
    <Box
      sx={{
        px: 1, py: 0.5, fontSize: 11, whiteSpace: 'nowrap',
        color: `var(--flexlayout-color-tab-${selected ? 'selected' : 'unselected'})`,
        bgcolor: selected ? 'var(--flexlayout-color-tab-selected-background)' : 'transparent',
        borderRadius: 'var(--flexlayout-tab-radius, 3px) var(--flexlayout-tab-radius, 3px) 0 0',
        boxShadow: selected ? 'inset 0 -2px var(--flexlayout-underline, transparent)' : 'none',
      }}
    >
      {label}
    </Box>
  )
  return (
    <Box style={style(p)} sx={{ height: 92, display: 'flex', flexDirection: 'column', bgcolor: 'var(--flexlayout-color-background, #fff)' }}>
      <Box sx={{ display: 'flex', gap: 0.25, pt: 0.5, px: 0.5, bgcolor: 'var(--flexlayout-color-tabset-background)', borderBottom: '1px solid var(--flexlayout-color-4, #ddd)' }}>
        {tab('Chat', true)}
        {tab('Notes.md')}
        {tab('Board')}
      </Box>
      <Box sx={{ flex: 1 }} />
    </Box>
  )
}

function FlowSample(p: Sample) {
  const node = (x: number, y: number) => <rect x={x} y={y} width={48} height={26} rx={4} style={{ fill: 'var(--xy-node-background-color)', stroke: 'var(--xy-edge-stroke)' }} />
  return (
    <Box style={style(p)} sx={{ height: 92, bgcolor: 'var(--xy-background-color)' }}>
      <svg width="100%" height="92" viewBox="0 0 168 92" preserveAspectRatio="xMidYMid slice">
        <path d="M62 31 C 90 31, 78 61, 106 61" fill="none" strokeWidth={1.5} style={{ stroke: 'var(--xy-edge-stroke)' }} />
        {node(14, 18)}
        {node(106, 48)}
        <text x={38} y={35} textAnchor="middle" fontSize={10} style={{ fill: 'var(--xy-node-color)' }}>Start</text>
        <text x={130} y={65} textAnchor="middle" fontSize={10} style={{ fill: 'var(--xy-node-color)' }}>Reply</text>
      </svg>
    </Box>
  )
}
