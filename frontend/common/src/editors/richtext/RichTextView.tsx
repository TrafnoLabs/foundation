// The rich-text editor (forge 35b-1): a TipTap editor bound to a document
// room's Y.XmlFragment, everyone's cursor and selection in their presence
// colour, with a toolbar, find and replace, the outline and a word count.
// The workbench's document editor and the doc.richText primitive both
// draw it over a CollabSession made with richTextContent. In page mode
// (forge 35b-2) it lays the document out on pages of the room's page setup
// (pagination.ts), with a ruler, headers and footers, footnotes at the foot
// of their page, page and section breaks, a table of contents, and print.

import { useEffect, useMemo, useRef, useState, useSyncExternalStore, type ReactNode } from 'react'
import { useEditor, type Editor } from '@tiptap/react'
import { TextSelection } from '@tiptap/pm/state'
import type { EditorView } from '@tiptap/pm/view'
import Collaboration from '@tiptap/extension-collaboration'
import CollaborationCursor from '@tiptap/extension-collaboration-cursor'
import {
  Autocomplete, Box, Button, Checkbox, Divider, FormControlLabel, IconButton, InputBase, List, ListItemButton, ListItemText, MenuItem, Popover, Select, Snackbar,
  Stack, TextField, Tooltip, Typography, alpha, useTheme,
} from '@mui/material'
import FormatBoldIcon from '@mui/icons-material/FormatBold'
import FormatItalicIcon from '@mui/icons-material/FormatItalic'
import FormatUnderlinedIcon from '@mui/icons-material/FormatUnderlined'
import StrikethroughSIcon from '@mui/icons-material/StrikethroughS'
import SuperscriptIcon from '@mui/icons-material/Superscript'
import SubscriptIcon from '@mui/icons-material/Subscript'
import FormatColorTextIcon from '@mui/icons-material/FormatColorText'
import BorderColorIcon from '@mui/icons-material/BorderColor'
import FormatAlignLeftIcon from '@mui/icons-material/FormatAlignLeft'
import FormatAlignCenterIcon from '@mui/icons-material/FormatAlignCenter'
import FormatAlignRightIcon from '@mui/icons-material/FormatAlignRight'
import FormatAlignJustifyIcon from '@mui/icons-material/FormatAlignJustify'
import FormatListBulletedIcon from '@mui/icons-material/FormatListBulleted'
import FormatListNumberedIcon from '@mui/icons-material/FormatListNumbered'
import ChecklistIcon from '@mui/icons-material/Checklist'
import LinkIcon from '@mui/icons-material/Link'
import ImageIcon from '@mui/icons-material/Image'
import TableChartIcon from '@mui/icons-material/TableChart'
import DataObjectIcon from '@mui/icons-material/DataObject'
import HorizontalRuleIcon from '@mui/icons-material/HorizontalRule'
import FormatClearIcon from '@mui/icons-material/FormatClear'
import UndoIcon from '@mui/icons-material/Undo'
import RedoIcon from '@mui/icons-material/Redo'
import SearchIcon from '@mui/icons-material/Search'
import TocIcon from '@mui/icons-material/Toc'
import CloseIcon from '@mui/icons-material/Close'
import KeyboardArrowUpIcon from '@mui/icons-material/KeyboardArrowUp'
import KeyboardArrowDownIcon from '@mui/icons-material/KeyboardArrowDown'
import InsertPageBreakIcon from '@mui/icons-material/InsertPageBreak'
import PrintIcon from '@mui/icons-material/Print'
import ArticleOutlinedIcon from '@mui/icons-material/ArticleOutlined'
import ListAltIcon from '@mui/icons-material/ListAlt'
import WebAssetIcon from '@mui/icons-material/WebAsset'
import ViewAgendaOutlinedIcon from '@mui/icons-material/ViewAgendaOutlined'
import { yXmlFragmentToProsemirrorJSON } from 'y-prosemirror'
import type { CollabSession, CollabState } from '../markdown/collab/CollabSession.ts'
import { localUser } from '../markdown/collab/localUser.ts'
import { baseExtensions } from './extensions.ts'
import { fragmentOf, headerFooterOf, headerFooters, type HeaderFooter } from './content.ts'
import { Pagination, type PaginationStorage } from './pagination.ts'
import { pageBox, type Layout } from './pages.ts'
import { BlockChrome, blockCss, type BlockCommand } from './BlockChrome.tsx'
import { slashItems, type SlashItem } from './blockOps.ts'
import { hrefOfBlock } from './blockNodes.ts'
import { enteredLink, pressedLink } from './linkPress.ts'
import { followLink, linkableHeadings, typedAddress } from './followLink.ts'
import { LinkHint } from './LinkHint.tsx'
import { HeaderFooterDialog, PageSetupDialog, Ruler, printDocument, usePageSetup } from './PageView.tsx'
import { FindHighlight, findKey } from './findHighlight.ts'
import { PictureDialog } from './PictureDialog.tsx'
import { PICTURE_EVENT } from './pictureNode.ts'
import { findInBlocks, findShown, nextMatch, replacements, type FindOptions, type Range, type Shown } from './find.ts'
import { describeSelection, headings, textBlocks, type Heading } from './blocks.ts'
import { contentSx } from './contentSx.ts'
import { TOUCH, useCompact } from '../../ui/compact.ts'
import { paragraphStyles, styleOf, type ParagraphStyle } from './styles.ts'
import { Suggesting } from './suggestMarks.ts'
import { StableEditorContent } from './StableEditorContent.tsx'
import type { BoundStorage } from './boundNodes.tsx'
import { suggestionsOf } from './suggestions.ts'
import { AiMenu, pickedText } from './AiMenu.tsx'
import { TextActionButtons } from '../../workbench/TextActionButtons.tsx'
import type { AiRequest } from './aiActions.ts'
import { CommentHighlights } from './commentHighlights.ts'
import { KeeperChips, refreshKeeperChips } from './keeperChips.ts'
import type { KeeperInfo } from './keepers.ts'
import { CommentsPanel, pendingFrom, type PendingComment, type Person } from './CommentsPanel.tsx'
import { SuggestionsPanel } from './SuggestionsPanel.tsx'
import { ChipMenu } from './ChipMenu.tsx'
import { EmojiShortcodes, EmojiTyping } from './emojiTyping.tsx'
import type { ChipChoice } from './chips.ts'
import { findPassage } from './anchors.ts'
import { keepPlace, placeIn, placeOf, positionOf } from './place.ts'
import { hasPassage, subscribePassages, takePassage } from './reveal.ts'
import { session as browserSession } from '../../session/session.ts'
import RateReviewOutlinedIcon from '@mui/icons-material/RateReviewOutlined'
import AddCommentOutlinedIcon from '@mui/icons-material/AddCommentOutlined'
import FactCheckOutlinedIcon from '@mui/icons-material/FactCheckOutlined'

// blocks (forge 35c-2) is block mode: the slash menu, drag handles and
// collapsible toggles, without page view
export type RichTextMode = 'pageless' | 'page' | 'compact' | 'blocks'

export interface RichTextSelection {
  text: string
  blocks: number[]
  heading: string
}

export interface RichTextViewProps {
  session: CollabSession
  readOnly: boolean
  mode?: RichTextMode
  toolbar?: boolean
  // Nothing round the text but its words' count, and larger, to write with nothing else (forge 81a-2)
  bare?: boolean
  outline?: boolean
  placeholder?: string
  minHeight?: number
  maxHeight?: number
  label?: string
  // A link was opened (Ctrl or ⌘ and click, or any click while read-only):
  // true when it was handled, else it opens in a new browser tab. A link to a
  // heading of the document (#opening-hours) goes there and is not told
  onLink?(href: string, text: string): boolean | Promise<boolean>
  // The selection settled
  onSelection?(s: RichTextSelection): void
  // Block mode: an app's slash menu items, after the built-in ones (an item
  // with a built-in id replaces it), and what a command item raises
  items?: SlashItem[]
  onCommand?(c: BlockCommand): void
  // Shows the page/block mode switch in the toolbar
  onMode?(mode: 'page' | 'blocks'): void
  // Suggesting mode (forge 35b-3): the reader may only suggest (a page's
  // Commenter), so edits are always suggestions; else a toolbar switch
  suggestOnly?: boolean
  // A docs page's comments beside the text (forge 35b-3), people being
  // whom @mentions and assignment offer
  comments?: { page: string; people?: Person[] }
  // The text comes first (forge 81a-2): comments show once there are some, and
  // a reader sees neither them nor a bar
  quiet?: boolean
  // Opens the page's text where this person left it, and keeps where that is
  // (forge 81a-2)
  keepPlace?: boolean
  // A paragraph was pressed while reading (forge 81a-2): its text
  onPick?(text: string): void
  // The ✨ menu's AI actions (forge 35b-5), sent to the chat by the editor
  onAsk?(r: AiRequest): void
  // The page it is the document of, which a citation may ask to show a
  // passage of (forge 81c-1, reveal.ts)
  page?: string
  // A place in the text to go to and mark, asked for by the page it is in
  // (forge 81a-8), a reader's too; onShown says that it was gone to, or that
  // it is not there any more
  show?: Shown
  onShown?(found: boolean): void
  // The find bar offers to look for its words in more than this document
  onFindMore?(text: string): void
  // Smart chips (forge 35b-4): the records typing @ offers beside the
  // comments' people and dates (pages, contacts)
  chips?: ChipChoice[]
  // A page keeper's chips (forge 62m-2c): its name after the heading of
  // each section it owns
  keeper?: KeeperInfo
}

function useCollabState(session: CollabSession): CollabState {
  return useSyncExternalStore(session.subscribe, session.snapshot)
}

export function RichTextView(p: RichTextViewProps) {
  const { session } = p
  const state = useCollabState(session)
  const locked = p.readOnly || !state.loaded || state.status === 'closed'
  const onLink = useRef(p.onLink)
  onLink.current = p.onLink
  const [nowhere, setNowhere] = useState('')
  const follow = (view: EditorView, href: string, text = ''): boolean => {
    void followLink(view, href, text, {
      onLink: onLink.current,
      // Where it is typed in, the cursor goes along
      onHeading: (h) => view.editable && view.dispatch(view.state.tr.setSelection(TextSelection.create(view.state.doc, h.pos + 1))),
      problem: setNowhere,
    })
    return true
  }
  const onSelection = useRef(p.onSelection)
  onSelection.current = p.onSelection
  const onPick = useRef(p.onPick)
  onPick.current = p.onPick
  const styles = useMemo(() => paragraphStyles(), [])
  const setup = usePageSetup(session.doc)
  const theme = useTheme()
  // Page mode lays the document out on pages unless its setup is pageless
  const paged = p.mode === 'page' && !setup.pageless
  const pagedRef = useRef(paged)
  pagedRef.current = paged
  const setupRef = useRef(setup)
  setupRef.current = setup
  const [layout, setLayout] = useState<Layout>()
  const box = pageBox(setup)
  // Suggesting (35b-3): forced for who may only suggest
  const [suggestingOn, setSuggesting] = useState(false)
  const suggesting = !!p.suggestOnly || suggestingOn
  const suggestingRef = useRef(suggesting)
  suggestingRef.current = suggesting
  const [activeComment, setActiveComment] = useState<string>()
  const keeperRef = useRef(p.keeper)
  keeperRef.current = p.keeper

  // The bar pinned over the text, and what the caret keeps clear of when it is
  // brought into view, which ProseMirror reads each time: the bar, while the
  // text runs under it because the page round the editor scrolls
  const barRef = useRef<HTMLDivElement>(null)
  const covered = () => {
    const bar = barRef.current
    const text = bar?.nextElementSibling
    return bar && text && text.getBoundingClientRect().top < bar.getBoundingClientRect().bottom - 1 ? bar.offsetHeight : 0
  }
  const [clear] = useState(() => ({
    scrollThreshold: { get top() { return covered() }, bottom: 0, left: 0, right: 0 },
    scrollMargin: { get top() { return covered() + 5 }, bottom: 5, left: 5, right: 5 },
  }))

  const editor = useEditor({
    extensions: [
      ...baseExtensions(),
      EmojiShortcodes,
      FindHighlight,
      Suggesting.configure({
        active: () => suggestingRef.current,
        author: () => {
          const user = browserSession.get().account?.user
          return { id: user?.id ?? '', name: user?.displayName || user?.username || '' }
        },
      }),
      CommentHighlights.configure({ onClick: (id: string) => setActiveComment(id) }),
      KeeperChips.configure({ keeper: () => keeperRef.current }),
      Pagination.configure({
        enabled: () => pagedRef.current,
        setup: () => setupRef.current,
        headerFooter: (name) => {
          const f = headerFooterOf(session.doc, name)
          return f.length > 0 ? (yXmlFragmentToProsemirrorJSON(f) as Record<string, unknown>) : undefined
        },
        bandHeight: 24,
        onLayout: setLayout,
      }),
      Collaboration.configure({ fragment: fragmentOf(session.doc) }),
      CollaborationCursor.configure({ provider: { awareness: session.awareness }, user: localUser() }),
    ],
    editable: false,
    editorProps: {
      ...clear,
      attributes: { spellcheck: 'true', 'aria-label': p.label ?? 'Document' },
      // A page link, file or embed opens what it names
      handleClickOn(view, _pos, node, _nodePos, event, direct) {
        const href = direct ? hrefOfBlock(node.type.name, node.attrs) : undefined
        if (!href || (view.editable && event.detail > 1)) return false
        return follow(view, href, String(node.attrs.title ?? node.attrs.name ?? ''))
      },
      handleClick(view, pos, event) {
        const href = pressedLink(event.target)
        if (!href && !view.editable && onPick.current && event.detail === 1 && view.state.selection.empty) {
          const block = view.state.doc.resolve(pos).parent
          if (block.isTextblock && block.textContent.trim()) onPick.current(block.textContent)
          return false
        }
        if (!href || !(event.ctrlKey || event.metaKey || !view.editable)) return false
        return follow(view, href)
      },
      // Enter on a link of a page nobody may type in
      handleDOMEvents: {
        click(view, event) {
          const href = view.editable ? undefined : enteredLink(event)
          if (!href) return false
          event.preventDefault()
          return follow(view, href)
        },
      },
    },
  }, [session])

  useEffect(() => {
    editor?.setEditable(!locked)
  }, [editor, locked])

  // The keeper's chips are drawn again when it changes
  const keeperKey = JSON.stringify(p.keeper ?? null)
  useEffect(() => {
    if (editor && !editor.isDestroyed) refreshKeeperChips(editor.view)
  }, [editor, keeperKey])

  // Bound blocks write their live values back only for an editor who may
  // edit the page, never one who may only suggest (forge 62m-1b)
  useEffect(() => {
    const storage = editor?.storage.boundTable as BoundStorage | undefined
    if (storage) storage.writeBack = !p.suggestOnly
  }, [editor, p.suggestOnly])

  // Lays out again when the page setup, page mode or a header or footer changes
  const relayout = () => (editor?.storage.pagination as PaginationStorage | undefined)?.relayout()
  useEffect(relayout, [editor, paged, setup])
  useEffect(() => {
    if (!editor) return
    const fragments = headerFooters.map((name) => headerFooterOf(session.doc, name))
    const changed = () => (editor.storage.pagination as PaginationStorage | undefined)?.relayout()
    fragments.forEach((f) => f.observeDeep(changed))
    return () => fragments.forEach((f) => f.unobserveDeep(changed))
  }, [editor, session])
  const [setupOpen, setSetupOpen] = useState(false)
  const [headersOpen, setHeadersOpen] = useState<HeaderFooter | false>(false)
  const pageRef = useRef<HTMLDivElement>(null)
  const print = () => pageRef.current && printDocument(pageRef.current, setup, p.label ?? 'Document')
  // A double click on a page's header or footer opens them
  const onDoubleClick = (e: React.MouseEvent) => {
    const t = e.target as HTMLElement
    const header = t.closest('.rt-page-header')
    const footer = t.closest('.rt-page-footer')
    if (!header && !footer) return
    const gap = t.closest('.rt-page-gap') as HTMLElement | null
    const first = !!gap?.classList.contains('rt-page-top')
    setHeadersOpen(header ? (first && setup.differentFirst ? 'firstHeader' : 'header') : 'footer')
  }

  // The selection, once it has settled for a moment
  useEffect(() => {
    if (!editor) return
    let timer: ReturnType<typeof setTimeout> | undefined
    const changed = () => {
      clearTimeout(timer)
      timer = setTimeout(() => {
        const { from, to } = editor.state.selection
        onSelection.current?.(describeSelection(editor.state.doc, from, to))
      }, 300)
    }
    editor.on('selectionUpdate', changed)
    return () => {
      clearTimeout(timer)
      editor.off('selectionUpdate', changed)
    }
  }, [editor])

  // A citation's passage, selected and brought into view once the document
  // is here (forge 81c-1)
  const page = p.page
  const reads = !!p.quiet && p.readOnly // the text alone, which leaves a passage to who writes
  const waiting = useSyncExternalStore(subscribePassages, () => hasPassage(page)) && !reads
  useEffect(() => {
    if (!editor || !page || !waiting || !state.loaded) return
    // The document reaches the editor a moment after its room has it
    const timer = setTimeout(() => {
      const words = takePassage(page)
      const found = words && !editor.isDestroyed ? findPassage(editor.state.doc, words) : undefined
      if (!found) return
      editor.chain().focus(null, { scrollIntoView: false }).setTextSelection(found).run()
      scrollTo(editor, found.from)
    }, 100)
    return () => clearTimeout(timer)
  }, [editor, page, waiting, state.loaded])

  // A place found by the page round the text (forge 81a-8): marked, and
  // brought into view without taking the keyboard, so that nothing typed next
  // replaces it. The mark stays until the text is pressed or another is shown
  const shown = p.show && (!p.show.page || p.show.page === page) ? JSON.stringify(p.show) : ''
  const elsewhere = !!p.show && !shown
  const showing = useRef(shown)
  showing.current = shown
  const onShown = useRef(p.onShown)
  onShown.current = p.onShown
  useEffect(() => {
    if (!editor || !shown || !state.loaded) return
    // The document reaches the editor a moment after its room has it, a long
    // one later than a short one
    let timer: ReturnType<typeof setTimeout>
    const go = (tries: number) => {
      timer = setTimeout(() => {
        if (editor.isDestroyed) return
        const found = findShown(textBlocks(editor.state.doc), JSON.parse(shown) as Shown)
        if (!found && tries > 0) return go(tries - 1)
        mark(editor, found)
        if (found) scrollTo(editor, found.from)
        onShown.current?.(!!found)
      }, 100)
    }
    go(20)
    return () => clearTimeout(timer)
  }, [editor, shown, state.loaded])
  useEffect(() => {
    if (editor && elsewhere) mark(editor, undefined)
  }, [editor, elsewhere])
  useEffect(() => {
    if (!editor) return
    const pressed = () => mark(editor, undefined)
    editor.on('focus', pressed)
    return () => {
      editor.off('focus', pressed)
    }
  }, [editor])

  // Where this person left the text (forge 81a-2): there again when it opens,
  // unless a passage was asked for, and kept as they go
  const keeps = !!p.keepPlace && !!page && !reads
  useEffect(() => {
    if (!editor || !page || !keeps || !state.loaded || showing.current) return
    const timer = setTimeout(() => {
      const place = hasPassage(page) ? undefined : placeIn(page)
      const pos = place && !editor.isDestroyed ? positionOf(editor.state.doc, place) : undefined
      if (!pos || (place?.block === 0 && place.offset === 0)) return
      // Never taking the keyboard from a field somebody already types in, such as Find's
      const typing = document.activeElement?.matches('input, textarea, [contenteditable="true"]') && !editor.view.dom.contains(document.activeElement)
      const chain = typing ? editor.chain() : editor.chain().focus(null, { scrollIntoView: false })
      chain.setTextSelection(pos).run()
      scrollTo(editor, pos)
    }, 100)
    return () => clearTimeout(timer)
  }, [editor, page, keeps, state.loaded])
  useEffect(() => {
    if (!editor || !page || !keeps) return
    const keep = () => {
      if (!editor.isFocused) return
      const place = placeOf(editor.state.doc, editor.state.selection.head)
      if (place) keepPlace(page, place)
    }
    let timer: ReturnType<typeof setTimeout> | undefined
    const soon = () => {
      clearTimeout(timer)
      timer = setTimeout(keep, 300)
    }
    editor.on('selectionUpdate', soon)
    return () => {
      clearTimeout(timer)
      editor.off('selectionUpdate', soon)
    }
  }, [editor, page, keeps])

  const [finding, setFinding] = useState(false)
  const [showOutline, setShowOutline] = useState(!!p.outline)
  const compact = p.mode === 'compact'
  const blockMode = p.mode === 'blocks'
  const items = useMemo(() => slashItems(p.items), [p.items])
  const toolbar = p.toolbar !== false && !p.readOnly
  const [showChanges, setShowChanges] = useState(false)
  const [pending, setPending] = useState<PendingComment>()
  const [commentAccess, setCommentAccess] = useState('')
  const me = browserSession.get().account?.user.id ?? ''
  const chipPeople = useMemo<ChipChoice[]>(() => (p.comments?.people ?? []).map((u) => ({ kind: 'user', id: u.id, label: u.name })), [p.comments?.people])
  const chipRecords = useMemo(() => p.chips ?? [], [p.chips])
  // The editor sits in the same place in the tree whatever the mode and
  // lock: TipTap's EditorContent moved in the tree keeps its node views in
  // a store no longer drawn, so chips and bound blocks render empty
  const withChips = (content: ReactNode) => (editor ? <ChipMenu editor={editor} people={chipPeople} records={chipRecords} disabled={locked}><EmojiTyping editor={editor} disabled={locked}>{content}</EmojiTyping></ChipMenu> : content)
  const mayComment = !!p.comments && (commentAccess === 'write' || commentAccess === 'comment')
  const review = editor && (
    <>
      <ReviewButtons editor={editor} suggestOnly={!!p.suggestOnly} suggesting={suggesting} locked={locked} showChanges={showChanges}
        onSuggesting={() => setSuggesting((x) => !x)} onChanges={() => setShowChanges((x) => !x)}
        onComment={p.comments ? () => setPending(pendingFrom(editor, session)) : undefined} mayComment={mayComment} />
      {p.onAsk && <AiMenu editor={editor} onAsk={p.onAsk} />}
      <TextActionButtons pick={() => ({ text: pickedText(editor) })} />
    </>
  )
  const minHeight = p.minHeight ?? (compact ? 120 : 160)
  // An arrow key's move is scrolled by the browser, which knows of no bar
  useEffect(() => {
    if (!editor) return
    const moved = ({ transaction }: { transaction: { docChanged: boolean } }) => {
      const bar = barRef.current
      if (transaction.docChanged || !bar || !editor.isFocused || !covered()) return
      const { top, bottom } = bar.getBoundingClientRect()
      const caret = editor.view.coordsAtPos(editor.state.selection.head)
      if (caret.top < bottom && caret.bottom > top) editor.commands.scrollIntoView()
    }
    editor.on('selectionUpdate', moved)
    return () => {
      editor.off('selectionUpdate', moved)
    }
  }, [editor])

  const onKeyDown = (e: React.KeyboardEvent) => {
    if ((e.ctrlKey || e.metaKey) && (e.key === 'f' || e.key === 'h')) {
      e.preventDefault()
      setFinding(true)
    }
  }

  return (
    <Box onKeyDown={onKeyDown} sx={{ display: 'flex', flexDirection: 'column', minHeight: 0, height: p.mode === 'page' || p.mode === 'pageless' || blockMode ? '100%' : undefined }}>
      {p.label && <Typography variant="caption" color="text.secondary">{p.label}</Typography>}
      <Box sx={{ border: compact && !p.bare ? 1 : 0, borderColor: 'divider', borderRadius: compact ? 1 : 0, bgcolor: p.bare ? 'transparent' : 'background.paper', color: 'text.primary', display: 'flex', flexDirection: 'column', minHeight: 0, flex: 1 }}
        data-doc-richtext={session.fileId}>
        {/* Pinned to the top of whatever scrolls the text, which may be the page round the editor (forge 099-160) */}
        <Box ref={barRef} data-doc-bar sx={{ position: 'sticky', top: 0, zIndex: 3, bgcolor: p.bare ? undefined : 'background.paper' }}>
        {toolbar && editor && (
          <Toolbar editor={editor} disabled={locked} compact={compact} styles={styles}
            outline={showOutline} onOutline={() => setShowOutline((o) => !o)} onFind={() => setFinding(true)}
            page={p.mode === 'page' ? { paged, onSetup: () => setSetupOpen(true), onHeaders: () => setHeadersOpen('header'), onPrint: print } : undefined}
            onPrint={p.mode !== 'page' ? print : undefined}
            mode={p.onMode && (p.mode === 'page' || blockMode) ? { blocks: blockMode, onToggle: () => p.onMode?.(blockMode ? 'page' : 'blocks') } : undefined}
            extra={review} />
        )}
        {!toolbar && editor && (p.suggestOnly || !p.bare && (p.comments || p.onAsk)) && (
          <Stack direction="row" sx={{ alignItems: 'center', px: 0.5, borderBottom: 1, borderColor: 'divider' }}>
            {p.suggestOnly && <Typography variant="caption" color="text.secondary" sx={{ flex: 1, px: 1 }}>Suggesting: your edits are suggestions</Typography>}
            {!p.suggestOnly && <Box sx={{ flex: 1 }} />}
            {review}
          </Stack>
        )}
        {finding && editor && <FindPanel editor={editor} readOnly={locked} onClose={() => setFinding(false)} onMore={p.onFindMore && ((text) => { setFinding(false); p.onFindMore?.(text) })} />}
        </Box>
        <Box sx={{ display: 'flex', flex: 1, minHeight: 0 }}>
          {showOutline && editor && !compact && <Outline editor={editor} />}
          <Box sx={{
            flex: 1, minHeight, maxHeight: p.maxHeight, overflow: 'auto', bgcolor: paged ? 'background.default' : undefined,
          }} onDoubleClick={paged ? onDoubleClick : undefined}>
            {paged && editor && toolbar && (
              <Box sx={{ position: 'sticky', top: 0, zIndex: 2, pt: 1, bgcolor: 'background.default' }}>
                <Ruler editor={editor} setup={setup} disabled={locked} />
              </Box>
            )}
            <Box ref={pageRef} data-page-view={paged ? '' : undefined} data-pages={paged ? layout?.pages : undefined} data-block-mode={blockMode ? '' : undefined} sx={{
              mx: 'auto', my: paged ? 3 : 0, width: paged ? box.width : undefined, maxWidth: !paged && (p.mode === 'pageless' || blockMode) ? 900 : undefined,
              minHeight: paged ? (layout ? undefined : box.height) : '100%', boxSizing: 'border-box',
              pt: paged ? `${box.margins.top}px` : 1, pb: paged ? `${box.margins.bottom}px` : 1,
              px: paged ? undefined : compact ? 1.5 : 3, pl: paged ? `${box.margins.left}px` : blockMode ? 8 : undefined, pr: paged ? `${box.margins.right}px` : undefined,
              bgcolor: paged && setup.color ? setup.color : p.bare ? 'transparent' : 'background.paper', color: paged && setup.color ? '#202124' : undefined,
              boxShadow: paged ? 2 : undefined, '--rt-page-bg': paged && setup.color ? setup.color : theme.palette.background.paper,
              ...pageCss,
              ...blockCss,
              ...contentSx(theme, styles),
              '& .ProseMirror': { ...contentSx(theme, styles)['& .ProseMirror'], minHeight: minHeight - 16, ...(p.bare ? { lineHeight: 1.9, fontSize: '1.15rem' } : {}) },
              '& .ProseMirror .rt-picture.ProseMirror-selectednode': { outline: 2, outlineColor: 'primary.main' },
              '& .ProseMirror .selectedCell::after': { content: '""', position: 'absolute', inset: 0, bgcolor: 'primary.main', opacity: 0.15, pointerEvents: 'none' },
              '& .ProseMirror .column-resize-handle': { position: 'absolute', right: -2, top: 0, bottom: 0, width: 4, bgcolor: 'primary.main', pointerEvents: 'none' },
              '& .ProseMirror.resize-cursor': { cursor: 'col-resize' },
              '& .rt-footnote': { fontSize: 0, verticalAlign: 'super', color: 'text.secondary', cursor: 'pointer', '&::before': { content: 'attr(data-n)', fontSize: '0.75rem', color: 'primary.main', fontWeight: 600 } },
              '& .rt-footnote.rt-footnote-open': {
                fontSize: '0.8rem', bgcolor: 'action.selected', borderRadius: 0.5, px: 0.5, cursor: 'text',
                '&::before': { content: 'attr(data-n) ". "' },
              },
              '& .rt-math': { fontFamily: 'monospace', bgcolor: 'action.hover', borderRadius: 0.5, px: 0.5 },
              '& .rt-mention': { color: 'primary.main', fontWeight: 500 },
              // Suggestions and comments (35b-3)
              '& .rt-ins': { color: 'success.main', textDecoration: 'underline', textDecorationColor: 'currentColor', bgcolor: alpha(theme.palette.success.main, 0.08) },
              '& .rt-del': { color: 'error.main', textDecoration: 'line-through', bgcolor: alpha(theme.palette.error.main, 0.08) },
              '& .rt-comment': { bgcolor: 'rgba(255,193,7,0.25)', borderBottom: '2px solid rgba(255,193,7,0.8)', cursor: 'pointer' },
              '& .rt-comment-active': { bgcolor: 'rgba(255,193,7,0.5)' },
              '& .rt-find': { bgcolor: 'warning.light', color: 'common.black' },
              '& .rt-keeper-chip': {
                ml: 1, px: 0.75, py: 0.125, borderRadius: 1, fontSize: '0.7rem', fontWeight: 500, verticalAlign: 'middle',
                bgcolor: 'action.selected', color: 'text.secondary', userSelect: 'none', whiteSpace: 'nowrap', cursor: 'default',
              },
              '& .rt-find-current': { bgcolor: 'warning.main' },
              // Remote cursors and selections (CollaborationCursor), in each person's colour
              '& .collaboration-cursor__caret': { position: 'relative', mx: '-1px', borderLeft: '1px solid', borderRight: '1px solid', wordBreak: 'normal', pointerEvents: 'none' },
              '& .collaboration-cursor__label': {
                position: 'absolute', top: '-1.4em', left: -1, fontSize: 11, fontWeight: 600, lineHeight: 'normal', whiteSpace: 'nowrap',
                color: '#fff', px: 0.5, borderRadius: '3px 3px 3px 0', userSelect: 'none',
              },
            }}>
              {editor ? (
                <BlockChrome editor={editor} items={items} locked={locked} onCommand={p.onCommand} enabled={!!blockMode}>{withChips(<StableEditorContent editor={editor} />)}</BlockChrome>
              ) : <StableEditorContent editor={editor} />}
              {p.placeholder && editor?.isEmpty && !locked && (
                <Typography color="text.disabled" sx={{ mt: -3.5, pointerEvents: 'none' }}>{p.placeholder}</Typography>
              )}
            </Box>
          </Box>
          {showChanges && editor && <SuggestionsPanel editor={editor} me={me} suggestOnly={!!p.suggestOnly} onClose={() => setShowChanges(false)} />}
          {p.comments && editor && (
            <CommentsPanel editor={editor} session={session} page={p.comments.page} people={p.comments.people} pending={pending} quiet={p.quiet}
              onPendingDone={() => setPending(undefined)} onAccess={setCommentAccess} active={activeComment} onActive={setActiveComment} />
          )}
        </Box>
        {!(p.quiet && p.readOnly) && <StatusBar editor={editor} state={state} readOnly={p.readOnly} pages={paged ? layout?.pages : undefined} />}
      </Box>
      {editor && <LinkHint editor={editor} />}
      <Snackbar open={!!nowhere} autoHideDuration={6000} onClose={() => setNowhere('')} message={nowhere} />
      {p.mode === 'page' && <PageSetupDialog doc={session.doc} open={setupOpen} onClose={() => setSetupOpen(false)} />}
      {p.mode === 'page' && (
        <HeaderFooterDialog doc={session.doc} open={!!headersOpen} start={headersOpen || undefined} readOnly={locked} onClose={() => setHeadersOpen(false)} />
      )}
    </Box>
  )
}

// mark shows one place in the text as the find bar does its current match, or
// none; it is no change, so nobody else sees it and undo leaves it
function mark(editor: Editor, at: Range | undefined) {
  if (editor.isDestroyed || !at && !findKey.getState(editor.state)?.matches.length) return
  editor.view.dispatch(editor.state.tr.setMeta(findKey, { matches: at ? [at] : [], current: at ? 0 : -1 }).setMeta('addToHistory', false))
}

function scrollTo(editor: Editor, pos: number) {
  const at = editor.view.domAtPos(pos).node
  ;(at instanceof Element ? at : at.parentElement)?.scrollIntoView({ block: 'center' })
}

// Page view's parts: breaks, the table of contents, the page gaps the
// pagination plugin draws, and print, which hides the bands between pages
// and starts each page's header on a printed page
const pageCss = {
  '& .rt-page-break, & .rt-section-break': {
    position: 'relative', height: 0, my: 1.5, borderTop: '1px dashed', borderColor: 'divider',
    '&::after': { position: 'absolute', top: -9, left: '50%', transform: 'translateX(-50%)', px: 1, fontSize: 11, color: 'text.secondary', bgcolor: 'background.paper' },
  },
  '& .rt-page-break::after': { content: '"Page break"' },
  '& .rt-section-break::after': { content: '"Section break"' },
  '& .rt-page-break.ProseMirror-selectednode, & .rt-section-break.ProseMirror-selectednode, & .rt-toc.ProseMirror-selectednode': { outline: 2, outlineColor: 'primary.main' },
  '& .rt-toc': { border: 1, borderColor: 'divider', borderRadius: 1, p: 1.5, my: 1 },
  '& .rt-toc-title': { fontWeight: 600, mb: 0.5 },
  '& .rt-toc-empty': { color: 'text.secondary', fontSize: 13 },
  '& .rt-toc-entry': { display: 'flex', gap: 1, color: 'primary.main', textDecoration: 'none', py: 0.25, '&:hover': { textDecoration: 'underline' } },
  '& .rt-toc-entry > span:first-of-type': { flex: 1 },
  '& .rt-toc-page': { color: 'text.secondary' },
  '& .rt-page-number': { bgcolor: 'action.selected', borderRadius: 0.5, px: 0.5 },
  '& .rt-page-gap': { boxSizing: 'border-box', userSelect: 'none', cursor: 'default', position: 'relative' },
  '& .rt-page-gap > div': { boxSizing: 'border-box', overflow: 'hidden' },
  '& .rt-page-band': { bgcolor: 'background.default', boxShadow: 'inset 0 6px 6px -6px rgba(0,0,0,.35), inset 0 -6px 6px -6px rgba(0,0,0,.35)', mx: '-1px' },
  '& .rt-page-header, & .rt-page-footer': { color: 'text.secondary', fontSize: 13, display: 'flex', flexDirection: 'column' },
  '& .rt-page-header': { justifyContent: 'flex-end', pb: 2 },
  '& .rt-page-footer': { justifyContent: 'flex-start', pt: 2 },
  '& .rt-page-header p, & .rt-page-footer p': { m: 0 },
  '& .rt-page-notes': { fontSize: 12, lineHeight: '17px', color: 'text.secondary' },
  '& .rt-page-notes:not(:empty)': { borderTop: 1, borderColor: 'divider', pt: '8px', backgroundClip: 'content-box' },
  '& .rt-endnotes': { borderTop: 1, borderColor: 'divider', mt: 3, pt: 1, fontSize: 13, color: 'text.secondary' },
  '& .rt-split > td, & .rt-split > th': { paddingTop: 'calc(var(--rt-pad) + 6px)' },
  '& .rt-page-split': { position: 'absolute', top: 0, zIndex: 1 },
  '& .rt-page-split > .rt-page-gap': { bgcolor: 'var(--rt-page-bg)' },
  '& .rt-repeat-header': { borderCollapse: 'collapse', tableLayout: 'fixed', pointerEvents: 'none' },
  '& .rt-repeat-header td, & .rt-repeat-header th': { border: 1, borderColor: 'divider', p: 0.75, textAlign: 'left', bgcolor: 'action.hover', fontWeight: 600 },
  '@media print': {
    boxShadow: 'none !important', m: '0 !important',
    '& .rt-page-band': { display: 'none' },
    '& .rt-page-gap:not(.rt-page-top) .rt-page-header': { breakBefore: 'page' },
    '& .rt-page-break, & .rt-section-break': { borderTop: 0, '&::after': { display: 'none' } },
    '& .collaboration-cursor__caret, & .rt-find, & .rt-find-current': { all: 'unset' },
    '& .ProseMirror-selectednode': { outline: 'none !important' },
  },
} as const

function statusText(state: CollabState, readOnly: boolean): string {
  if (state.status === 'offline') return 'Offline: changes are kept and sent when the connection returns'
  if (state.status === 'connecting' || state.status === 'syncing') return 'Connecting…'
  if (state.saveError) return state.saveError
  if (readOnly) return 'Read-only'
  if (state.saving) return 'Saving…'
  if (state.lastSavedAt) return 'Saved'
  return ''
}

// Re-renders a component on every transaction of the editor
// Suggesting, the suggestions panel and a new comment (35b-3)
function ReviewButtons(p: {
  editor: Editor; suggestOnly: boolean; suggesting: boolean; locked: boolean; showChanges: boolean; mayComment: boolean
  onSuggesting(): void; onChanges(): void; onComment?(): void
}) {
  useEditorTick(p.editor)
  const changes = suggestionsOf(p.editor.state.doc).length
  return (
    <>
      {!p.suggestOnly && (
        <ToolButton title={p.suggesting ? 'Suggesting: your edits are suggestions' : 'Suggest changes'} active={p.suggesting} disabled={p.locked} onClick={p.onSuggesting}>
          <RateReviewOutlinedIcon fontSize="small" />
        </ToolButton>
      )}
      <ToolButton title={`Suggestions (${changes})`} active={p.showChanges} onClick={p.onChanges}>
        <FactCheckOutlinedIcon fontSize="small" />
      </ToolButton>
      {p.onComment && (
        <ToolButton title="Comment on the selection" disabled={!p.mayComment || p.editor.state.selection.empty} onClick={p.onComment}>
          <AddCommentOutlinedIcon fontSize="small" />
        </ToolButton>
      )}
    </>
  )
}

function useEditorTick(editor: Editor | null) {
  const [, setTick] = useState(0)
  useEffect(() => {
    if (!editor) return
    const bump = () => setTick((t) => t + 1)
    editor.on('transaction', bump)
    return () => {
      editor.off('transaction', bump)
    }
  }, [editor])
}

function StatusBar({ editor, state, readOnly, pages }: { editor: Editor | null; state: CollabState; readOnly: boolean; pages?: number }) {
  useEditorTick(editor)
  // Of this editor's own document, named: the count CharacterCount keeps may be
  // another editor's made from the same extensions, and it said 0 words
  const words = (editor?.storage.characterCount?.words?.({ node: editor.state.doc }) as number | undefined) ?? 0
  return (
    <Stack direction="row" spacing={1} sx={{ px: 1, py: 0.25, borderTop: 1, borderColor: 'divider', alignItems: 'center' }}>
      <Typography variant="caption" color={state.saveError ? 'error' : 'text.secondary'} sx={{ flex: 1 }} data-doc-status>
        {statusText(state, readOnly)}
      </Typography>
      {pages !== undefined && <Typography variant="caption" color="text.secondary" data-page-count>{pages === 1 ? '1 page' : `${pages} pages`}</Typography>}
      <Typography variant="caption" color="text.secondary" data-word-count>{words === 1 ? '1 word' : `${words} words`}</Typography>
      {state.peers.map((peer) => (
        <Tooltip key={peer.clientId} title={peer.name}>
          <Box sx={{ width: 10, height: 10, borderRadius: '50%', bgcolor: peer.color }} />
        </Tooltip>
      ))}
    </Stack>
  )
}

function ToolButton({ title, active, disabled, onClick, children }: { title: string; active?: boolean; disabled?: boolean; onClick(): void; children: ReactNode }) {
  return (
    <Tooltip title={title}>
      <span>
        <IconButton size="small" aria-label={title} aria-pressed={active} disabled={disabled} onClick={onClick} onMouseDown={(e) => e.preventDefault()}
          color={active ? 'primary' : 'default'} sx={{ borderRadius: 1, bgcolor: active ? 'action.selected' : undefined }}>
          {children}
        </IconButton>
      </span>
    </Tooltip>
  )
}

const colours = ['#000000', '#5f6368', '#d93025', '#e37400', '#f9ab00', '#188038', '#1a73e8', '#9334e6']
const highlights = ['#fef08a', '#bbf7d0', '#bfdbfe', '#fbcfe8', '#fed7aa']

interface PageActions {
  paged: boolean
  onSetup(): void
  onHeaders(): void
  onPrint(): void
}

function Toolbar({ editor, disabled, compact, styles, outline, onOutline, onFind, page, onPrint, mode, extra }: {
  editor: Editor; disabled: boolean; compact: boolean; styles: ParagraphStyle[]; outline: boolean; onOutline(): void; onFind(): void; page?: PageActions
  /** Print (or save as PDF) when there are no page actions (forge 35d-1) */
  onPrint?(): void
  mode?: { blocks: boolean; onToggle(): void }
  extra?: ReactNode
}) {
  useEditorTick(editor)
  const chain = () => editor.chain().focus()
  const [ask, setAsk] = useState(false)
  const [picture, setPicture] = useState(false)
  const [problem, setProblem] = useState('')
  // a picture pressed twice, or one dropped or pasted that could not be taken
  useEffect(() => {
    const dom = editor.view.dom
    const on = (e: Event) => {
      const why = (e as CustomEvent<{ problem: string } | null>).detail?.problem
      if (why) setProblem(why)
      else setPicture(true)
    }
    dom.addEventListener(PICTURE_EVENT, on)
    return () => dom.removeEventListener(PICTURE_EVENT, on)
  }, [editor])
  const [palette, setPalette] = useState<{ what: 'color' | 'highlight'; anchor: HTMLElement }>()
  const block = editor.state.selection.$from.parent
  const phone = useCompact()
  const current = styleOf(styles, block.type.name, Number(block.attrs.level) || undefined)
  const inTable = editor.isActive('table')
  const sep = <Divider orientation="vertical" flexItem sx={{ mx: 0.5 }} />

  const setStyle = (id: string) => {
    const s = styles.find((x) => x.id === id)
    if (!s) return
    if (s.node === 'heading') chain().setHeading({ level: (s.level ?? 1) as 1 | 2 | 3 | 4 | 5 | 6 }).run()
    else chain().setParagraph().run()
  }

  return (
    <Stack direction="row" sx={{ px: 0.5, py: 0.25, borderBottom: 1, borderColor: 'divider', alignItems: 'center', rowGap: 0.25,
      // On a phone one row, swiped sideways, so that the text keeps the screen
      ...(phone ? { flexWrap: 'nowrap', overflowX: 'auto', scrollbarWidth: 'none', '& > *': { flexShrink: 0 }, '& .MuiIconButton-root': { minWidth: TOUCH, minHeight: TOUCH } } : { flexWrap: 'wrap' }),
    }} role="toolbar" aria-label="Formatting">
      <ToolButton title="Undo (Ctrl+Z)" disabled={disabled} onClick={() => chain().undo().run()}><UndoIcon fontSize="small" /></ToolButton>
      <ToolButton title="Redo (Ctrl+Shift+Z)" disabled={disabled} onClick={() => chain().redo().run()}><RedoIcon fontSize="small" /></ToolButton>
      {sep}
      <Select size="small" variant="standard" disableUnderline value={current?.id ?? ''} disabled={disabled} displayEmpty
        onChange={(e) => setStyle(String(e.target.value))} inputProps={{ 'aria-label': 'Paragraph style' }} sx={{ minWidth: 120, fontSize: 14, mx: 0.5 }}>
        {!current && <MenuItem value="" disabled>—</MenuItem>}
        {styles.map((s) => <MenuItem key={s.id} value={s.id}>{s.name}</MenuItem>)}
      </Select>
      {sep}
      <ToolButton title="Bold (Ctrl+B)" active={editor.isActive('bold')} disabled={disabled} onClick={() => chain().toggleBold().run()}><FormatBoldIcon fontSize="small" /></ToolButton>
      <ToolButton title="Italic (Ctrl+I)" active={editor.isActive('italic')} disabled={disabled} onClick={() => chain().toggleItalic().run()}><FormatItalicIcon fontSize="small" /></ToolButton>
      <ToolButton title="Underline (Ctrl+U)" active={editor.isActive('underline')} disabled={disabled} onClick={() => chain().toggleUnderline().run()}><FormatUnderlinedIcon fontSize="small" /></ToolButton>
      {!compact && <ToolButton title="Strikethrough" active={editor.isActive('strike')} disabled={disabled} onClick={() => chain().toggleStrike().run()}><StrikethroughSIcon fontSize="small" /></ToolButton>}
      {!compact && <ToolButton title="Superscript" active={editor.isActive('superscript')} disabled={disabled} onClick={() => chain().toggleSuperscript().run()}><SuperscriptIcon fontSize="small" /></ToolButton>}
      {!compact && <ToolButton title="Subscript" active={editor.isActive('subscript')} disabled={disabled} onClick={() => chain().toggleSubscript().run()}><SubscriptIcon fontSize="small" /></ToolButton>}
      <ToolButton title="Text colour" disabled={disabled} onClick={() => setPalette({ what: 'color', anchor: document.activeElement as HTMLElement })}>
        <FormatColorTextIcon fontSize="small" sx={{ color: (editor.getAttributes('textStyle').color as string | undefined) ?? undefined }} />
      </ToolButton>
      <ToolButton title="Highlight" active={editor.isActive('highlight')} disabled={disabled} onClick={() => setPalette({ what: 'highlight', anchor: document.activeElement as HTMLElement })}>
        <BorderColorIcon fontSize="small" />
      </ToolButton>
      {sep}
      {!compact && (['left', 'center', 'right', 'justify'] as const).map((a) => (
        <ToolButton key={a} title={`Align ${a}`} active={editor.isActive({ textAlign: a })} disabled={disabled} onClick={() => chain().setTextAlign(a).run()}>
          {a === 'left' ? <FormatAlignLeftIcon fontSize="small" /> : a === 'center' ? <FormatAlignCenterIcon fontSize="small" /> : a === 'right' ? <FormatAlignRightIcon fontSize="small" /> : <FormatAlignJustifyIcon fontSize="small" />}
        </ToolButton>
      ))}
      {!compact && sep}
      <ToolButton title="Bulleted list" active={editor.isActive('bulletList')} disabled={disabled} onClick={() => chain().toggleBulletList().run()}><FormatListBulletedIcon fontSize="small" /></ToolButton>
      <ToolButton title="Numbered list" active={editor.isActive('orderedList')} disabled={disabled} onClick={() => chain().toggleOrderedList().run()}><FormatListNumberedIcon fontSize="small" /></ToolButton>
      <ToolButton title="Check list" active={editor.isActive('taskList')} disabled={disabled} onClick={() => chain().toggleTaskList().run()}><ChecklistIcon fontSize="small" /></ToolButton>
      {sep}
      <ToolButton title="Link" active={editor.isActive('link')} disabled={disabled} onClick={() => setAsk(true)}><LinkIcon fontSize="small" /></ToolButton>
      <ToolButton title={editor.isActive('image') ? 'Change the picture' : 'Picture'} active={editor.isActive('image')} disabled={disabled} onClick={() => setPicture(true)}><ImageIcon fontSize="small" /></ToolButton>
      {!compact && <ToolButton title={inTable ? 'Add a row below' : 'Table'} disabled={disabled}
        onClick={() => (inTable ? chain().addRowAfter().run() : chain().insertTable({ rows: 3, cols: 3, withHeaderRow: true }).run())}><TableChartIcon fontSize="small" /></ToolButton>}
      {inTable && !compact && (
        <>
          <Button size="small" disabled={disabled} onMouseDown={(e) => e.preventDefault()} onClick={() => chain().addColumnAfter().run()}>+ Column</Button>
          <Button size="small" disabled={disabled || !editor.can().mergeOrSplit()} onMouseDown={(e) => e.preventDefault()} onClick={() => chain().mergeOrSplit().run()}>Merge</Button>
          <Button size="small" disabled={disabled} onMouseDown={(e) => e.preventDefault()} onClick={() => chain().toggleHeaderRow().run()}>Header</Button>
          <Button size="small" color="error" disabled={disabled} onMouseDown={(e) => e.preventDefault()} onClick={() => chain().deleteRow().run()}>− Row</Button>
          <Button size="small" color="error" disabled={disabled} onMouseDown={(e) => e.preventDefault()} onClick={() => chain().deleteColumn().run()}>− Column</Button>
          <Button size="small" color="error" disabled={disabled} onMouseDown={(e) => e.preventDefault()} onClick={() => chain().deleteTable().run()}>Delete table</Button>
        </>
      )}
      <ToolButton title="Code block" active={editor.isActive('codeBlock')} disabled={disabled} onClick={() => chain().toggleCodeBlock().run()}><DataObjectIcon fontSize="small" /></ToolButton>
      {!compact && <ToolButton title="Horizontal rule" disabled={disabled} onClick={() => chain().setHorizontalRule().run()}><HorizontalRuleIcon fontSize="small" /></ToolButton>}
      {!compact && <ToolButton title="Footnote" disabled={disabled}
        onClick={() => chain().insertContent({ type: 'footnote', content: [{ type: 'text', text: 'Footnote' }] }).run()}><sup style={{ fontWeight: 700, fontSize: 12 }}>1</sup></ToolButton>}
      {page && (
        <>
          {sep}
          <ToolButton title="Page break (Ctrl+Enter)" disabled={disabled} onClick={() => chain().setPageBreak().run()}><InsertPageBreakIcon fontSize="small" /></ToolButton>
          <Button size="small" disabled={disabled} onMouseDown={(e) => e.preventDefault()} onClick={() => chain().setSectionBreak().run()}>Section break</Button>
          <ToolButton title="Table of contents" disabled={disabled} onClick={() => chain().insertTableOfContents().run()}><ListAltIcon fontSize="small" /></ToolButton>
          <ToolButton title="Headers and footers" disabled={!page.paged} onClick={page.onHeaders}><WebAssetIcon fontSize="small" /></ToolButton>
          <ToolButton title="Page setup" onClick={page.onSetup}><ArticleOutlinedIcon fontSize="small" /></ToolButton>
        </>
      )}
      <ToolButton title="Clear formatting" disabled={disabled} onClick={() => chain().unsetAllMarks().clearNodes().run()}><FormatClearIcon fontSize="small" /></ToolButton>
      <Box sx={{ flex: 1 }} />
      {extra}
      {mode && (
        <ToolButton title={mode.blocks ? 'Block mode: switch to page mode' : 'Switch to block mode'} active={mode.blocks} disabled={disabled} onClick={mode.onToggle}>
          <ViewAgendaOutlinedIcon fontSize="small" />
        </ToolButton>
      )}
      {page && <ToolButton title="Print or save as PDF" disabled={!page.paged} onClick={page.onPrint}><PrintIcon fontSize="small" /></ToolButton>}
      {!page && onPrint && <ToolButton title="Print or save as PDF" onClick={onPrint}><PrintIcon fontSize="small" /></ToolButton>}
      <ToolButton title="Find and replace (Ctrl+F)" onClick={onFind}><SearchIcon fontSize="small" /></ToolButton>
      {!compact && <ToolButton title="Outline" active={outline} onClick={onOutline}><TocIcon fontSize="small" /></ToolButton>}

      <Popover open={!!palette} anchorEl={palette?.anchor} onClose={() => setPalette(undefined)} anchorOrigin={{ vertical: 'bottom', horizontal: 'left' }}>
        <Stack direction="row" spacing={0.5} sx={{ p: 1 }}>
          {(palette?.what === 'color' ? colours : highlights).map((c) => (
            <Box key={c} component="button" aria-label={c} onClick={() => {
              if (palette?.what === 'color') chain().setColor(c).run()
              else chain().toggleHighlight({ color: c }).run()
              setPalette(undefined)
            }} sx={{ width: 22, height: 22, borderRadius: '50%', border: 1, borderColor: 'divider', bgcolor: c, cursor: 'pointer', p: 0 }} />
          ))}
          <Button size="small" onClick={() => {
            if (palette?.what === 'color') chain().unsetColor().run()
            else chain().unsetHighlight().run()
            setPalette(undefined)
          }}>None</Button>
        </Stack>
      </Popover>
      {ask && <AskUrl editor={editor} onClose={() => setAsk(false)} />}
      {picture && <PictureDialog editor={editor} onClose={() => setPicture(false)} />}
      <Snackbar open={!!problem} autoHideDuration={8000} onClose={() => setProblem('')} message={problem} />
    </Stack>
  )
}

// Asks for a link's address, or a heading of the document to go to
function AskUrl({ editor, onClose }: { editor: Editor; onClose(): void }) {
  // Under the words it is for
  const [at] = useState(() => editor.view.coordsAtPos(editor.state.selection.from))
  const [url, setUrl] = useState(String(editor.getAttributes('link').href ?? ''))
  const places = useMemo(() => linkableHeadings(editor.state.doc), [editor])
  const apply = () => {
    const chain = editor.chain().focus()
    const href = typedAddress(url)
    const words = places.find((h) => h.href === href)?.text ?? href
    // With nothing selected, the link is written where the cursor is
    if (href && editor.state.selection.empty && !editor.isActive('link')) chain.insertContent({ type: 'text', text: words, marks: [{ type: 'link', attrs: { href } }] }).unsetMark('link').run()
    else if (href) chain.extendMarkRange('link').setLink({ href }).run()
    else chain.extendMarkRange('link').unsetLink().run()
    onClose()
  }
  return (
    <Popover open anchorReference="anchorPosition" anchorPosition={{ top: at.bottom + 4, left: at.left }} onClose={onClose}>
      <Stack spacing={1} sx={{ p: 1.5, width: 340 }} component="form" onSubmit={(e) => (e.preventDefault(), apply())}>
        <Autocomplete freeSolo size="small" options={places} inputValue={url} onInputChange={(_e, v) => setUrl(v)}
          getOptionLabel={(h) => (typeof h === 'string' ? h : h.href)}
          filterOptions={(list, { inputValue }) => {
            const words = inputValue.replace(/^#/, '').trim().toLowerCase()
            return list.filter((h) => h.text.toLowerCase().includes(words) || h.href.includes(words))
          }}
          renderOption={({ key: _key, ...props }, h) => <Box component="li" {...props} key={h.href} style={{ paddingLeft: 8 + h.level * 12 }}>{h.text}</Box>}
          renderInput={(params) => <TextField {...params} autoFocus label={places.length > 0 ? 'Address, or a heading of this document' : 'Address'} placeholder="https://" />} />
        <Stack direction="row" spacing={1} sx={{ justifyContent: 'flex-end' }}>
          {editor.isActive('link') && <Button size="small" color="error" onClick={() => (setUrl(''), editor.chain().focus().extendMarkRange('link').unsetLink().run(), onClose())}>Remove</Button>}
          <Button size="small" onClick={onClose}>Cancel</Button>
          <Button size="small" variant="contained" type="submit">Apply</Button>
        </Stack>
      </Stack>
    </Popover>
  )
}

function FindPanel({ editor, readOnly, onClose, onMore }: { editor: Editor; readOnly: boolean; onClose(): void; onMore?(text: string): void }) {
  const [query, setQuery] = useState('')
  const [replace, setReplace] = useState('')
  const [options, setOptions] = useState<FindOptions>({})
  const [matches, setMatches] = useState<Range[]>([])
  const [current, setCurrent] = useState(-1)

  // Finds again as the query, the options or the document change
  useEffect(() => {
    const find = () => {
      const found = findInBlocks(textBlocks(editor.state.doc), query, options)
      setMatches(found)
      setCurrent((c) => (found.length === 0 ? -1 : Math.min(Math.max(c, 0), found.length - 1)))
    }
    find()
    editor.on('update', find)
    return () => {
      editor.off('update', find)
    }
  }, [editor, query, options])

  useEffect(() => {
    editor.view.dispatch(editor.state.tr.setMeta(findKey, { matches, current }).setMeta('addToHistory', false))
  }, [editor, matches, current])
  useEffect(() => () => {
    if (!editor.isDestroyed) editor.view.dispatch(editor.state.tr.setMeta(findKey, { matches: [], current: -1 }))
  }, [editor])

  const go = (backwards: boolean) => {
    const pos = current >= 0 ? (backwards ? matches[current].from : matches[current].to) : editor.state.selection.from
    const i = nextMatch(matches, pos, backwards)
    if (i < 0) return
    setCurrent(i)
    editor.commands.setTextSelection(matches[i])
    editor.commands.scrollIntoView()
  }
  const replaceOne = () => {
    const m = matches[current]
    if (!m) return
    editor.chain().insertContentAt(m, replace).run()
  }
  const replaceAll = () => {
    if (matches.length === 0) return
    let tr = editor.state.tr
    for (const m of replacements(matches)) tr = replace ? tr.insertText(replace, m.from, m.to) : tr.delete(m.from, m.to)
    editor.view.dispatch(tr)
  }

  return (
    <Stack direction="row" spacing={1} sx={{ px: 1, py: 0.5, borderBottom: 1, borderColor: 'divider', alignItems: 'center', flexWrap: 'wrap' }} role="search">
      <InputBase autoFocus placeholder="Find" value={query} onChange={(e) => setQuery(e.target.value)} inputProps={{ 'aria-label': 'Find' }}
        onKeyDown={(e) => {
          if (e.key === 'Enter') (e.preventDefault(), go(e.shiftKey))
          if (e.key === 'Escape') onClose()
        }} sx={{ border: 1, borderColor: 'divider', borderRadius: 1, px: 1, fontSize: 14, width: 180 }} />
      <Typography variant="caption" color="text.secondary" sx={{ minWidth: 56 }} data-find-count>
        {query ? (matches.length ? `${current + 1} of ${matches.length}` : 'No results') : ''}
      </Typography>
      <IconButton size="small" aria-label="Previous match" onClick={() => go(true)} disabled={!matches.length}><KeyboardArrowUpIcon fontSize="small" /></IconButton>
      <IconButton size="small" aria-label="Next match" onClick={() => go(false)} disabled={!matches.length}><KeyboardArrowDownIcon fontSize="small" /></IconButton>
      {!readOnly && (
        <>
          <InputBase placeholder="Replace with" value={replace} onChange={(e) => setReplace(e.target.value)} inputProps={{ 'aria-label': 'Replace with' }}
            sx={{ border: 1, borderColor: 'divider', borderRadius: 1, px: 1, fontSize: 14, width: 160 }} />
          <Button size="small" onClick={replaceOne} disabled={current < 0}>Replace</Button>
          <Button size="small" onClick={replaceAll} disabled={!matches.length}>Replace all</Button>
        </>
      )}
      <FormControlLabel label={<Typography variant="caption">Match case</Typography>}
        control={<Checkbox size="small" checked={!!options.caseSensitive} onChange={(_, c) => setOptions((o) => ({ ...o, caseSensitive: c }))} />} />
      <FormControlLabel label={<Typography variant="caption">Whole words</Typography>}
        control={<Checkbox size="small" checked={!!options.wholeWord} onChange={(_, c) => setOptions((o) => ({ ...o, wholeWord: c }))} />} />
      {onMore && <Button size="small" onClick={() => onMore(query)}>Look everywhere</Button>}
      <Box sx={{ flex: 1 }} />
      <IconButton size="small" aria-label="Close find" onClick={onClose}><CloseIcon fontSize="small" /></IconButton>
    </Stack>
  )
}

function Outline({ editor }: { editor: Editor }) {
  useEditorTick(editor)
  const list: Heading[] = headings(editor.state.doc)
  return (
    <Box sx={{ width: 220, flexShrink: 0, borderRight: 1, borderColor: 'divider', overflow: 'auto' }} aria-label="Outline">
      <Typography variant="overline" sx={{ px: 1.5, display: 'block' }}>Outline</Typography>
      {list.length === 0 && <Typography variant="caption" color="text.secondary" sx={{ px: 1.5 }}>Headings appear here.</Typography>}
      <List dense disablePadding>
        {list.map((h) => (
          <ListItemButton key={`${h.pos}`} sx={{ pl: 1.5 + (h.level - 1) * 1.5, py: 0.25 }} onClick={() => {
            editor.chain().focus().setTextSelection(h.pos + 1).scrollIntoView().run()
          }}>
            <ListItemText primary={h.text || 'Untitled'} slotProps={{ primary: { noWrap: true, sx: { fontSize: 13, fontWeight: h.level === 1 ? 600 : 400 } } }} />
          </ListItemButton>
        ))}
      </List>
    </Box>
  )
}
