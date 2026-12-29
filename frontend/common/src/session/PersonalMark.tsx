// The mark of a personal tenant (forge 79a-1), wherever a tenant is chosen or
// named, so that nobody types a private thing into a business.
import { Chip } from '@mui/material'
import HomeIcon from '@mui/icons-material/HomeOutlined'

export function PersonalMark() {
  return <Chip size="small" variant="outlined" icon={<HomeIcon />} label="Personal" sx={{ height: 20, flexShrink: 0 }} />
}
