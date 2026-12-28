import { useEffect, useRef, useState } from 'react'
import { Box } from '@mui/material'

// Google's Search Suggestions under a reply that rests on Google Search
// (forge 67d). Google asks for its HTML as it came, so nothing is changed or
// restyled: it is drawn in a frame where no script runs and nothing is
// loaded, and its links open in a new tab. The frame is same-origin only for
// this page to size it.
const head =
  '<!doctype html><html><head><meta charset="utf-8">' +
  `<meta http-equiv="Content-Security-Policy" content="default-src 'none'; style-src 'unsafe-inline'; img-src data:; form-action 'none'">` +
  '<base target="_blank"><style>html,body{margin:0;background:transparent}</style></head><body>'

function SearchSuggestions({ html }: { html: string }) {
  const frame = useRef<HTMLIFrameElement>(null)
  const [height, setHeight] = useState(60)
  useEffect(() => {
    const el = frame.current
    if (!el) return
    let observer: ResizeObserver | undefined
    const measure = () => {
      const body = el.contentDocument?.body
      if (!body) return
      observer?.disconnect()
      observer = new ResizeObserver(() => setHeight(Math.min(400, Math.ceil(body.scrollHeight))))
      observer.observe(body)
    }
    el.addEventListener('load', measure)
    measure()
    return () => {
      el.removeEventListener('load', measure)
      observer?.disconnect()
    }
  }, [html])
  return (
    <Box
      component="iframe"
      ref={frame}
      title="Google Search suggestions"
      sandbox="allow-same-origin allow-popups allow-popups-to-escape-sandbox"
      referrerPolicy="no-referrer"
      srcDoc={`${head}${html}</body></html>`}
      sx={{ display: 'block', width: '100%', height, border: 0, colorScheme: 'normal' }}
    />
  )
}

export default SearchSuggestions
