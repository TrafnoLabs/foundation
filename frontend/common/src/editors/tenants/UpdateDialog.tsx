import { useEffect, useState } from 'react'
import { Alert, Box, Button, ButtonBase, Chip, CircularProgress, Dialog, DialogActions, DialogContent, DialogTitle, Radio, Stack, Typography } from '@mui/material'
import { AppCatalog, type ChangeGroup, type TenantApp, type UpdateClash, type UpdatePick, type UpdateReview } from '../../services/AppCatalog.ts'
import type { TenantSummary } from '../../services/Tenants.ts'

const keyOf = (c: UpdateClash) => `${c.app}/${c.type}/${c.id}/${c.path}`

// What changed, part by part
function Changes({ title, groups, label }: { title: string; groups: ChangeGroup[]; label: string }) {
  if (!groups.length) return null
  return (
    <Box component="section" aria-label={label}>
      <Typography variant="subtitle2">{title}</Typography>
      {groups.map((g) => (
        <Box key={`${g.type}/${g.id}`} sx={{ mt: 1 }}>
          <Stack direction="row" spacing={1} sx={{ alignItems: 'center', flexWrap: 'wrap' }}>
            <Typography variant="body2" sx={{ fontWeight: 600 }}>
              {g.part}
            </Typography>
            {g.waiting && <Chip size="small" variant="outlined" label="Not published yet: comes into use now" />}
          </Stack>
          <Box component="ul" sx={{ m: 0, pl: 2.5 }}>
            {g.lines.map((line, i) => (
              <Typography key={i} component="li" variant="body2" color="text.secondary" sx={{ overflowWrap: 'anywhere' }}>
                {line}
              </Typography>
            ))}
            {g.more > 0 && (
              <Typography component="li" variant="body2" color="text.secondary">
                and {g.more} more
              </Typography>
            )}
          </Box>
        </Box>
      ))}
    </Box>
  )
}

// One thing both changed: the two side by side, one of which stays
function Clash({ clash, yours, onPick }: { clash: UpdateClash; yours?: boolean; onPick: (yours: boolean) => void }) {
  const side = (mine: boolean, title: string, value: string) => (
    <ButtonBase
      role="radio"
      aria-checked={yours === mine}
      aria-label={`${title}: ${value}`}
      onClick={() => onPick(mine)}
      sx={{ flex: '1 1 0', minWidth: 0, minHeight: 44, p: 1, justifyContent: 'flex-start', alignItems: 'flex-start', textAlign: 'left', border: 1, borderColor: yours === mine ? 'primary.main' : 'divider', borderRadius: 1 }}
    >
      <Radio size="small" checked={yours === mine} tabIndex={-1} sx={{ p: 0, mr: 1 }} slotProps={{ input: { 'aria-hidden': true, tabIndex: -1 } }} />
      <Box sx={{ minWidth: 0 }}>
        <Typography variant="caption" color="text.secondary">
          {title}
        </Typography>
        <Typography variant="body2" sx={{ overflowWrap: 'anywhere' }}>
          {value}
        </Typography>
      </Box>
    </ButtonBase>
  )
  return (
    <Box>
      <Typography variant="body2" sx={{ overflowWrap: 'anywhere' }}>
        <b>{clash.part}</b>: {clash.what}
        {clash.before && (
          <Typography component="span" variant="body2" color="text.secondary">
            {' '}
            (it was {clash.before})
          </Typography>
        )}
      </Typography>
      <Stack role="radiogroup" aria-label={`${clash.part}: ${clash.what}`} direction={{ xs: 'column', sm: 'row' }} spacing={1} sx={{ mt: 0.5 }}>
        {side(true, 'Yours', clash.yours)}
        {side(false, 'New version', clash.theirs)}
      </Stack>
    </Box>
  )
}

interface Props {
  app: TenantApp
  tenant: TenantSummary
  reset: boolean // back to the deployment's version, rather than an update that keeps the tenant's changes
  onClose: () => void
  onRun: (picks: UpdatePick[]) => void
}

// An update as it would be, before it is made (forge 97a-1): what the
// tenant changed, which is kept, what is new, and, where both changed one
// thing, which of the two stays. A reset says what goes.
function UpdateDialog({ app, tenant, reset, onClose, onRun }: Props) {
  const [reviews, setReviews] = useState<UpdateReview[]>()
  const [failed, setFailed] = useState<string>()
  const [picked, setPicked] = useState<Record<string, boolean>>({})

  useEffect(() => {
    let live = true
    AppCatalog.reviewUpdate(app.app, tenant.id).then(
      (r) => live && setReviews(r.apps),
      (err: Error) => live && setFailed(err.message),
    )
    return () => {
      live = false
    }
  }, [app.app, tenant.id])

  const yours = (reviews ?? []).flatMap((r) => r.yours)
  const fresh = (reviews ?? []).flatMap((r) => r.new)
  const clashes = (reviews ?? []).flatMap((r) => r.clashes)
  const left = clashes.filter((c) => picked[keyOf(c)] === undefined).length
  const verb = reset ? 'Reset' : 'Update'
  return (
    <Dialog open onClose={onClose} maxWidth="sm" fullWidth>
      <DialogTitle>
        {verb} {app.name} in {tenant.name}?
      </DialogTitle>
      <DialogContent>
        <Stack spacing={2}>
          {failed && <Alert severity="error">{failed}</Alert>}
          {!reviews && !failed && (
            <Stack direction="row" spacing={1} sx={{ alignItems: 'center' }}>
              <CircularProgress size={20} aria-label="Comparing" />
              <Typography variant="body2">Comparing the new version with yours…</Typography>
            </Stack>
          )}
          {reviews && reset && (
            <>
              <Alert severity={yours.length ? 'warning' : 'info'}>
                {yours.length ? 'What was changed here goes, and the application is as it comes. ' : 'Nothing was changed here. '}
                Its records are kept.
              </Alert>
              <Changes title="What goes" label="What goes" groups={yours} />
            </>
          )}
          {reviews && !reset && (
            <>
              {yours.length > 0 || clashes.length > 0 ? (
                <Alert severity="success">Your changes are kept, and so are its records.</Alert>
              ) : (
                <Typography variant="body2">Takes the application to the newest version. Its records are kept.</Typography>
              )}
              {clashes.length > 0 && (
                <Stack component="section" aria-label="To choose" spacing={1.5}>
                  <Typography variant="subtitle2">You and the new version both changed {clashes.length === 1 ? 'this' : 'these'}. Which stays?</Typography>
                  {clashes.map((c) => (
                    <Clash key={keyOf(c)} clash={c} yours={picked[keyOf(c)]} onPick={(mine) => setPicked((p) => ({ ...p, [keyOf(c)]: mine }))} />
                  ))}
                </Stack>
              )}
              <Changes title="Yours, kept" label="Yours, kept" groups={yours} />
              <Changes title="New in this version" label="New in this version" groups={fresh} />
            </>
          )}
        </Stack>
      </DialogContent>
      <DialogActions>
        {!reset && left > 0 && (
          <Typography variant="body2" color="text.secondary" sx={{ mr: 'auto', pl: 2 }}>
            {left} left to choose
          </Typography>
        )}
        <Button onClick={onClose}>Cancel</Button>
        <Button
          variant="contained"
          color={reset ? 'error' : 'primary'}
          disabled={!reviews || (!reset && left > 0)}
          onClick={() => onRun(clashes.map((c) => ({ app: c.app, type: c.type, id: c.id, path: c.path, yours: picked[keyOf(c)] })))}
        >
          {verb}
        </Button>
      </DialogActions>
    </Dialog>
  )
}

export default UpdateDialog
