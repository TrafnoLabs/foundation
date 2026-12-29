import { lazy } from 'react'
import { extensions } from '../workbench/extensions/index.ts'
import { overlays } from '../workbench/points.ts'

extensions.contribute(overlays, { id: 'copyTo', source: 'copyto', component: lazy(() => import('./CopyTo.tsx')) })
