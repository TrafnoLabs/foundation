// The document a record's file field holds, such as a page's kept copy
// (Copy page to a file), shown read-only (forge 65e-1). Whoever may read the
// record may read it; its pictures are in the file itself.

import { useEffect, useState } from 'react'
import { Skeleton, Typography } from '@mui/material'
import { API_BASE, http } from '../../../services/http/client.ts'
import { fileUrl } from '../../../services/Records.ts'
import { StaticRichText } from './StaticRichText.tsx'

export interface DocFile { entity: string; record: string; field: string; id: string }

// docFileOf is doc.richText's file prop, or nothing while a part is missing
export function docFileOf(v: unknown): DocFile | undefined {
  if (!v || typeof v !== 'object') return undefined
  const f = v as Partial<DocFile>
  return f.entity && f.record && f.field && f.id ? { entity: f.entity, record: f.record, field: f.field, id: f.id } : undefined
}

export function FileRichText({ file, ...rest }: { file: DocFile; minHeight?: number; maxHeight?: number; onLink?(href: string): boolean | Promise<boolean> }) {
  const url = fileUrl(file.entity, file.record, file.field, file.id)
  const [read, setRead] = useState<{ url: string; doc?: Record<string, unknown> }>({ url: '' })
  useEffect(() => {
    let gone = false
    http.get<Blob>(url.slice(API_BASE.length), { responseType: 'blob', capture: false })
      .then(async ({ data }) => JSON.parse(await data.text()) as { doc?: Record<string, unknown> })
      .then(({ doc }) => { if (!gone) setRead({ url, doc }) }, () => { if (!gone) setRead({ url }) })
    return () => {
      gone = true
    }
  }, [url])
  if (read.url !== url) return <Skeleton variant="rounded" height={rest.minHeight ?? 160} />
  if (!read.doc) return <Typography variant="body2" color="text.secondary">This text could not be shown here.</Typography>
  return <StaticRichText value={read.doc} {...rest} />
}
