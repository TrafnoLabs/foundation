import { useCallback, useEffect, useMemo, useRef, useState } from 'react'
import {
  Alert, Box, Button, CircularProgress, Dialog, DialogActions, DialogContent, DialogContentText, DialogTitle, FormControlLabel, IconButton, InputAdornment, List, ListItem, ListItemButton, ListSubheader, Stack, Switch, TextField, Tooltip, Typography,
} from '@mui/material'
import AddIcon from '@mui/icons-material/Add'
import ArrowBackIcon from '@mui/icons-material/ArrowBack'
import CallSplitIcon from '@mui/icons-material/CallSplit'
import DeleteOutlineIcon from '@mui/icons-material/DeleteOutlined'
import EditIcon from '@mui/icons-material/Edit'
import OpenInNewIcon from '@mui/icons-material/OpenInNew'
import RestoreIcon from '@mui/icons-material/RestoreFromTrash'
import SearchIcon from '@mui/icons-material/Search'
import { useChatFocus } from '../../chronicle/chatFocus.ts'
import { historyGroups, untitled } from '../../components/chat/chatHistory.ts'
import RenameField from '../../components/chat/RenameField.tsx'
import { useQuery } from '../../live/index.ts'
import { log } from '../../logging/index.ts'
import { Conversations, type Conversation } from '../../services/Conversation.ts'
import { TimeStamp } from '../../time/TimeStamp.tsx'
import { useMinute, useViewerZone } from '../../time/zone.ts'
import type { SideViewProps } from '../../workbench/points.ts'
import { useWorkspace } from '../../workspace/workspaceStore.ts'
import { openChat, openChatTab, startChat } from './requests.ts'
import { useDeleteChat } from './useDeleteChat.tsx'

const historyLog = log.In('chat').Tags('history')
const pageSize = 30

interface Listed {
  key: string // what it is a list of: the workspace or the deleted ones, the search
  conversations: Conversation[]
  more: boolean
}

// A row's buttons: shown on hover, always on a touch screen, the name
// giving way to them only then
const actionsStyle = {
  '& .MuiListItemSecondaryAction-root': { opacity: 0 },
  '& > .MuiListItemButton-root': { pr: 2 },
  '&:hover > .MuiListItemButton-root, &:focus-within > .MuiListItemButton-root': { pr: '100px' },
  '&:hover .MuiListItemSecondaryAction-root, &:focus-within .MuiListItemSecondaryAction-root': { opacity: 1 },
  '@media (hover: none)': { '& .MuiListItemSecondaryAction-root': { opacity: 1 }, '& > .MuiListItemButton-root': { pr: '100px' } },
}

function Row({
  conversation: c, open, from, onOpen, onOpenTab, onRename, onDelete,
}: { conversation: Conversation; open: boolean; from?: string; onOpen: () => void; onOpenTab: () => void; onRename: (title: string) => void; onDelete: () => void }) {
  const [renaming, setRenaming] = useState(false)
  const title = c.title || untitled
  if (renaming) {
    return (
      <ListItem dense sx={{ px: 2, py: 1 }}>
        <RenameField
          title={c.title ?? ''}
          onDone={(name) => {
            setRenaming(false)
            if (name) onRename(name)
          }}
        />
      </ListItem>
    )
  }
  return (
    <ListItem
      disablePadding
      secondaryAction={
        <>
          <Tooltip title="Open in new tab">
            <IconButton size="small" aria-label={`Open ${title} in new tab`} onClick={onOpenTab}>
              <OpenInNewIcon sx={{ fontSize: 16 }} />
            </IconButton>
          </Tooltip>
          <Tooltip title="Rename">
            <IconButton size="small" aria-label={`Rename ${title}`} onClick={() => setRenaming(true)}>
              <EditIcon sx={{ fontSize: 16 }} />
            </IconButton>
          </Tooltip>
          <Tooltip title="Delete">
            <IconButton edge="end" size="small" aria-label={`Delete ${title}`} onClick={onDelete}>
              <DeleteOutlineIcon sx={{ fontSize: 16 }} />
            </IconButton>
          </Tooltip>
        </>
      }
      sx={actionsStyle}
    >
      <ListItemButton
        dense
        selected={open}
        aria-current={open || undefined}
        onClick={(e) => (e.ctrlKey || e.metaKey ? onOpenTab() : onOpen())}
        onAuxClick={(e) => e.button === 1 && onOpenTab()}
        sx={{ pl: 2, minHeight: 44 }}
      >
        <Stack sx={{ minWidth: 0, width: '100%' }}>
          <Typography variant="body2" noWrap title={title}>
            {title}
          </Typography>
          {c.match && (
            <Typography variant="caption" color="text.secondary" sx={{ display: '-webkit-box', WebkitLineClamp: 2, WebkitBoxOrient: 'vertical', overflow: 'hidden', wordBreak: 'break-word' }}>
              {c.match}
            </Typography>
          )}
          <Stack direction="row" spacing={0.5} sx={{ alignItems: 'center', minWidth: 0, color: 'text.secondary' }}>
            <TimeStamp value={c.lastRoundAt} />
            {from && (
              <Typography variant="caption" noWrap sx={{ flexShrink: 2 }}>
                · {from}
              </Typography>
            )}
            {c.branched && (
              <>
                <CallSplitIcon sx={{ fontSize: 14, flexShrink: 0 }} />
                <Typography variant="caption" noWrap>
                  from {c.branched.title || untitled}
                </Typography>
              </>
            )}
          </Stack>
        </Stack>
      </ListItemButton>
    </ListItem>
  )
}

// A deleted chat (forge 15n): it can be restored, or removed at once
function DeletedRow({ conversation: c, onRestore, onRemove }: { conversation: Conversation; onRestore: () => void; onRemove: () => void }) {
  const title = c.title || untitled
  return (
    <ListItem
      dense
      secondaryAction={
        <>
          <Tooltip title="Restore">
            <IconButton size="small" aria-label={`Restore ${title}`} onClick={onRestore}>
              <RestoreIcon sx={{ fontSize: 18 }} />
            </IconButton>
          </Tooltip>
          <Tooltip title="Delete for good">
            <IconButton edge="end" size="small" aria-label={`Delete ${title} for good`} onClick={onRemove}>
              <DeleteOutlineIcon sx={{ fontSize: 16 }} />
            </IconButton>
          </Tooltip>
        </>
      }
      sx={{ pl: 2, pr: '76px !important', minHeight: 44 }}
    >
      <Stack sx={{ minWidth: 0, width: '100%' }}>
        <Typography variant="body2" noWrap title={title}>
          {title}
        </Typography>
        {c.match && (
          <Typography variant="caption" color="text.secondary" noWrap>
            {c.match}
          </Typography>
        )}
        {c.deleted && (
          <Box sx={{ color: 'text.secondary' }}>
            <TimeStamp value={c.deleted} prefix="deleted " />
          </Box>
        )}
      </Stack>
    </ListItem>
  )
}

// The Chat history side view (forge 15m): the person's chats, the one used
// last first, found by their name or by what was said in them. A click
// opens one in the Chat tab, where it goes on; its button, a Ctrl- or
// middle click, in a tab of its own (forge 099-115).
function HistoryView({ registry }: SideViewProps) {
  const ws = useWorkspace()
  const focus = useChatFocus()
  const zone = useViewerZone()
  const minute = useMinute()
  const [text, setText] = useState('')
  const [search, setSearch] = useState('')
  const [everywhere, setEverywhere] = useState(false)
  const [deleted, setDeleted] = useState(false) // the deleted chats are listed instead (forge 15n)
  const [removing, setRemoving] = useState<Conversation>() // asks before it is gone for good
  const { remove, toast } = useDeleteChat()
  const [listed, setListed] = useState<Listed>()
  const [loading, setLoading] = useState(true)
  const [error, setError] = useState<string>()
  const changes = useQuery<Record<string, string>>('conversation.changes').data

  useEffect(() => {
    const timer = setTimeout(() => setSearch(text.trim()), 250)
    return () => clearTimeout(timer)
  }, [text])

  const several = ws.workspaces.length > 1
  const all = several && everywhere && !deleted
  const workspace = ws.current?.id
  const key = JSON.stringify([deleted ? 'deleted' : all ? '' : workspace, search])
  const current = useRef(listed)
  useEffect(() => {
    current.current = listed
  }, [listed])
  const page = useCallback(
    (before?: string) => Conversations.list({ before, limit: pageSize, search: search || undefined, ...(deleted ? { deleted } : all ? { allWorkspaces: true } : { workspace }) }),
    [deleted, all, workspace, search],
  )

  // The list, read again as chats change: as many as are shown
  useEffect(() => {
    if (!ws.loaded) return
    let stale = false
    const read = async () => {
      setLoading(true)
      setError(undefined)
      const shown = current.current?.key === key ? current.current.conversations.length : 0
      const conversations: Conversation[] = []
      let more = true
      while (more && conversations.length < Math.max(shown, 1)) {
        const res = await page(conversations.at(-1)?.id)
        if (stale) return
        conversations.push(...(res.conversations ?? []))
        more = !!res.more
      }
      setListed({ key, conversations, more })
    }
    const timer = setTimeout(() => {
      read()
        .catch((err: unknown) => {
          if (stale) return
          historyLog.fromError(err).warn('cannot list the chats')
          setError(err instanceof Error ? err.message : String(err))
        })
        .finally(() => {
          if (!stale) setLoading(false)
        })
    }, current.current?.key === key ? 300 : 0) // a reply's changes come together
    return () => {
      stale = true
      clearTimeout(timer)
    }
  }, [ws.loaded, key, page, changes])

  const showMore = async () => {
    const from = listed
    if (!from) return
    setLoading(true)
    try {
      const res = await page(from.conversations.at(-1)?.id)
      setListed((now) => {
        if (now !== from) return now
        const have = new Set(from.conversations.map((c) => c.id))
        return { key: from.key, conversations: [...from.conversations, ...(res.conversations ?? []).filter((c) => !have.has(c.id))], more: !!res.more }
      })
    } catch (err) {
      historyLog.fromError(err).warn('cannot list more chats')
      setError(err instanceof Error ? err.message : String(err))
    } finally {
      setLoading(false)
    }
  }

  const rename = async (c: Conversation, title: string) => {
    const named = (value: string | undefined) =>
      setListed((l) => l && { ...l, conversations: l.conversations.map((x) => (x.id === c.id ? { ...x, title: value } : x)) })
    setError(undefined)
    named(title)
    try {
      await Conversations.rename({ conversationId: c.id, title })
    } catch (err) {
      historyLog.fromError(err).With('conversationId', c.id).warn('cannot rename the chat')
      setError(err instanceof Error ? err.message : String(err))
      named(c.title)
    }
  }

  // The row goes at once; the list is read again when the server says so
  const without = (c: Conversation) => setListed((l) => l && { ...l, conversations: l.conversations.filter((x) => x.id !== c.id) })
  const act = async (c: Conversation, what: string, call: () => Promise<unknown>) => {
    setError(undefined)
    try {
      await call()
      without(c)
    } catch (err) {
      historyLog.fromError(err).With('conversationId', c.id).warn('cannot %s the chat', what)
      setError(err instanceof Error ? err.message : String(err))
    }
  }

  const shown = listed?.key === key ? listed : undefined
  const groups = useMemo(() => historyGroups(shown?.conversations ?? [], { zone, now: new Date(minute) }), [shown, zone, minute])

  return (
    <Stack spacing={0.5} sx={{ pb: 1 }}>
      {deleted && (
        <Stack direction="row" spacing={0.5} sx={{ px: 1, alignItems: 'center' }}>
          <IconButton size="small" aria-label="Back to your chats" onClick={() => setDeleted(false)}>
            <ArrowBackIcon fontSize="small" />
          </IconButton>
          <Stack>
            <Typography variant="body2" sx={{ fontWeight: 600 }}>Deleted chats</Typography>
            <Typography variant="caption" color="text.secondary">Each is removed for good after 30 days.</Typography>
          </Stack>
        </Stack>
      )}
      <Stack direction="row" spacing={0.5} sx={{ px: 1, alignItems: 'center' }}>
        <TextField
          size="small"
          placeholder={deleted ? 'Search deleted chats' : 'Search your chats'}
          value={text}
          onChange={(e) => setText(e.target.value)}
          slotProps={{
            input: { startAdornment: <InputAdornment position="start"><SearchIcon fontSize="small" /></InputAdornment> },
            htmlInput: { 'aria-label': deleted ? 'Search deleted chats' : 'Search your chats', maxLength: 200 },
          }}
          sx={{ flex: 1 }}
        />
        {!deleted && (
          <Tooltip title="New chat">
            <IconButton size="small" aria-label="New chat" onClick={() => startChat(registry)}>
              <AddIcon fontSize="small" />
            </IconButton>
          </Tooltip>
        )}
      </Stack>
      {several && !deleted && (
        <FormControlLabel
          sx={{ px: 1, ml: 0 }}
          control={<Switch size="small" checked={everywhere} onChange={(_, on) => setEverywhere(on)} />}
          label={<Typography variant="caption">All workspaces</Typography>}
        />
      )}
      {error && <Alert severity="warning" sx={{ mx: 1 }}>{error}</Alert>}
      {deleted && (
        <List dense disablePadding aria-label="Deleted chats">
          {shown?.conversations.map((c) => (
            <DeletedRow
              key={c.id}
              conversation={c}
              onRestore={() => void act(c, 'restore', () => Conversations.restore({ conversationId: c.id }))}
              onRemove={() => setRemoving(c)}
            />
          ))}
        </List>
      )}
      {!deleted && groups.map((g) => (
        <List
          key={g.label}
          dense
          disablePadding
          aria-label={g.label}
          subheader={<ListSubheader component="div" disableSticky sx={{ lineHeight: '28px', px: 2, bgcolor: 'transparent' }}>{g.label}</ListSubheader>}
        >
          {g.conversations.map((c) => (
            <Row
              key={c.id}
              conversation={c}
              open={focus?.conversationId === c.id}
              from={all ? ws.workspaces.find((w) => w.id === c.workspace)?.name : undefined}
              onOpen={() => openChat(registry, c.id)}
              onOpenTab={() => openChatTab(registry, c)}
              onRename={(title) => void rename(c, title)}
              onDelete={() => {
                const wasOpen = focus?.conversationId === c.id
                void remove(c, () => wasOpen && openChat(registry, c.id))
              }}
            />
          ))}
        </List>
      ))}
      {shown && shown.conversations.length === 0 && (
        <Typography variant="body2" color="text.secondary" sx={{ px: 2, py: 1 }}>
          {search ? 'No chat says that.' : deleted ? 'No deleted chats.' : 'Your chats will be listed here.'}
        </Typography>
      )}
      {loading && !shown && <CircularProgress size={16} sx={{ m: 2 }} aria-label="Loading your chats" />}
      {shown?.more && (
        <Button size="small" disabled={loading} onClick={() => void showMore()} sx={{ alignSelf: 'center' }}>
          Show more
        </Button>
      )}
      {!deleted && shown && (
        <Button size="small" color="inherit" startIcon={<DeleteOutlineIcon />} onClick={() => setDeleted(true)} sx={{ alignSelf: 'flex-start', ml: 1.5, textTransform: 'none', color: 'text.secondary' }}>
          Deleted chats
        </Button>
      )}
      {toast}
      <Dialog open={!!removing} onClose={() => setRemoving(undefined)}>
        <DialogTitle>Delete this chat for good?</DialogTitle>
        <DialogContent>
          <DialogContentText>
            “{removing?.title || untitled}” and everything said in it will be removed. You cannot undo this. What your Chronicles learned from it stays.
          </DialogContentText>
        </DialogContent>
        <DialogActions>
          <Button onClick={() => setRemoving(undefined)}>Cancel</Button>
          <Button
            color="error"
            onClick={() => {
              if (removing) void act(removing, 'delete', () => Conversations.remove({ conversationId: removing.id, forever: true }))
              setRemoving(undefined)
            }}
          >
            Delete for good
          </Button>
        </DialogActions>
      </Dialog>
    </Stack>
  )
}

export default HistoryView
