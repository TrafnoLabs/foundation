import { TextField } from '@mui/material'
import { digitsOf } from './code.ts'

// The field for an authenticator app's code (forge 88l-3): it hands the
// code over by itself at the sixth digit, and a phone or a password manager
// may fill it in.
export default function CodeField({ value, onChange, onFull, error, disabled }: {
  value: string
  onChange: (code: string) => void
  onFull: (code: string) => void
  error?: string
  disabled?: boolean
}) {
  return (
    <TextField
      label="Six-digit code"
      value={value}
      required
      autoFocus
      autoComplete="one-time-code"
      error={!!error}
      helperText={error}
      onChange={(e) => {
        const code = digitsOf(e.target.value)
        onChange(code)
        if (code.length === 6 && code !== value && !disabled) onFull(code)
      }}
      slotProps={{
        htmlInput: { inputMode: 'numeric', readOnly: disabled, style: { fontVariantNumeric: 'tabular-nums', letterSpacing: '0.2em' } },
        formHelperText: { role: error ? 'alert' : undefined },
      }}
    />
  )
}
