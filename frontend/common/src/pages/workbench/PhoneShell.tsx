// The workbench on a phone (forge 87a-3): one editor at a time, full
// screen, under a top bar whose menu button opens the main menu as a drawer and
// whose tabs menu switches between (and closes) the open editors. The
// layout's model is the same one the desktop draws, so opening an editor
// anywhere opens it here; nothing about the phone is saved in the
// workspace's layout. With nothing open, the chat opens.

import { AppBar, Box, Drawer, IconButton, ListItemText, Menu, MenuItem, Toolbar, Typography } from '@mui/material'
import MenuIcon from '@mui/icons-material/Menu'
import ChatIcon from '@mui/icons-material/ChatBubbleOutlineOutlined'
import CloseIcon from '@mui/icons-material/Close'
import TabIcon from '@mui/icons-material/Tab'
import { TabNode, TabSetNode, type Model } from 'flexlayout-react'
import { useEffect, useMemo, useState, type ReactNode } from 'react'
import { ChatObject } from '../../editors/chat/ChatObject.ts'
import { onOpenSideView } from '../../workbench/sideView.ts'
import type { OpenView } from '../../workspace/menuStore.ts'
import type { EditorRegistry } from './EditorRegistry.ts'
import MainMenu from './MainMenu.tsx'

interface Open {
  node: TabNode
  id: string
  name: string
}

// The open editor tabs and the one in front, read from the model
function readTabs(model: Model): { tabs: Open[]; front?: string } {
  const tabs: Open[] = []
  model.visitNodes((node) => {
    if (node instanceof TabNode && node.getComponent() !== 'borderTab' && node.getParent() instanceof TabSetNode) tabs.push({ node, id: node.getId(), name: node.getName() })
  })
  const active = model.getActiveTabset() ?? model.getFirstTabSet()
  return { tabs, front: active?.getSelectedNode()?.getId() ?? tabs[0]?.id }
}

function PhoneShell({ model, registry, factory }: { model: Model; registry: EditorRegistry; factory: (node: TabNode) => ReactNode }) {
  const [{ tabs, front }, setTabs] = useState(() => readTabs(model))
  const [drawer, setDrawer] = useState(false)
  const [menu, setMenu] = useState<HTMLElement | null>(null)
  useEffect(() => {
    const listener = { onAfterAction: () => setTabs(readTabs(model)) }
    setTabs(readTabs(model))
    model.addChangeListener(listener)
    return () => model.removeChangeListener(listener)
  }, [model])
  // An editor opened from the drawer takes the screen
  useEffect(() => setDrawer(false), [front])
  // and so does one already in front (a chat from the history, forge 15m)
  const menuRegistry = useMemo(() => {
    const r = Object.create(registry) as EditorRegistry
    r.edit = (o) => {
      setDrawer(false)
      registry.edit(o)
    }
    return r
  }, [registry])
  // Another part asks for a side view (openSideView): the drawer opens at it
  const [asked, setAsked] = useState<OpenView>()
  useEffect(
    () =>
      onOpenSideView((id, at) => {
        setAsked({ id, at })
        setDrawer(true)
      }),
    [],
  )
  // With nothing open, the chat
  useEffect(() => {
    if (tabs.length === 0) registry.edit(new ChatObject())
  }, [tabs.length, registry])
  const shown = tabs.find((t) => t.id === front)

  return (
    <Box data-phone-shell sx={{ display: 'flex', flexDirection: 'column', flex: 1, minHeight: 0, minWidth: 0, overflow: 'hidden' }}>
      <AppBar position="static" color="default" elevation={0} sx={{ borderBottom: 1, borderColor: 'divider', pt: 'env(safe-area-inset-top)' }}>
        <Toolbar variant="dense" sx={{ gap: 0.5, minHeight: 48 }}>
          <IconButton edge="start" aria-label="Menu" onClick={() => { setAsked(undefined); setDrawer(true) }} sx={{ width: 44, height: 44 }}>
            <MenuIcon />
          </IconButton>
          <Typography variant="subtitle1" noWrap sx={{ flex: 1 }}>
            {shown?.name ?? 'Axiom'}
          </Typography>
          {front !== 'chat:main' && (
            <IconButton aria-label="Chat" onClick={() => registry.edit(new ChatObject())} sx={{ width: 44, height: 44 }}>
              <ChatIcon />
            </IconButton>
          )}
          <IconButton aria-label="Open editors" onClick={(e) => setMenu(e.currentTarget)} sx={{ width: 44, height: 44 }}>
            <TabIcon />
          </IconButton>
        </Toolbar>
      </AppBar>
      <Menu anchorEl={menu} open={!!menu} onClose={() => setMenu(null)}>
        {tabs.map((t) => (
          <MenuItem key={t.id} selected={t.id === front} onClick={() => { registry.focus(t.id); setMenu(null) }} sx={{ minHeight: 44 }}>
            <ListItemText primary={t.name} slotProps={{ primary: { noWrap: true } }} />
            <IconButton size="small" aria-label={`Close ${t.name}`} onClick={(e) => { e.stopPropagation(); registry.close(t.id) }}>
              <CloseIcon fontSize="small" />
            </IconButton>
          </MenuItem>
        ))}
      </Menu>
      <Drawer open={drawer} onClose={() => setDrawer(false)} slotProps={{ paper: { sx: { width: '92vw', maxWidth: 420 } } }}>
        <Box sx={{ display: 'flex', height: '100%' }}>
          <MainMenu registry={menuRegistry} wide asked={asked} />
        </Box>
      </Drawer>
      {/* Every open editor stays mounted, the front one shown */}
      {tabs.map((t) => (
        <Box key={t.id} sx={{ flex: 1, minHeight: 0, minWidth: 0, overflowX: 'hidden', display: t.id === front ? 'flex' : 'none', flexDirection: 'column', overflow: 'auto', pb: 'env(safe-area-inset-bottom)' }}>
          {factory(t.node)}
        </Box>
      ))}
    </Box>
  )
}

export default PhoneShell
