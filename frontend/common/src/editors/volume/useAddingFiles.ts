import { useCallback, useEffect, useRef, useState } from 'react'
import { newUpload } from '../../services/http/pieces.ts'
import { ServiceError, Volume, type Taken } from '../../services/Volume.ts'
import { refusal, taken, type Named } from './adding.ts'

export interface Adding {
  key: number
  file: File
  folder: readonly string[] // where it goes, whatever folder is shown by then
  upload: string
  state: 'waiting' | 'sending' | 'asking' | 'failed'
  sent?: boolean // its pieces are all there, so an answer sends nothing again
  answer: Taken
  done: number // 0 to 1
  error?: string
  again?: boolean // whether trying again may work
}

// Adds files to a Volume one after another: a name that is taken waits for an
// answer while the others go on, and each can be stopped
export function useAddingFiles(onAdded: () => void) {
  const [items, setItems] = useState<Adding[]>([])
  const all = useRef<Adding[]>([])
  const next = useRef(1)
  const running = useRef<{ key: number; stop: AbortController }>(undefined)
  const added = useRef(onAdded)
  useEffect(() => {
    added.current = onAdded
  }, [onAdded])

  const change = useCallback((key: number, set: Partial<Adding> | null) => {
    all.current = set ? all.current.map((i) => (i.key === key ? { ...i, ...set } : i)) : all.current.filter((i) => i.key !== key)
    setItems(all.current)
  }, [])

  const run = useCallback(async () => {
    if (running.current) return
    for (;;) {
      const item = all.current.find((i) => i.state === 'waiting')
      if (!item) return
      const stop = new AbortController()
      running.current = { key: item.key, stop }
      change(item.key, { state: 'sending', error: undefined })
      try {
        if (!item.sent) {
          await Volume.sendFile(item.folder, item.file, item.upload, { signal: stop.signal, onProgress: (done) => change(item.key, { done }) })
          change(item.key, { sent: true })
        }
        stop.signal.throwIfAborted()
        await Volume.addFile({ path: { folders: [...item.folder] }, name: item.file.name, upload: item.upload, size: item.file.size, taken: item.answer })
        change(item.key, null)
        added.current()
      } catch (err) {
        const code = err instanceof ServiceError ? err.errorCode : undefined
        if (stop.signal.aborted) change(item.key, null)
        else if (code === 'file_exists') change(item.key, { state: 'asking' })
        else {
          const status = err instanceof ServiceError ? err.status : 0
          // What arrived incomplete is sent again; what is refused for what it is is not
          const again = status === 0 || status >= 500 || code === 'bad_upload'
          change(item.key, { state: 'failed', error: err instanceof Error ? err.message : String(err), again, sent: item.sent && code !== 'bad_upload' })
        }
      } finally {
        running.current = undefined
      }
    }
  }, [change])

  // add takes files for folder, whose files are listed; replacing names the
  // one they take the place of (a single file), whatever theirs is called
  const add = useCallback((files: readonly File[], folder: readonly string[], listed: readonly Named[], maxFile: number | undefined, replacing?: string) => {
    const more = files.map((picked): Adding => {
      const file = replacing ? new File([picked], replacing, { type: picked.type }) : picked
      const error = refusal(picked, maxFile) ?? undefined
      const state = error ? 'failed' : !replacing && taken(file.name, listed) ? 'asking' : 'waiting'
      return { key: next.current++, file, folder, upload: newUpload(), state, answer: replacing ? 'replace' : '', done: 0, error }
    })
    all.current = [...all.current, ...more]
    setItems(all.current)
    void run()
  }, [run])

  const answer = useCallback((key: number, how: Taken) => {
    change(key, { state: 'waiting', answer: how })
    void run()
  }, [change, run])

  const retry = useCallback((key: number) => {
    change(key, { state: 'waiting', done: 0 })
    void run()
  }, [change, run])

  // stop ends one being sent, and takes any other off the list
  const stop = useCallback((key: number) => {
    if (running.current?.key === key) running.current.stop.abort()
    else change(key, null)
  }, [change])

  return { items, add, answer, retry, stop }
}
