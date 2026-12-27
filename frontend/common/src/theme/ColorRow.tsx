import { useEffect, useRef, useState } from 'react'
import { Box, Button, IconButton, InputBase, Tooltip, Typography } from '@mui/material'
import RestartAltIcon from '@mui/icons-material/RestartAlt'
import WarningAmberIcon from '@mui/icons-material/WarningAmber'

const hex = /^#?[0-9a-f]{6}$/i

interface SwatchProps {
  label: string
  value: string
  disabled?: boolean
  onDraft(color: string | undefined): void // while it is being chosen
  onCommit(color: string): void
}

// The browser's own colour picker behind a swatch. React's onChange is its
// input event, sent on every move; what is kept is its change event, sent
// once when the picker closes.
export function Swatch({ label, value, disabled, onDraft, onCommit }: SwatchProps) {
  const ref = useRef<HTMLInputElement>(null)
  const commit = useRef(onCommit)
  useEffect(() => {
    commit.current = onCommit
  })
  useEffect(() => {
    const el = ref.current
    const done = () => el && commit.current(el.value)
    el?.addEventListener('change', done)
    return () => el?.removeEventListener('change', done)
  }, [])
  return (
    <Box component="input" ref={ref} type="color" aria-label={label} value={value} disabled={disabled} onChange={(e: React.ChangeEvent<HTMLInputElement>) => onDraft(e.target.value)}
      sx={{
        appearance: 'none', width: 36, height: 28, flexShrink: 0, p: 0, border: 1, borderColor: 'text.secondary', borderRadius: 1, bgcolor: 'transparent', cursor: disabled ? 'default' : 'pointer', overflow: 'hidden',
        '&::-webkit-color-swatch-wrapper': { p: 0 }, '&::-webkit-color-swatch': { border: 'none' }, '&::-moz-color-swatch': { border: 'none' },
        '&:focus-visible': { outline: 2, outlineColor: 'primary.main', outlineOffset: 2 },
      }}
    />
  )
}

interface Props extends SwatchProps {
  // Where it is hard to read; '' when it is easy, undefined when nothing is read in it
  hard?: string
  onFix?: () => void
  derived?: boolean // an optional colour worked out from the others
  onClear?: () => void
}

// One colour: its swatch, its value to type, and whether it can be read
export function ColorRow({ hard, onFix, derived, onClear, ...swatch }: Props) {
  const { label, value, disabled, onDraft, onCommit } = swatch
  const [typed, setTyped] = useState<string>()
  const note = [derived && 'Worked out from the others', hard === '' && 'Easy to read'].filter(Boolean).join(' · ')
  const commit = () => {
    if (typed !== undefined && hex.test(typed.trim())) {
      const c = '#' + typed.trim().replace('#', '').toLowerCase()
      if (c !== value) onCommit(c)
    }
    setTyped(undefined)
  }
  return (
    <Box role="group" aria-label={label} sx={{ py: 0.5 }}>
      <Box sx={{ display: 'flex', alignItems: 'center', gap: 1 }}>
        <Swatch label={`${label}: choose a colour`} value={value} disabled={disabled} onDraft={onDraft} onCommit={onCommit} />
        <Typography variant="body2" sx={{ flex: 1, minWidth: 0 }}>{label}</Typography>
        {!derived && onClear && !disabled && (
          <Tooltip title="Work it out from the other colours">
            <IconButton size="small" aria-label={`Work out ${label}`} onClick={onClear}>
              <RestartAltIcon fontSize="small" />
            </IconButton>
          </Tooltip>
        )}
        <InputBase value={typed ?? value} disabled={disabled} inputProps={{ 'aria-label': `${label}: its value`, spellCheck: false, maxLength: 7 }}
          onChange={(e) => setTyped(e.target.value)} onBlur={commit}
          onKeyDown={(e) => {
            if (e.key === 'Enter') commit()
            if (e.key === 'Escape') setTyped(undefined)
          }}
          sx={{ width: 76, fontFamily: 'monospace', fontSize: 13, px: 0.75, border: 1, borderColor: typed !== undefined && !hex.test(typed.trim()) ? 'error.main' : 'divider', borderRadius: 1, '& input': { p: 0.25 } }}
        />
      </Box>
      {hard && (
        <Box sx={{ display: 'flex', alignItems: 'center', gap: 0.5, pl: 5.5 }}>
          <WarningAmberIcon color="warning" sx={{ fontSize: 16 }} />
          <Typography variant="caption" sx={{ flex: 1 }}>Hard to read on {hard}</Typography>
          {onFix && !disabled && <Button size="small" onClick={onFix} aria-label={`Fix ${label}`}>Fix it</Button>}
        </Box>
      )}
      {!hard && note && <Typography variant="caption" sx={{ color: 'text.secondary', pl: 5.5, display: 'block' }}>{note}</Typography>}
    </Box>
  )
}
