// mui.fileDrop's and mui.fileView's renderers (forge 55h-1), in their own
// contributions so the shared renderer list is left alone
import { lazy } from 'react'
import { extensions } from '../../../../workbench/extensions/index.ts'
import { renderers } from '../../../points.ts'

extensions.contribute(renderers, { id: 'mui.fileDrop', source: 'ui', component: lazy(() => import('./FileDrop.tsx')) })
extensions.contribute(renderers, { id: 'mui.fileView', source: 'ui', component: lazy(() => import('./FileView.tsx')) })
