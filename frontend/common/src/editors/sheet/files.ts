// Excel and .csv files into a spreadsheet and out of it (forge 80a-4)

import type { EditorRegistry } from '../../pages/workbench/EditorRegistry.ts'
import { ServiceError } from '../../services/http/client.ts'
import { Sheets } from '../../services/Sheets.ts'
import { Volume } from '../../services/Volume.ts'
import { fromBook, toBook, type Left } from '../../sheets/book.ts'
import { fromCsv, toCsv } from '../../sheets/csv.ts'
import { sheetLabel, Workbook, type SheetFile } from '../../sheets/workbook.ts'
import { cleanBase } from '../volume/adding.ts'
import { arrive } from './arrivals.ts'
import { openSheet } from './openSheet.ts'

// What a file picker offers
export const accepts = '.xlsx,.xlsm,.csv,.tsv,.txt,text/csv,application/vnd.openxmlformats-officedocument.spreadsheetml.sheet'
const excel = /\.(xlsx|xlsm|xltx|xltm|xls|xlsb)$/i
const words = /\.(csv|tsv|tab|txt)$/i
const mostExcel = 10 << 20
const mostWords = 30 << 20
const mostFile = 5 << 20 // a Volume's file (backend volumeservice.MaxDocumentBytes)

// Whether a file dropped on a folder is to be a spreadsheet: a .txt may be anything
export const takes = (file: File) => /\.(xlsx|xlsm|xltx|xltm|xls|xlsb|csv|tsv|tab)$/i.test(file.name)
const stem = (name: string) => name.replace(/\.[^.]*$/, '')

// A file as sheets, and what did not come through. Throws why it cannot be.
export async function readFile(file: File): Promise<{ file: SheetFile; left: Left[] }> {
  if (/\.(xls|xlsb)$/i.test(file.name)) throw new Error('This is an older kind of Excel file. Save it in Excel as .xlsx, and bring that in')
  if (excel.test(file.name)) {
    if (!Sheets.excel()) throw new Error('Excel files cannot be read here. Save it in Excel as .csv, and bring that in')
    if (file.size > mostExcel) throw new Error('This file is larger than the 10 MB that can be read')
    return fromBook(await Sheets.readExcel(file))
  }
  if (!words.test(file.name)) throw new Error('This takes Excel files (.xlsx) and .csv files')
  if (file.size > mostWords) throw new Error('This file is larger than the 30 MB that can be read')
  const made = fromCsv(new Uint8Array(await file.arrayBuffer()), sheetLabel(stem(file.name), () => false), /\.(tsv|tab)$/i.test(file.name) ? '\t' : undefined)
  if (typeof made === 'string') throw new Error(made)
  return { file: made, left: [] }
}

function download(content: Blob, name: string) {
  const a = document.createElement('a')
  a.href = URL.createObjectURL(content)
  a.download = name.replace(/[\\/:*?"<>|]/g, ' ').trim()
  a.click()
  setTimeout(() => URL.revokeObjectURL(a.href), 60_000)
}

export async function downloadExcel(w: Workbook, name: string) {
  download(await Sheets.writeExcel(toBook(w)), `${name}.xlsx`)
}

export function downloadCsv(w: Workbook, sheet: string, name: string) {
  const all = w.sheets()
  download(new Blob([toCsv(w, sheet)], { type: 'text/csv' }), `${name}${all.length > 1 ? ` - ${w.sheetName(sheet)}` : ''}.csv`)
}

// Puts a file's sheets in after those of an open workbook: the first of
// them, and what did not come through
export async function bringIn(w: Workbook, file: File): Promise<{ sheet: string; left: Left[] }> {
  const read = await readFile(file)
  if (JSON.stringify(read.file).length + w.save().length > mostFile * 0.8) throw new Error('With this file in it, the spreadsheet would be larger than one can be')
  const why = w.addFile(read.file)
  if (why) throw new Error(why)
  return { sheet: read.file.sheets[0].id, left: read.left }
}

// Makes a Volume's spreadsheet of a file, in the folder at path, and opens it
export async function newSheetFrom(registry: EditorRegistry, path: readonly string[], file: File) {
  const read = await readFile(file)
  // worked out once here, so that search finds the figures before anybody edits it
  const w = new Workbook()
  let content: string
  try {
    if (!w.load(JSON.stringify(read.file))) throw new Error('This file has more in it than a spreadsheet takes')
    content = w.save()
  } finally {
    w.destroy()
  }
  if (new Blob([content]).size > mostFile) throw new Error('This file has more in it than the 5 MB a spreadsheet takes')
  const base = cleanBase(stem(file.name).replace(/^\.+|[/\\]/g, ' ')) ?? 'Spreadsheet'
  for (let n = 1; ; n++) {
    const name = n === 1 ? base : `${base} (${n})`
    try {
      await Volume.createFile({ path: { folders: [...path, name] }, type: 'sheet', content })
    } catch (e) {
      if (e instanceof ServiceError && e.errorCode === 'file_exists' && n < 100) continue
      throw e
    }
    const fileId = await openSheet(registry, [...path, name])
    if (fileId && read.left.length) arrive(fileId, { left: read.left })
    return
  }
}
