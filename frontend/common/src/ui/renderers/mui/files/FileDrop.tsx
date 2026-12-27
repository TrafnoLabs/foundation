// mui.fileDrop (forge 55h-1): files dropped, chosen or photographed, each
// uploaded and then sent on its own.

import { useCallback, useRef, useState, type DragEvent } from 'react'
import { Alert, Box, Button, IconButton, LinearProgress, Stack, Tooltip, Typography } from '@mui/material'
import CloseIcon from '@mui/icons-material/Close'
import PhotoCameraIcon from '@mui/icons-material/PhotoCamera'
import RefreshIcon from '@mui/icons-material/Refresh'
import UploadFileIcon from '@mui/icons-material/UploadFile'
import { Records } from '../../../../services/Records.ts'
import type { RendererProps } from '../../../points.ts'
import { TOUCH, useCompact } from '../../../compact.ts'
import { redraw } from '../../doc/useAttachments.ts'
import { sort } from './fileKinds.ts'

interface Item {
  key: number
  file: File
  error?: string
  done?: number // 0 to 1 while a large file is on its way
}

export default function FileDrop(p: RendererProps) {
  const compact = useCompact()
  const picker = useRef<HTMLInputElement>(null)
  const camera = useRef<HTMLInputElement>(null)
  const next = useRef(1)
  const [items, setItems] = useState<Item[]>([])
  const [refused, setRefused] = useState('')
  const [over, setOver] = useState(false)
  const entity = String(p.props.entity ?? '')
  const accept = Array.isArray(p.props.accept) ? p.props.accept.map(String) : []
  const multiple = p.props.multiple !== false
  const disabled = !!p.props.disabled
  const original = p.props.original === true
  // an upload that ends after the page was drawn again goes to its handler as it is now
  const emit = useRef(p.emit)
  emit.current = p.emit

  const drop = useCallback((key: number) => setItems((all) => all.filter((i) => i.key !== key)), [])
  const upload = useCallback(async (item: Item) => {
    setItems((all) => all.map((i) => (i.key === item.key ? { ...i, error: undefined, done: undefined } : i)))
    try {
      const { file } = await Records.upload(entity, original ? item.file : await redraw(item.file), (done) => setItems((all) => all.map((i) => (i.key === item.key ? { ...i, done } : i))))
      drop(item.key)
      if (file) emit.current('upload', { file })
    } catch (err) {
      setItems((all) => all.map((i) => (i.key === item.key ? { ...i, error: (err as Error).message || 'The upload failed.' } : i)))
    }
  }, [drop, entity, original])

  const add = async (picked: File[]) => {
    if (disabled || picked.length === 0) return
    const taken = sort(picked, accept, multiple)
    setRefused(taken.refused)
    const added = taken.files.map((file): Item => ({ key: next.current++, file }))
    setItems((all) => [...all, ...added])
    // one after another: twenty phone photos drawn at once run a phone out of memory
    for (const i of added) await upload(i)
  }
  const files = (e: DragEvent) => Array.from(e.dataTransfer.types).includes('Files')
  const button = compact ? { minHeight: TOUCH } : undefined
  const offersCamera = compact && p.props.camera === true
  return (
    <Stack spacing={1} sx={p.props.sx as object}>
      <Box
        onDragOver={(e) => { if (files(e)) { e.preventDefault(); setOver(!disabled) } }}
        onDragLeave={(e) => { if (!e.currentTarget.contains(e.relatedTarget as Node | null)) setOver(false) }}
        onDrop={(e) => { if (files(e)) { e.preventDefault(); setOver(false); void add(Array.from(e.dataTransfer.files)) } }}
        sx={{ border: 1, borderStyle: 'dashed', borderColor: over ? 'primary.main' : 'divider', bgcolor: over ? 'action.hover' : undefined, borderRadius: 1, p: 2 }}>
        <input ref={picker} type="file" hidden multiple={multiple} accept={accept.join(',')} aria-label={String(p.props.label ?? 'Files')} disabled={disabled}
          onChange={(e) => { const f = Array.from(e.target.files ?? []); e.target.value = ''; void add(f) }} />
        {offersCamera && (
          <input ref={camera} type="file" hidden accept="image/jpeg,image/png,image/webp" capture="environment" aria-label="Take a photo" disabled={disabled}
            onChange={(e) => { const f = Array.from(e.target.files ?? []); e.target.value = ''; void add(f) }} />
        )}
        <Stack direction={compact ? 'column' : 'row'} spacing={compact ? 1 : 2} sx={{ alignItems: compact ? 'stretch' : 'center' }}>
          {!compact && (
            <Box sx={{ flex: 1, minWidth: 0 }}>
              <Typography variant="body1">{String(p.props.label ?? 'Drop files here')}</Typography>
              {!!p.props.hint && <Typography variant="caption" color="text.secondary">{String(p.props.hint)}</Typography>}
            </Box>
          )}
          {offersCamera && <Button variant="contained" startIcon={<PhotoCameraIcon />} disabled={disabled} sx={button} onClick={() => camera.current?.click()}>Take a photo</Button>}
          <Button variant="outlined" startIcon={<UploadFileIcon />} disabled={disabled} sx={button} onClick={() => picker.current?.click()}>{multiple ? 'Choose files' : 'Choose a file'}</Button>
          {compact && !!p.props.hint && <Typography variant="caption" color="text.secondary">{String(p.props.hint)}</Typography>}
        </Stack>
      </Box>
      {items.map((i) => (
        <Stack key={i.key} direction="row" spacing={1} sx={{ alignItems: 'center' }}>
          <Box sx={{ flex: 1, minWidth: 0 }}>
            <Typography variant="body2" noWrap>{i.file.name}</Typography>
            {i.error
              ? <Typography variant="caption" color="error" role="alert">{i.error}</Typography>
              : <LinearProgress aria-label={`Uploading ${i.file.name}`} variant={i.done === undefined ? 'indeterminate' : 'determinate'} value={(i.done ?? 0) * 100} />}
          </Box>
          {i.error && (
            <>
              <Tooltip title="Try again"><IconButton size="small" aria-label={`Try ${i.file.name} again`} sx={button} onClick={() => void upload(i)}><RefreshIcon fontSize="small" /></IconButton></Tooltip>
              <Tooltip title="Leave it out"><IconButton size="small" aria-label={`Leave out ${i.file.name}`} sx={button} onClick={() => drop(i.key)}><CloseIcon fontSize="small" /></IconButton></Tooltip>
            </>
          )}
        </Stack>
      ))}
      {refused && <Alert severity="warning" onClose={() => setRefused('')}>{refused}</Alert>}
    </Stack>
  )
}
