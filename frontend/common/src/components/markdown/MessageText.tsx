// A chat message's Markdown (forge 68z-1), drawn from messageTree as plain
// elements: no HTML of the writer's is ever set, a link opens only a safe
// address (links.ts), and a picture is a link to itself, unless images says
// its writer may show one to every reader's browser.

import { useEffect, useMemo, useState, type ReactNode } from 'react'
import { alpha, Box, Checkbox, Link } from '@mui/material'
import type { Theme } from '@mui/material'
import { codeColors } from '../../theme/look.ts'
import { openOutside } from './links.ts'
import { headingCase, messageTree, type Block, type Inline } from './messageTree.ts'

const mono = 'ui-monospace, SFMono-Regular, Menlo, Consolas, monospace'

// messageTextSx is how a message's text looks, in the list and while it is
// written (RichMessageEditor)
export const messageTextSx = (theme: Theme) => {
  const code = codeColors(theme)
  const codeBg = alpha(theme.palette.text.primary, 0.08)
  return {
    typography: 'body1',
    lineHeight: 1.6,
    overflowWrap: 'anywhere',
    '& p, & ul, & ol, & pre, & blockquote, & table, & h1, & h2, & h3, & h4, & h5, & h6': { m: 0 },
    '& > * + *, & blockquote > * + *': { mt: '0.5em !important' },
    // a heading stands apart from what it follows, as in a document
    '& > * + :is(h1, h2, h3, h4, h5, h6)': { mt: '1.1em !important' },
    '& ul, & ol': { pl: '1.6em' },
    '& li > input, & li > span.MuiCheckbox-root': { ml: '-1.4em' },
    '& h1, & h2, & h3, & h4, & h5, & h6': { letterSpacing: theme.typography.h6.letterSpacing },
    '& h1': { fontSize: '1.4em', lineHeight: 1.3 },
    '& h2': { fontSize: '1.25em', lineHeight: 1.3 },
    '& h3': { fontSize: '1.1em', lineHeight: 1.4 },
    '& h4, & h5, & h6': { fontSize: '1em' },
    '& blockquote': { borderLeft: `3px solid ${theme.palette.divider}`, pl: '12px', color: 'text.secondary' },
    '& hr': { border: 0, borderTop: `1px solid ${theme.palette.divider}`, width: '100%' },
    '& a': { color: 'primary.main', textDecoration: 'underline', cursor: 'pointer' },
    '& code': { display: 'inline', color: 'inherit', fontFamily: mono, fontSize: '0.875em', bgcolor: codeBg, borderRadius: '4px', px: '4px', py: '1px' },
    '& pre': { fontFamily: mono, fontSize: '0.875em', lineHeight: 1.5, bgcolor: codeBg, borderRadius: '6px', p: '8px 12px', overflowX: 'auto', whiteSpace: 'pre', overflowWrap: 'normal' },
    '& pre code': { fontSize: 'inherit', bgcolor: 'transparent', p: 0 },
    '& table': { borderCollapse: 'collapse', display: 'block', overflowX: 'auto' },
    '& th, & td': { border: `1px solid ${theme.palette.divider}`, px: '8px', py: '4px', textAlign: 'left' },
    '& .tok-keyword': { color: code.keyword },
    '& .tok-string, & .tok-string2': { color: code.string },
    '& .tok-comment': { color: 'text.secondary', fontStyle: 'italic' },
    '& .tok-number, & .tok-bool': { color: code.number },
    '& .tok-typeName, & .tok-className': { color: code.type },
  }
}

export default function MessageText({ text, onLink, images = false }: {
  text: string
  // hears a workbench: link; without it such a link is its label alone
  onLink?: (href: string) => void
  images?: boolean
}) {
  const tree = useMemo(() => messageTree(text), [text])
  const draw: Draw = { onLink, images }
  return (
    <Box sx={messageTextSx} data-message-text>
      {tree.map((b, i) => <Fragment key={i} b={b} draw={draw} />)}
    </Box>
  )
}

interface Draw {
  onLink?: (href: string) => void
  images: boolean
}

function Fragment({ b, draw, tight }: { b: Block; draw: Draw; tight?: boolean }): ReactNode {
  switch (b.t) {
    case 'p':
      return tight ? <>{inline(b.c, draw)}</> : <p>{inline(b.c, draw)}</p>
    case 'h': {
      const Tag = `h${b.level}` as 'h1'
      return <Tag>{inline(headingCase(b.c), draw)}</Tag>
    }
    case 'quote':
      return <blockquote>{b.b.map((x, i) => <Fragment key={i} b={x} draw={draw} />)}</blockquote>
    case 'ul':
    case 'ol': {
      const items = b.items.map((item, i) => (
        <li key={i} style={item.checked === undefined ? undefined : { listStyle: 'none' }}>
          {item.checked !== undefined && <Checkbox size="small" checked={item.checked} disabled sx={{ p: 0, mr: 0.5 }} />}
          {item.b.map((x, j) => <Fragment key={j} b={x} draw={draw} tight={j === 0} />)}
        </li>
      ))
      return b.t === 'ol' ? <ol start={b.start}>{items}</ol> : <ul>{items}</ul>
    }
    case 'code':
      return <CodeBlock lang={b.lang} text={b.text} />
    case 'hr':
      return <hr />
    case 'table':
      return (
        <table>
          <thead><tr>{b.head.map((c, i) => <th key={i}>{inline(c, draw)}</th>)}</tr></thead>
          <tbody>{b.rows.map((r, i) => <tr key={i}>{r.map((c, j) => <td key={j}>{inline(c, draw)}</td>)}</tr>)}</tbody>
        </table>
      )
  }
}

function inline(c: Inline[], draw: Draw): ReactNode[] {
  return c.map((x, i) => {
    if (typeof x === 'string') return x
    switch (x.t) {
      case 'b':
        return <strong key={i}>{inline(x.c, draw)}</strong>
      case 'i':
        return <em key={i}>{inline(x.c, draw)}</em>
      case 's':
        return <s key={i}>{inline(x.c, draw)}</s>
      case 'code':
        return <code key={i}>{x.text}</code>
      case 'br':
        return <br key={i} />
      case 'img':
        if (draw.images && /^https:/i.test(x.src)) return <Box key={i} component="img" src={x.src} alt={x.alt} referrerPolicy="no-referrer" sx={{ maxWidth: '100%' }} />
        return <Anchor key={i} href={x.src} draw={draw}>{x.alt || x.src}</Anchor>
      case 'a':
        return <Anchor key={i} href={x.href} draw={draw}>{inline(x.c, draw)}</Anchor>
    }
  })
}

function Anchor({ href, draw, children }: { href: string; draw: Draw; children: ReactNode }) {
  const inside = /^workbench:/i.test(href)
  if (inside && !draw.onLink) return <>{children}</>
  return (
    <Link href={inside ? '#' : href} target={inside ? undefined : '_blank'} rel="noopener noreferrer nofollow" title={inside ? undefined : href}
      onClick={(e) => {
        e.preventDefault()
        e.stopPropagation()
        if (inside) draw.onLink?.(href)
        else openOutside(href)
      }}>
      {children}
    </Link>
  )
}

// Code is shown at once, and coloured when its language is known and loaded
function CodeBlock({ lang, text }: { lang: string; text: string }) {
  const [coloured, setColoured] = useState<{ of: string; parts: ReactNode[] }>()
  const of = lang + '\n' + text
  useEffect(() => {
    if (!lang || text.length > 20000) return
    let alive = true
    colour(lang, text).then((parts) => alive && parts && setColoured({ of, parts }), () => {}) // uncoloured is fine
    return () => {
      alive = false
    }
  }, [lang, text, of])
  return <pre data-lang={lang || undefined}><code>{coloured?.of === of ? coloured.parts : text}</code></pre>
}

async function colour(lang: string, text: string): Promise<ReactNode[] | undefined> {
  const [{ LanguageDescription }, { languages }, { classHighlighter, highlightCode }] = await Promise.all([
    import('@codemirror/language'), import('@codemirror/language-data'), import('@lezer/highlight'),
  ])
  const found = LanguageDescription.matchLanguageName(languages, lang, false)
  if (!found) return undefined
  const { language } = await found.load()
  const parts: ReactNode[] = []
  highlightCode(text, language.parser.parse(text), classHighlighter,
    (s, classes) => parts.push(classes ? <span key={parts.length} className={classes}>{s}</span> : s),
    () => parts.push('\n'))
  return parts
}
