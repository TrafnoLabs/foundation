// What a sheet does with files (forge 80a-4): one brought in or dropped on
// it, and what there is to say afterwards

import { useCallback, useEffect, useState, type DragEvent } from 'react'
import type { Left } from '../../sheets/book.ts'
import type { SheetController } from '../../sheets/controller.ts'
import { placeOfLines } from '../../sheets/lines.ts'
import { onArrival, takeArrival } from './arrivals.ts'
import { bringIn } from './files.ts'

export interface SheetFiles {
  busy: boolean
  over: boolean // a file is held over the sheet
  failed: boolean
  problem: string // kept while what says it goes away, as left is
  told: boolean
  left: Left[]
  run(f: () => Promise<void> | void): void
  bring(file: File | undefined): void
  close(): void
  drop: { onDragOver(e: DragEvent): void; onDragLeave(e: DragEvent): void; onDrop(e: DragEvent): void }
}

export function useSheetFiles(c: SheetController, fileId: string): SheetFiles {
  const [busy, setBusy] = useState(false)
  const [over, setOver] = useState(false)
  const [problem, setProblem] = useState('')
  const [left, setLeft] = useState<Left[]>([])
  const [showing, setShowing] = useState<'left' | 'problem'>()
  const run = useCallback((f: () => Promise<void> | void) => {
    setBusy(true)
    setShowing(undefined)
    // drawn as busy before a large workbook is written
    setTimeout(() => {
      Promise.resolve().then(f).catch((e: unknown) => {
        const why = e instanceof Error ? e.message : String(e)
        setProblem(why.charAt(0).toUpperCase() + why.slice(1))
        setShowing('problem')
      }).finally(() => setBusy(false))
    }, 30)
  }, [])
  const tell = useCallback((l?: Left[]) => {
    if (!l?.length) return
    setLeft(l)
    setShowing('left')
  }, [])
  const bring = useCallback((file: File | undefined) => {
    if (!file || c.readOnly) return
    run(async () => {
      const made = await bringIn(c.w, file)
      c.commit()
      c.open(made.sheet)
      tell(made.left)
    })
  }, [c, run, tell])
  // What was asked for before the workbook was here
  useEffect(() => {
    const take = () => {
      const a = takeArrival(fileId)
      tell(a?.left)
      const at = a?.lines && placeOfLines(c.w, ...a.lines)
      if (!at) return
      c.open(at.sheet)
      c.selectRange(at)
    }
    take()
    return onArrival(take)
  }, [c, fileId, tell])
  const files = (e: DragEvent) => !c.readOnly && Array.from(e.dataTransfer.types).includes('Files')
  return {
    busy, over, failed: showing === 'problem', problem, told: showing === 'left', left, run, bring,
    close: () => setShowing(undefined),
    drop: {
      onDragOver: (e) => {
        if (!files(e)) return
        e.preventDefault()
        setOver(true)
      },
      onDragLeave: (e) => {
        if (!e.currentTarget.contains(e.relatedTarget as Node | null)) setOver(false)
      },
      onDrop: (e) => {
        if (!files(e)) return
        e.preventDefault()
        setOver(false)
        bring(e.dataTransfer.files[0])
      },
    },
  }
}
