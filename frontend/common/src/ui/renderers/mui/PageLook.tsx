import { useState, type ReactNode } from 'react'
import { Alert, Box, Button, MenuItem, Popover, Slider, Stack, TextField, Typography } from '@mui/material'
import PaletteOutlinedIcon from '@mui/icons-material/PaletteOutlined'
import { ColorRow } from '../../../theme/ColorRow.tsx'
import { fixColor, hardToRead, lookKinds, lookOf, shown, updateOf, withPart, type LookFrom, type LookKind, type PageLook } from '../../../theme/pageLook.ts'
import { themeEditors } from '../../../theme/points.ts'
import { maxRadius } from '../../../theme/tokens.ts'
import { useMadeThemes } from '../../../theme/useMadeThemes.ts'
import { useContributions } from '../../../workbench/extensions/index.ts'
import type { RendererProps } from '../../points.ts'
import { TOUCH, useCompact } from '../../compact.ts'
import { useUiHost } from '../../UiHostContext.ts'

interface Look {
  theme: PageLook
  from: LookFrom
}

const object = (v: unknown) => (v && typeof v === 'object' && !Array.isArray(v) ? v : {}) as Record<string, unknown>

// theme.pageLook (forge 82g-3): how a page a customer sees looks. A change is
// sent whole, and shown until the page's own value moves on from the one it
// was made over.
export function PageLookView({ props, emit }: RendererProps) {
  const kind = (props.look as string) in lookKinds ? (props.look as LookKind) : 'landing'
  const { colors, fonts } = lookKinds[kind]
  const saved: Look = { theme: object(props.value), from: object(props.from) }
  const over = JSON.stringify(saved)
  const [sent, setSent] = useState<{ over: string; look: Look }>()
  const [draft, setDraft] = useState<{ over: string; name: string; value: unknown }>()
  const [anchor, setAnchor] = useState<HTMLElement | null>(null)
  const { themes } = useMadeThemes()
  const editor = useContributions(themeEditors)[0]
  const registry = useUiHost()?.registry
  const compact = useCompact()
  const disabled = !!props.disabled

  const now = sent?.over === over ? sent.look : saved
  const theme = draft?.over === over ? withPart(now.theme, kind, draft.name, draft.value) : now.theme
  const s = shown(theme, kind)
  const source = themes?.find((t) => t.id === now.from.id)
  const newer = source && updateOf(now.theme, now.from, source.tokens, kind)
  const hard = colors.filter(([name]) => hardToRead(theme, kind, name))

  const change = (look: Look) => {
    setDraft(undefined)
    setSent({ over, look })
    emit('change', { theme: look.theme, from: look.from })
  }
  const set = (name: string, value: unknown) => change({ ...now, theme: withPart(now.theme, kind, name, value) })
  const copyOf = (t: { id: string; title: string; tokens: Parameters<typeof lookOf>[0] }): LookFrom => ({ id: t.id, title: t.title, theme: lookOf(t.tokens, kind) })
  const choose = (id: string) => {
    const t = themes?.find((x) => x.id === id)
    if (t) change({ theme: { ...now.theme, ...lookOf(t.tokens, kind) }, from: copyOf(t) })
    else change({ theme: now.theme, from: {} })
  }
  const label = (props.label as string) || (kind === 'document' ? 'Colour' : 'Colours and font')
  const font = String(s.font ?? '')

  return (
    <>
      <Button size="small" variant="outlined" color="inherit" disabled={disabled} aria-haspopup="dialog" onClick={(e) => setAnchor(e.currentTarget)}
        startIcon={<PaletteOutlinedIcon />} sx={{ textTransform: 'none', whiteSpace: 'nowrap', flexShrink: 0, ...(compact && { minHeight: TOUCH }) }}>
        {label}
        <Box aria-hidden sx={{ display: 'flex', ml: 1 }}>
          {colors.slice(0, 5).map(([name]) => <Box key={name} sx={{ width: 14, height: 14, borderRadius: '50%', bgcolor: s[name] as string, border: 1, borderColor: 'divider', ml: -0.5 }} />)}
        </Box>
        {newer && <Box component="span" sx={{ ml: 1, color: 'primary.main' }}>New colours</Box>}
      </Button>
      <Popover open={!!anchor} anchorEl={anchor} onClose={() => setAnchor(null)} anchorOrigin={{ vertical: 'bottom', horizontal: 'right' }} transformOrigin={{ vertical: 'top', horizontal: 'right' }}
        slotProps={{ paper: { role: 'dialog', 'aria-label': label, sx: { width: 340, maxWidth: 'calc(100vw - 32px)', p: 2 } } }}>
        <Stack sx={{ gap: 2 }}>
          <Box>
            <TextField select size="small" fullWidth label="Use a theme you made" value={source ? source.id : ''} disabled={!themes?.length} onChange={(e) => choose(e.target.value)}
              helperText={helper(now.from, !!source)} slotProps={{ select: { displayEmpty: true }, inputLabel: { shrink: true } }}>
              <MenuItem value="">{now.from.id && !source ? now.from.title || 'Another theme' : 'None: my own colours'}</MenuItem>
              {themes?.map((t) => (
                <MenuItem key={t.id} value={t.id}>
                  <Box aria-hidden sx={{ display: 'inline-flex', mr: 1.5, verticalAlign: 'middle' }}>
                    {[t.tokens.background, t.tokens.surface, t.tokens.accent].map((c, i) => <Box key={i} sx={{ width: 14, height: 14, bgcolor: c, border: 1, borderColor: 'divider' }} />)}
                  </Box>
                  {t.title}
                </MenuItem>
              ))}
            </TextField>
            {themes?.length === 0 && editor && registry && (
              <Button size="small" onClick={() => {
                setAnchor(null)
                editor.open(registry, undefined)
              }}>
                Make a theme
              </Button>
            )}
            {newer && (
              <Alert severity="info" sx={{ mt: 1 }} action={<Button size="small" color="inherit" onClick={() => change({ theme: newer, from: copyOf(source) })}>Use them</Button>}>
                {source.title} has new colours.
              </Alert>
            )}
          </Box>
          <Part title={colors.length > 1 ? 'Colours' : undefined}>
            {colors.map(([name, title]) => (
              <ColorRow key={name} label={title} value={s[name] as string} hard={hardToRead(theme, kind, name)}
                onDraft={(c) => setDraft(c === undefined ? undefined : { over, name, value: c })} onCommit={(c) => set(name, c)}
                onFix={fixColor(theme, kind, name) ? () => set(name, fixColor(theme, kind, name)) : undefined} />
            ))}
            {hard.length > 0 && <Typography variant="caption" sx={{ color: 'text.secondary' }}>{kind === 'document' ? 'It is printed on white paper.' : 'Your visitors have to read these words.'}</Typography>}
          </Part>
          {fonts && (
            <Part title="Shape and letters">
              <TextField select size="small" fullWidth label="Font" value={font} onChange={(e) => set('font', e.target.value)} sx={{ mb: 1.5 }}
                helperText={kind === 'form' ? undefined : 'A visitor whose computer lacks a font sees the nearest one it has.'}>
                {!fonts.some((f) => f.value === font) && <MenuItem value={font}>{font === lookKinds[kind].defaults.font ? 'As it comes' : font.split(',')[0].replace(/['"]/g, '')}</MenuItem>}
                {fonts.map((f) => <MenuItem key={f.value} value={f.value}>{f.title}</MenuItem>)}
              </TextField>
              <Typography variant="body2" id="page-look-corners">Corners, {s.radius as number} px</Typography>
              <Slider size="small" aria-labelledby="page-look-corners" min={kind === 'form' ? 0 : 1} max={maxRadius} value={s.radius as number}
                onChange={(_, v) => setDraft({ over, name: 'radius', value: v })} onChangeCommitted={(_, v) => set('radius', v)} />
            </Part>
          )}
        </Stack>
      </Popover>
    </>
  )
}

function helper(from: LookFrom, there: boolean): string | undefined {
  if (!from.id) return undefined
  return there ? 'It keeps these colours when the theme changes, until you ask for the new ones' : `Copied from ${from.title || 'a theme'}, which is not yours to see`
}

function Part({ title, children }: { title?: string; children: ReactNode }) {
  return (
    <Box role="group" aria-label={title}>
      {title && <Typography variant="subtitle2" sx={{ mb: 0.5 }}>{title}</Typography>}
      {children}
    </Box>
  )
}
