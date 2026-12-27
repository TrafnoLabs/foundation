// The files being attached to a message (forge 68v-2): taken from the
// picker, a paste or a drop, uploaded at once with their progress, tried
// again on request, and given to the message when it is sent.

import { useCallback, useEffect, useRef, useState, type RefObject } from 'react'
import { useLiveTenant } from '../../../live/useQuery.ts'
import { MessageFiles } from '../../../services/MessageFiles.ts'
import { Records, type FileRef } from '../../../services/Records.ts'
import { isPicture, pastedName, photoSize, take } from './attachments.ts'

export interface Attachment {
  key: number
  file: File
  preview?: string // an object URL of a picture
  progress: number // 0 to 1
  ref?: FileRef
  error?: string
}

// redraw draws a JPEG again at most 2560 px on its longer side: smaller,
// and without the camera's hidden details, where it was taken among them.
export async function redraw(file: File): Promise<File> {
  if (file.type !== 'image/jpeg') return file
  const bitmap = await createImageBitmap(file, { imageOrientation: 'from-image' })
  const { width, height } = photoSize(bitmap.width, bitmap.height)
  const canvas = document.createElement('canvas')
  canvas.width = width
  canvas.height = height
  canvas.getContext('2d')!.drawImage(bitmap, 0, 0, width, height)
  bitmap.close()
  const blob = await new Promise<Blob | null>((done) => canvas.toBlob(done, 'image/jpeg', 0.88))
  // never the original instead: it would carry where the photo was taken
  if (!blob) throw new Error('This photo could not be read.')
  return new File([blob], file.name, { type: 'image/jpeg' })
}

// nearest tells whether zone is the attach place closest to where a file
// was dropped or pasted, so of a channel's box and a thread's only one
// takes it.
function nearest(target: EventTarget | null, zone: HTMLElement | null): boolean {
  if (!zone) return false
  for (let el = target instanceof Element ? target : null; el; el = el.parentElement) {
    const found = el.matches('[data-attach]') ? el : el.querySelector('[data-attach]')
    if (found) return found === zone
  }
  return false
}

const hasFiles = (d: DataTransfer | null) => !!d && Array.from(d.types).includes('Files')

// useAttachments uploads for channel's messages, or, with no channel, for
// entity's file fields. zone is the element marked data-attach.
export function useAttachments({ entity, channel, enabled, zone }: { entity: string; channel: string; enabled: boolean; zone: RefObject<HTMLElement | null> }) {
  const tenant = useLiveTenant()
  const [items, setItems] = useState<Attachment[]>([])
  const [refused, setRefused] = useState('')
  const [over, setOver] = useState(false)
  const next = useRef(1)
  const held = useRef<Attachment[]>([])
  held.current = items

  const touched = useRef(false) // the person added or removed one

  // start shows the files a message already has, such as a draft post's
  // (forge 68z-3), until the person changes them
  const start = useCallback((refs: FileRef[]) => {
    if (touched.current) return
    setItems(refs.map((ref) => ({ key: next.current++, file: new File([], ref.name, { type: ref.contentType }), progress: 1, ref })))
  }, [])

  const change = useCallback((key: number, set: Partial<Attachment>) => setItems((all) => all.map((a) => (a.key === key ? { ...a, ...set } : a))), [])

  const upload = useCallback(async (a: Attachment) => {
    change(a.key, { error: undefined, progress: 0 })
    try {
      const file = await redraw(a.file)
      const ref = channel
        ? await MessageFiles.upload(tenant, channel, file, (progress) => change(a.key, { progress }))
        : (await Records.upload(entity, file)).file
      change(a.key, { ref, progress: 1 })
    } catch (err) {
      change(a.key, { error: (err as Error).message || 'The upload failed.' })
    }
  }, [change, channel, entity, tenant])

  const add = useCallback((picked: File[]) => {
    if (picked.length === 0) return
    touched.current = true
    const taken = take(picked, held.current.length)
    setRefused(taken.refused)
    const added = taken.files.map((file): Attachment => ({ key: next.current++, file, progress: 0, preview: isPicture(file.type) ? URL.createObjectURL(file) : undefined }))
    held.current = [...held.current, ...added]
    setItems((all) => [...all, ...added])
    for (const a of added) void upload(a)
  }, [upload])

  const remove = useCallback((key: number) => {
    touched.current = true
    setItems((all) => all.filter((a) => {
      if (a.key === key && a.preview) URL.revokeObjectURL(a.preview)
      return a.key !== key
    }))
    setRefused('')
  }, [])

  const clear = useCallback(() => {
    for (const a of held.current) if (a.preview) URL.revokeObjectURL(a.preview)
    setItems([])
    setRefused('')
  }, [])

  useEffect(() => () => held.current.forEach((a) => a.preview && URL.revokeObjectURL(a.preview)), [])

  useEffect(() => {
    if (!enabled) return
    const mine = (e: Event, d: DataTransfer | null) => !e.defaultPrevented && hasFiles(d) && nearest(e.target, zone.current)
    const onPaste = (e: ClipboardEvent) => {
      if (!mine(e, e.clipboardData)) return
      const files = Array.from(e.clipboardData!.files)
      if (files.length === 0) return
      e.preventDefault()
      add(files.map((f) => new File([f], pastedName(f.name, new Date()), { type: f.type })))
    }
    const onDragOver = (e: DragEvent) => {
      const here = mine(e, e.dataTransfer)
      if (here) e.preventDefault()
      setOver(here)
    }
    const onLeave = (e: DragEvent) => { if (!e.relatedTarget) setOver(false) }
    const onDrop = (e: DragEvent) => {
      setOver(false)
      if (!mine(e, e.dataTransfer)) return
      e.preventDefault()
      add(Array.from(e.dataTransfer!.files))
    }
    document.addEventListener('paste', onPaste)
    document.addEventListener('dragover', onDragOver)
    document.addEventListener('dragleave', onLeave)
    document.addEventListener('drop', onDrop)
    return () => {
      document.removeEventListener('paste', onPaste)
      document.removeEventListener('dragover', onDragOver)
      document.removeEventListener('dragleave', onLeave)
      document.removeEventListener('drop', onDrop)
    }
  }, [enabled, add, zone])

  return {
    items,
    refused,
    over,
    refs: items.flatMap((a) => (a.ref ? [a.ref] : [])),
    // uploading, or failed and not yet removed: nothing is sent without
    // a file the person sees in the row
    waiting: items.some((a) => !a.ref),
    start,
    add,
    retry: (a: Attachment) => void upload(a),
    remove,
    clear,
  }
}

export type Attachments = ReturnType<typeof useAttachments>
