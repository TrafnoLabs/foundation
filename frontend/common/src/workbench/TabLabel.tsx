// The label of a workbench tab: layout.css cuts a long one with an ellipsis,
// and pointing at it shows all of it, wrapped, with the tab's help text
// below (forge 099-109).

import { Box, Tooltip } from '@mui/material'
import { useState } from 'react'

function TabLabel({ name, help }: { name: string; help?: string }) {
  const [cut, setCut] = useState(false)
  const more = help && help !== name ? help : undefined
  const title =
    cut || more ? (
      <>
        {cut && <Box sx={{ fontWeight: 'fontWeightMedium' }}>{name}</Box>}
        {more && <Box>{more}</Box>}
      </>
    ) : (
      ''
    )
  return (
    <Tooltip
      title={title}
      enterDelay={500}
      enterNextDelay={200}
      disableInteractive
      slotProps={{
        // above flexlayout's menu of the tabs that do not fit (3000)
        popper: { sx: { zIndex: 3001 } },
        tooltip: { sx: { maxWidth: 360, overflowWrap: 'anywhere' } },
      }}
    >
      {/* the empty title keeps the browser from showing flexlayout's own tooltip beside this one */}
      <span className="workbench-tab-label" title="" onPointerEnter={(e) => setCut(e.currentTarget.scrollWidth > e.currentTarget.clientWidth)}>
        {name}
      </span>
    </Tooltip>
  )
}

export default TabLabel
