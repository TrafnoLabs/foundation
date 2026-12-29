import { Alert, Box, Button, IconButton, LinearProgress, Stack, Tooltip, Typography } from '@mui/material'
import CloseIcon from '@mui/icons-material/Close'
import { sizeText } from '../../ui/renderers/doc/attachments.ts'
import type { Adding, useAddingFiles } from './useAddingFiles.ts'

// The files on their way into the Volume, each with its progress, what to do
// about a name that is taken, or why it was not taken
function AddingFiles({ adding }: { adding: ReturnType<typeof useAddingFiles> }) {
  if (adding.items.length === 0) return null
  return (
    <Stack role="region" aria-label="Files being added" sx={{ borderTop: 1, borderColor: 'divider', p: 1, gap: 1, maxHeight: '40%', overflow: 'auto' }}>
      {adding.items.map((item) => (
        <Row key={item.key} item={item} adding={adding} />
      ))}
    </Stack>
  )
}

function Row({ item, adding }: { item: Adding; adding: ReturnType<typeof useAddingFiles> }) {
  const { key, file, state } = item
  const close = (title: string) => (
    <Tooltip title={title}>
      <IconButton size="small" aria-label={`${title}: ${file.name}`} onClick={() => adding.stop(key)}>
        <CloseIcon fontSize="small" />
      </IconButton>
    </Tooltip>
  )
  if (state === 'failed')
    return (
      <Alert severity="error" action={<>{item.again && <Button color="inherit" size="small" onClick={() => adding.retry(key)}>Try again</Button>}{close('Close')}</>}>
        <strong>{file.name}</strong>: {item.error}
      </Alert>
    )
  if (state === 'asking')
    return (
      <Alert severity="info" sx={{ '& .MuiAlert-message': { flexGrow: 1 } }}>
        <Typography variant="body2">
          There is already a <strong>{file.name}</strong> here.
        </Typography>
        <Stack direction="row" sx={{ gap: 1, mt: 1, flexWrap: 'wrap' }}>
          <Button size="small" variant="outlined" color="inherit" onClick={() => adding.answer(key, 'keepBoth')}>Keep both</Button>
          <Button size="small" variant="outlined" color="inherit" onClick={() => adding.answer(key, 'replace')}>Replace it</Button>
          <Button size="small" color="inherit" onClick={() => adding.stop(key)}>Skip</Button>
        </Stack>
      </Alert>
    )
  return (
    <Stack direction="row" sx={{ alignItems: 'center', gap: 1 }}>
      <Box sx={{ flexGrow: 1, minWidth: 0 }}>
        <Typography variant="body2" noWrap>
          {file.name}{' '}
          <Typography component="span" variant="caption" color="text.secondary">
            {sizeText(file.size)}{state === 'waiting' ? ', waiting' : item.sent ? ', putting it in the Library' : ''}
          </Typography>
        </Typography>
        <LinearProgress variant={state === 'waiting' || item.done > 0 ? 'determinate' : 'indeterminate'} value={item.done * 100} aria-label={`Adding ${file.name}`} />
      </Box>
      {close('Stop')}
    </Stack>
  )
}

export default AddingFiles
