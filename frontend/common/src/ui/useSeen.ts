// Tells a UI session whether somebody can see its page (forge 099-113): not
// while its tab is behind another in the layout, nor while the browser's
// window or tab is hidden. A tab behind another stays mounted, so without
// this a channel in one marks what comes in as read.

import { useEffect } from 'react'
import type { UiSession } from './UiSession.ts'

export function useSeen(session: UiSession, el: HTMLElement | null) {
  useEffect(() => {
    if (!el) return
    let inView: boolean | undefined
    const tell = () => {
      if (inView !== undefined) session.setSeen(inView && document.visibilityState !== 'hidden')
    }
    const watch = new IntersectionObserver((entries) => {
      inView = entries[entries.length - 1].isIntersecting
      tell()
    })
    watch.observe(el)
    document.addEventListener('visibilitychange', tell)
    return () => {
      watch.disconnect()
      document.removeEventListener('visibilitychange', tell)
    }
  }, [session, el])
}
