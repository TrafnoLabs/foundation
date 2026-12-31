// voice.ring (forge 63c-6b): the sound of a call that comes in, for as long
// as it is on the page with a call. A browser plays nothing on a page nobody
// has pressed anything on yet, so what the page shows must do without it.

import { useEffect } from 'react'
import type { RendererProps } from '../ui/points.ts'
import { ring } from './ring.ts'

export default function VoiceRing({ props }: RendererProps) {
  const on = typeof props.call === 'string' && props.call !== ''
  useEffect(() => (on ? ring() : undefined), [on])
  return null
}
