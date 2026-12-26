// While a theme is tried on (forge 82g-2): Keep or Go back, drawn in fixed
// colours, since the theme tried may be one nobody can read.

import { useEffect, useState } from 'react'
import { createPortal } from 'react-dom'
import { log } from '../logging/index.ts'
import { chooseThemes } from './setting.ts'
import { themeStore, useThemeState, type Trial } from './themeStore.ts'

const button = { font: '600 14px system-ui, sans-serif', padding: '10px 16px', minHeight: 44, borderRadius: 6, border: '1px solid #ffffff', cursor: 'pointer' }

export default function TrialBar() {
  const { trial } = useThemeState()
  return trial ? createPortal(<Bar trial={trial} />, document.body) : null
}

function Bar({ trial }: { trial: Trial }) {
  const [now, setNow] = useState(() => Date.now())
  const [failed, setFailed] = useState(false)
  useEffect(() => {
    const t = setInterval(() => setNow(Date.now()), 500)
    const onKey = (e: KeyboardEvent) => e.key === 'Escape' && themeStore.endTrial()
    addEventListener('keydown', onKey)
    return () => {
      clearInterval(t)
      removeEventListener('keydown', onKey)
    }
  }, [])
  const left = Math.max(0, Math.ceil((trial.ends - now) / 1000))
  const keep = async () => {
    try {
      await chooseThemes({ app: trial.theme.id })
      themeStore.kept(trial.theme.id)
    } catch (err) {
      log.In('theme').fromError(err).warn('cannot keep the theme')
      setFailed(true)
    }
  }
  return (
    <div role="alertdialog" aria-label="Trying on a theme" data-theme-trial
      style={{ position: 'fixed', left: '50%', bottom: 24, transform: 'translateX(-50%)', zIndex: 2147483000, display: 'flex', flexWrap: 'wrap', gap: 12, alignItems: 'center', maxWidth: 'calc(100vw - 32px)', boxSizing: 'border-box', padding: '12px 16px', borderRadius: 10, background: '#16202b', color: '#ffffff', font: '14px/1.4 system-ui, sans-serif', boxShadow: '0 8px 32px rgba(0, 0, 0, 0.5)', border: '1px solid #ffffff' }}>
      <span>{failed ? 'It could not be saved. ' : ''}Trying on “{trial.theme.title}”. Going back in {left} s.</span>
      <button type="button" autoFocus onClick={() => themeStore.endTrial()} style={{ ...button, background: '#16202b', color: '#ffffff' }}>Go back</button>
      <button type="button" onClick={() => void keep()} style={{ ...button, background: '#ffffff', color: '#16202b' }}>Keep</button>
    </div>
  )
}
