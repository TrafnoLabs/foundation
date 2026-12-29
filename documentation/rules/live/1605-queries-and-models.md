
**Queries and models** (forge 77g-1, `documentation/Live.md` › *Changed in forge 77g-1*): every new `live.Query` sets `Model` (`live.ModelMay` or `live.ModelNever`; a test fails without), and a call a connected program needs sets it too. Give `ModelMay` only to one that reads records through `records/data`, or notes what is closed to AI itself (`data.NoteRead`, `dataclass.Note`).
