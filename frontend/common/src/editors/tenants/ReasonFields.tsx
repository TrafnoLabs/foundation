import { FormControl, FormControlLabel, FormLabel, Radio, RadioGroup, TextField } from '@mui/material'
import type { Why } from './reason.ts'
import { reasons } from './subscriptionText.ts'

// Why somebody cancels, which they need not say
function ReasonFields({ why, onChange }: { why: Why; onChange: (why: Why) => void }) {
  return (
    <>
      <FormControl>
        <FormLabel>Would you tell us why? (optional)</FormLabel>
        <RadioGroup value={why.reason} onChange={(e) => onChange({ ...why, reason: e.target.value })}>
          {reasons.map((r) => (
            <FormControlLabel key={r.id} value={r.id} control={<Radio size="small" />} label={r.label} />
          ))}
        </RadioGroup>
      </FormControl>
      <TextField label="Anything else?" size="small" multiline maxRows={4} value={why.text} onChange={(e) => onChange({ ...why, text: e.target.value })} slotProps={{ htmlInput: { maxLength: 500 } }} />
    </>
  )
}

export default ReasonFields
