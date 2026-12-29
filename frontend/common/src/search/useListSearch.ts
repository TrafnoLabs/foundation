// Search in a list the browser holds (forge 89i, documentation/ListSearch.md):
// const { shown, box, needed } = useListSearch(agents, (a) => ({ id: a.id, title: a.name, text: a.description }))
// draws {needed && <ListSearchBox {...box} label="Search agents" />} over shown.

import { useMemo, useState } from 'react'
import { fuse, ListIndex, type SearchDoc } from './listIndex.ts'
import { useMeaning, type Meaning } from './meaning.ts'

export interface SearchBox {
  query: string
  onQuery: (query: string) => void
  meaning: Meaning
  found: number // items shown
}

export interface ListSearch<T> {
  shown: T[] // the items found, best first; every item while nothing is typed
  searching: boolean
  needed: boolean // whether the list is long enough to offer the search
  box: SearchBox
}

const nothing: SearchDoc[] = []

export function useListSearch<T>(items: readonly T[], docOf: (item: T) => SearchDoc, { min = 8, byMeaning = true }: { min?: number; byMeaning?: boolean } = {}): ListSearch<T> {
  const [query, setQuery] = useState('')
  const searching = query.trim() !== ''
  const all = searching ? items.map(docOf) : nothing
  // docOf makes new documents at each render: the index is made again only
  // when what they say changed
  const said = searching ? JSON.stringify(all) : ''
  const docs = useMemo(() => (said ? (JSON.parse(said) as SearchDoc[]) : nothing), [said])
  const index = useMemo(() => new ListIndex(docs), [docs])
  const keyword = useMemo(() => index.search(query), [index, query])
  const asked = useMeaning(query, byMeaning ? docs : nothing)
  // Words no model may be given are not offered to one
  const meaning = byMeaning ? asked : { ...asked, allowed: false }
  let shown = [...items]
  if (searching) {
    const byId = new Map(all.map((d, i) => [d.id, items[i]]))
    shown = (meaning.ids.length ? fuse(keyword, meaning.ids) : keyword).flatMap((id) => (byId.has(id) ? [byId.get(id) as T] : []))
  }
  return { shown, searching, needed: searching || items.length > min, box: { query, onQuery: setQuery, meaning, found: shown.length } }
}
