import ApartmentIcon from '@mui/icons-material/Apartment'
import StorefrontIcon from '@mui/icons-material/Storefront'
import { lazy } from 'react'
import { AppCatalogObject } from './AppCatalogObject.ts'
import { TenantsObject } from './TenantsObject.ts'
import { extensions } from '../../workbench/extensions/index.ts'
import { commands, editors, sideBarItems, subjectOpeners } from '../../workbench/points.ts'
import { showApplications } from './showApplications.ts'
import { canIn } from '../../session/permissions.ts'

extensions.contribute(editors, {
  id: 'tenants',
  source: 'identity',
  name: 'Tenants',
  component: lazy(() => import('./TenantsEditor.tsx')),
})

extensions.contribute(commands, {
  id: 'open-tenants',
  source: 'identity',
  order: 510,
  title: 'Tenants',
  icon: ApartmentIcon,
  section: 'Administration',
  when: (ctx) => canIn(ctx, 'tenant.list', 'app') || canIn(ctx, 'tenant.addMember'),
  run: ({ registry }) => registry.edit(new TenantsObject()),
})

extensions.contribute(editors, {
  id: 'app-catalog',
  source: 'identity',
  name: 'Application catalog',
  component: lazy(() => import('./AppCatalogEditor.tsx')),
})

extensions.contribute(commands, {
  id: 'open-app-catalog',
  source: 'identity',
  order: 515,
  title: 'Application catalog',
  icon: StorefrontIcon,
  section: 'Administration',
  when: (ctx) => canIn(ctx, 'appCatalog.offer', 'app'),
  run: ({ registry }) => registry.edit(new AppCatalogObject()),
})

extensions.contribute(sideBarItems, {
  id: 'tenants.trial',
  source: 'identity',
  component: lazy(() => import('./TrialChip.tsx')),
})

// workbench:tenantApps/<tenant>: a tenant's applications, where a
// subscription is renewed (forge 88j-3)
extensions.contribute(subjectOpeners, {
  id: 'tenantApps',
  source: 'identity',
  open: (registry, id) => {
    showApplications(id)
    registry.edit(new TenantsObject())
  },
})
