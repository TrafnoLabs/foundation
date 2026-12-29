
**List search** (forge 89i, `documentation/ListSearch.md`): a list, table or dropdown that may grow long is searched with `useListSearch` and `ListSearchBox` (`src/search`), never with a substring filter of its own; dropdowns, Autocompletes, `mui.list` and `mui.table` have it already, and one that is navigation or has its own search sets `search: false`.
