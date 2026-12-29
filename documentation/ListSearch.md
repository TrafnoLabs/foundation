# Searching a long list

Every list, table and dropdown that may grow long can be searched in place (forge 89i, `frontend/common/src/search/`). Typing narrows the list at once and orders it best first; the ✨ button also finds items by what they mean.

## Built in forge 89i

**The index** (`listIndex.ts`): BM25 over the items the browser already holds, made when someone starts typing and again only when the items say something else. An item is a `SearchDoc` `{id, title, keywords?, text?}`: its name counts most, then its keywords (an id, a kind, tags), then its description.

- Words are split at spaces, punctuation and camelCase, without accents, so `invoice remind` finds `billing.invoice.remind`.
- The start of a word, a part of one, another form of it (*reminding*, *reminder*) and one slip of the finger count too, each less than the word itself.
- While some item holds every word typed, only such items are shown.
- With equal scores the list's own order stays.

Nothing is stored and nothing is sent to the server, so a list is searched exactly as its person may see it.

**By meaning** (`meaning.ts`, `POST /ai/embed/rank`): off until someone turns it on, for every list in that browser (`localStorage`), since it calls the embedding model. It asks 350 ms after typing stops, from three letters, and joins its ranking with the keywords' by Reciprocal Rank Fusion. It is offered to who holds `retrieval.read`. When it fails, the keywords' result stays and the field says why. A list of words that may be closed to AI, such as a story bible's, passes `byMeaning: false` (forge 394b-2): it is then searched by its words only, and nothing of it is sent.

`embedservice.Rank {query, items, limit?}` takes at most 1000 items (the browser asks about a longer list in several requests) and gives the ten nearest at most, only those within a tenth of the best score. An item's vector is kept in memory by tenant, model and text (32 MB, the least used dropped first), so a list is embedded once; the query is embedded each time. The calls are recorded under the feature `list-search`, and the model policy checks them as any other embedding.

**Where it is, with nothing to do**:
- Dropdowns: `searchComponents` in an app's theme (`createTheme({components: searchComponents})`) puts a search over the options of every `Select`, `TextField select` and `mui.select` with more than eight, and makes every `Autocomplete` find its options with the index. Enter picks the first, ↓ goes to the options, Escape empties the search. On a phone the keyboard stays down until the field is tapped.
- `mui.list` and `mui.table`: a search above more than ten items. A list with sections becomes one ranked list, each item naming its section. A table searches what its cells say, asking the server for more pages while someone searches, up to 1000 rows; past that it says how many were searched. The prop `search: false` takes it away (navigation, or a page with its own search) and `search: true` shows it always.

**In an editor**:

```tsx
const { shown, needed, box } = useListSearch(agents, (a) => ({ id: a.id, title: a.name, keywords: a.id, text: a.description }))
{needed && <ListSearchBox {...box} label="Search agents" />}
{shown.map(…)}
```

`needed` is true from nine items (`{min}` changes it). In a list drawn by group, take the groups from `shown`, so the group of the best match comes first while `searching`. An `Autocomplete` with `groupBy` takes `filterOptions={searchGrouped(groupBy)}`, and a `Select` with `MenuProps` of its own spreads `searchMenu` into them.

What a list too long for the browser needs is a search on the server: `records.search`, or `mui.virtualList` and `mui.virtualGrid` over a filtered query.

**Tests**: `listIndex.test.ts` (`yarn test`), `embedservice/impl/Rank_test.go`, and forge's walk `documentation/walks/089i.cjs`.
