import { Chip, FormControlLabel, Slider, Stack, Switch, Typography } from '@mui/material'
import { useSetting } from '../settings/configStore.ts'

// A named position of the dials, from Settings (chat.context.presets)
interface Preset {
  id: string
  title: string
  lexicalSemantic: number
  chronicleLibrary: number
  topK: number
}

const axisMarks = Array.from({ length: 11 }, (_, i) => ({ value: i - 5 }))

function Dial({
  label,
  left,
  right,
  value,
  onChange,
  disabled,
}: {
  label: string
  left: string
  right: string
  value: number
  onChange: (value: number) => void
  disabled: boolean
}) {
  return (
    <Stack>
      <Typography variant="caption">
        {label}
      </Typography>
      <Slider
        size="small"
        min={-5}
        max={5}
        step={1}
        marks={axisMarks}
        value={value}
        disabled={disabled}
        track={false}
        valueLabelDisplay="auto"
        onChange={(_, v) => onChange(v as number)}
        aria-label={label}
        getAriaValueText={(v) => (v === 0 ? 'neutral' : v < 0 ? `${-v} towards ${left}` : `${v} towards ${right}`)}
      />
      <Stack direction="row" sx={{ justifyContent: 'space-between', mt: -1 }}>
        <Typography variant="caption" color="text.secondary">
          {left}
        </Typography>
        <Typography variant="caption" color="text.secondary">
          {right}
        </Typography>
      </Stack>
    </Stack>
  )
}

// How a search is made: what RAG Search and a connected program's settings share
export interface SearchDialsValue {
  preset?: string
  lexicalSemantic?: number
  chronicleLibrary?: number
  topK?: number
  sources?: Record<string, boolean>
}

// The preset chips, the two dials (documentation/ContextRetrieval.md), Top-K,
// the most segments given, and a switch per source.
export function SearchDials<V extends SearchDialsValue>({
  value,
  onChange,
  disabled = false,
  most = 50,
  web = false,
}: {
  value: V
  onChange: (value: V) => void
  disabled?: boolean
  most?: number
  web?: boolean
}) {
  const presets = useSetting<Preset[]>('chat.context.presets', 'presets', 'user') ?? []
  const lexical = Number(value.lexicalSemantic ?? 0)
  const balance = Number(value.chronicleLibrary ?? 0)
  const topK = Math.min(Number(value.topK ?? 8), most)
  const sources = value.sources ?? {}
  const preset = presets.find((p) => p.id === value.preset)
  // Moving a dial makes it Custom
  const set = (patch: SearchDialsValue) => onChange({ ...value, preset: '', ...patch })

  return (
    <Stack spacing={1}>
      <Stack direction="row" sx={{ flexWrap: 'wrap', gap: 0.5 }}>
        {presets.map((p) => (
          <Chip
            key={p.id}
            size="small"
            label={p.title}
            disabled={disabled}
            color={preset?.id === p.id ? 'primary' : 'default'}
            variant={preset?.id === p.id ? 'filled' : 'outlined'}
            onClick={() => onChange({ ...value, preset: p.id, lexicalSemantic: p.lexicalSemantic, chronicleLibrary: p.chronicleLibrary, topK: Math.min(p.topK, most) })}
          />
        ))}
        <Chip size="small" label="Custom" disabled={disabled} variant={preset ? 'outlined' : 'filled'} color={preset ? 'default' : 'primary'} />
      </Stack>
      <Dial label="Lexical ↔ Semantic" left="Exact keywords" right="Meaning" value={lexical} disabled={disabled} onChange={(v) => set({ lexicalSemantic: v })} />
      <Dial label="Chronicles ↔ Library" left="Memory" right="Libraries" value={balance} disabled={disabled} onChange={(v) => set({ chronicleLibrary: v })} />
      <Stack>
        <Typography variant="caption">
          Segments: {topK}
        </Typography>
        <Slider
          size="small"
          min={1}
          max={most}
          value={topK}
          disabled={disabled}
          onChange={(_, v) => set({ topK: v as number })}
          aria-label="Segments"
        />
      </Stack>
      <Stack direction="row" sx={{ flexWrap: 'wrap' }}>
        {(
          [
            ['library', 'Libraries', true],
            ['chronicle', 'Chronicles', true],
            ['records', 'Records', false],
            ...(web ? [['web', 'Web', false] as const] : []),
          ] as const
        ).map(([id, label, byDefault]) => (
          <FormControlLabel
            key={id}
            control={
              <Switch
                size="small"
                checked={sources[id] ?? byDefault}
                disabled={disabled}
                onChange={(_, on) => onChange({ ...value, sources: { ...sources, [id]: on } })}
              />
            }
            label={label}
          />
        ))}
      </Stack>
    </Stack>
  )
}
