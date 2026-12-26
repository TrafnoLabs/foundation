// The workbench.textAction contributions as small icon buttons (forge
// 73b-1), beside a chat reply's Copy and in a document's toolbar. Nothing
// is drawn outside a workbench, where there is no registry to act on.

import { IconButton, Tooltip } from '@mui/material'
import { useSession } from '../session/session.ts'
import { useCan } from '../session/permissions.ts'
import { currentRegistry } from './currentRegistry.ts'
import { useContributions } from './extensions/index.ts'
import { textActions, type PickedText } from './points.ts'

export interface TextActionButtonsProps {
  pick: () => PickedText // read when pressed
  quiet?: boolean // paler, as a reply's buttons are
}

export function TextActionButtons({ pick, quiet }: TextActionButtonsProps) {
  const { account } = useSession()
  const can = useCan()
  const actions = useContributions(textActions, { can, tenantId: account?.tenantId })
  const registry = currentRegistry()
  if (!registry) return null
  return actions.map((a) => {
    const Icon = a.icon
    return (
      <Tooltip key={a.id} title={a.title}>
        {/* keeping the press from taking the focus keeps what is selected */}
        <IconButton size="small" aria-label={a.title} onMouseDown={(e) => e.preventDefault()} sx={quiet ? { opacity: 0.6, fontSize: 16 } : undefined}
          onClick={() => {
            const picked = pick()
            if (picked.text.trim()) a.run({ registry }, picked)
          }}>
          <Icon fontSize={quiet ? 'inherit' : 'small'} />
        </IconButton>
      </Tooltip>
    )
  })
}
