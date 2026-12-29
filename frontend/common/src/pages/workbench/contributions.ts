import AdminPanelSettingsIcon from '@mui/icons-material/AdminPanelSettings'
import AppsIcon from '@mui/icons-material/Apps'
import LibraryBooksIcon from '@mui/icons-material/LibraryBooks'
import SmartToyIcon from '@mui/icons-material/SmartToy'
import { extensions } from '../../workbench/extensions/index.ts'
import { menuSections } from '../../workbench/points.ts'

// The main menu's sections, after Favorites; an app adds its own between
const source = 'workbench'
extensions.contribute(menuSections, { id: 'Apps', source, order: 100, icon: AppsIcon })
extensions.contribute(menuSections, { id: 'Files and Notes', source, order: 200, icon: LibraryBooksIcon })
extensions.contribute(menuSections, { id: 'AI Assistant', source, order: 300, icon: SmartToyIcon })
extensions.contribute(menuSections, { id: 'Administration', source, order: 900, icon: AdminPanelSettingsIcon })
