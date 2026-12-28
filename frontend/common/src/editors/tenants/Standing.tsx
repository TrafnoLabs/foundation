// How a subscription stands, as a chip (forge 88j-2).

import { Chip } from '@mui/material'
import type { Paid } from '../../services/AppCatalog.ts'
import { stampText } from '../../time/format.ts'

function Standing({ paid, status, zone }: { paid: Paid; status: string; zone?: string }) {
  const until = stampText(paid.until, 'date', { zone })
  switch (paid.standing) {
    case 'paid':
      return <Chip size="small" color="success" variant="outlined" label={paid.ends ? `Ends ${until}` : until ? `Paid until ${until}` : 'Paid'} />
    case 'grace':
      return <Chip size="small" color="warning" variant="outlined" label={`Not paid, works until ${until}`} />
    case 'stopped':
      return <Chip size="small" color="error" variant="outlined" label={`Stopped ${until}`} />
    default:
      return <Chip size="small" variant="outlined" label={status || 'Not paid yet'} />
  }
}

export default Standing
