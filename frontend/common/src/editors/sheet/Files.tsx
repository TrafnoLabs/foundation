// The button for files (forge 80a-4): the workbook as an Excel file, a sheet
// as a .csv, and either brought in; and what is said once one was.

import { useRef, useState } from 'react'
import { Alert, Box, Button, CircularProgress, Dialog, DialogActions, DialogContent, DialogContentText, DialogTitle, Divider, IconButton, ListItemText, Menu, MenuItem, Snackbar, Tooltip, Typography } from '@mui/material'
import ImportExportIcon from '@mui/icons-material/ImportExport'
import { chartsOf } from '../../sheets/charts.ts'
import type { SheetController } from '../../sheets/controller.ts'
import { Sheets } from '../../services/Sheets.ts'
import { said } from '../../sheets/left.ts'
import { TOUCH, useCompact } from '../../ui/compact.ts'
import { accepts, downloadCsv, downloadExcel } from './files.ts'
import type { SheetFiles } from './useSheetFiles.ts'

export function FilesButton({ c, files, name }: { c: SheetController; files: SheetFiles; name: string }) {
  const compact = useCompact()
  const picker = useRef<HTMLInputElement>(null)
  const [at, setAt] = useState<HTMLElement>()
  const excel = Sheets.excel()
  const kinds = excel ? 'Excel and .csv files' : '.csv files'
  const charts = !!at && c.w.sheetIds().some((s) => chartsOf(c.w, s).length)
  const item = (text: string, f: () => void, more?: string) => (
    <MenuItem dense={!compact} onClick={() => {
      setAt(undefined)
      f()
    }}><ListItemText secondary={more}>{text}</ListItemText></MenuItem>
  )
  const sheet = () => {
    c.commit()
    return c.sheet
  }
  return (
    <>
      <Tooltip title={kinds}>
        <span>
          <IconButton size="small" aria-label={kinds} aria-haspopup="menu" data-guide="sheet.files" disabled={files.busy} onMouseDown={(e) => e.preventDefault()} onClick={(e) => setAt(e.currentTarget)}
            sx={{ borderRadius: 1, ...(compact ? { width: TOUCH, height: TOUCH } : {}) }}>
            {files.busy ? <CircularProgress size={18} /> : <ImportExportIcon fontSize="small" />}
          </IconButton>
        </span>
      </Tooltip>
      <input ref={picker} type="file" hidden accept={accepts} aria-label="Excel or .csv file" onChange={(e) => {
        const file = e.target.files?.[0]
        e.target.value = ''
        files.bring(file)
      }} />
      <Menu open={!!at} anchorEl={at} onClose={() => setAt(undefined)}>
        {excel && item('Download as an Excel file', () => files.run(() => {
          sheet()
          return downloadExcel(c.w, name)
        }), charts ? 'Without the charts' : undefined)}
        {item('Download this sheet as .csv', () => files.run(() => downloadCsv(c.w, sheet(), name)))}
        {!c.readOnly && <Divider />}
        {!c.readOnly && item(excel ? 'Add an Excel or .csv file…' : 'Add a .csv file…', () => picker.current?.click())}
      </Menu>
    </>
  )
}

export function FilesTold({ files }: { files: SheetFiles }) {
  return (
    <>
      {files.over && (
        <Box sx={{ position: 'absolute', inset: 0, zIndex: 8, display: 'grid', placeItems: 'center', border: 2, borderStyle: 'dashed', borderColor: 'primary.main', bgcolor: 'action.hover', pointerEvents: 'none' }}>
          <Typography sx={{ bgcolor: 'background.paper', px: 2, py: 1, borderRadius: 1, boxShadow: 3 }}>Drop an Excel or .csv file to add its sheets</Typography>
        </Box>
      )}
      <Snackbar open={files.failed} anchorOrigin={{ vertical: 'bottom', horizontal: 'center' }} sx={{ position: 'absolute', bottom: 80 }} onClose={(_, why) => why !== 'clickaway' && files.close()}>
        <Alert severity="error" onClose={files.close}>{files.problem}</Alert>
      </Snackbar>
      <Dialog open={files.told} onClose={files.close} maxWidth="sm" fullWidth>
        <DialogTitle>Not everything in the file came through</DialogTitle>
        <DialogContent>
          <DialogContentText>The cells and their formulas are here, but for these:</DialogContentText>
          <Box component="ul" sx={{ pl: 2.5, mb: 0 }}>
            {said(files.left).map((s) => (
              <Box component="li" key={s.what} sx={{ mb: 1 }}>
                <Typography variant="body2">{s.what}</Typography>
                {s.where.map((x) => <Typography key={x} variant="caption" color="text.secondary" component="div" sx={{ overflowWrap: 'anywhere' }}>{x}</Typography>)}
              </Box>
            ))}
          </Box>
        </DialogContent>
        <DialogActions><Button autoFocus onClick={files.close}>OK</Button></DialogActions>
      </Dialog>
    </>
  )
}
