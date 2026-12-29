import { FormControlLabel, Stack, Switch, Typography } from '@mui/material'
import type { ContextControlProps } from '../editors/chat/points.ts'

// Whether a Gemini 3 model searches Google as it answers (forge 67d); shown
// where useMayAnswerFromGoogle allows it
function GoogleControl({ value, onChange }: ContextControlProps) {
  return (
    <Stack>
      <FormControlLabel
        control={<Switch size="small" checked={value.enabled === true} onChange={(_, enabled) => onChange({ ...value, enabled })} />}
        label="Answer from Google"
      />
      <Typography variant="caption" color="text.secondary">
        A Gemini 3 model searches Google and answers from what it finds and this chat alone, without your Libraries, Chronicles or tools. Google’s
        terms let the answer be shown to you and kept in this chat, so nothing else uses it.
      </Typography>
    </Stack>
  )
}

export default GoogleControl
