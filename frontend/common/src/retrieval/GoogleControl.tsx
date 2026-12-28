import { FormControlLabel, Stack, Switch, Typography } from '@mui/material'
import type { ContextControlProps } from '../editors/chat/points.ts'
import { useCan } from '../session/permissions.ts'
import { useSetting } from '../settings/configStore.ts'

// Whether a Gemini 3 model searches Google as it answers (forge 67d). The
// server's "google" context provider decides again at each message.
function GoogleControl({ value, onChange, mode }: ContextControlProps) {
  const on = useSetting<boolean>('web.search', 'google', 'user') === true
  const modes = useSetting<string[]>('web.search', 'modes', 'user') ?? []
  const allowed = useCan()('web.search')
  const why = !on
    ? 'Answers from Google are off: an administrator turns them on in Settings › Web search.'
    : !allowed
      ? 'Your roles do not let you search the web.'
      : mode && !modes.includes(mode)
        ? 'This chat mode does not search the web: choose another, such as Research.'
        : undefined
  return (
    <Stack>
      <FormControlLabel
        control={<Switch size="small" checked={value.enabled === true && !why} disabled={!!why} onChange={(_, enabled) => onChange({ ...value, enabled })} />}
        label="Answer from Google"
      />
      <Typography variant="caption" color="text.secondary">
        {why ??
          'A Gemini 3 model searches Google and answers from what it finds and this chat alone, without your Volumes, Chronicles or tools. Google’s terms let the answer be shown to you and kept in this chat, so nothing else uses it.'}
      </Typography>
    </Stack>
  )
}

export default GoogleControl
