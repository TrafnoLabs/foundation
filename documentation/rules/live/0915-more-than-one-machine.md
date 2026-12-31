**Nothing may tie a deployment to one machine or one disk** (Tony, 2026-12-31). One is enough today; these keep the way to several open, and hold for all new code:

- **No process holds the only copy of anything a person would miss**, in memory or on its own disk.
- **A new kind of file goes through a service that owns it** (`filesservice`, `game/files` and the like), never into a folder. Only the services that own Volumes and their index (`volumeservice`, `kbservice`, `collabservice`, `indexservice`) touch `--kb-root`, so that one place changes when the files move.
- **SQL asks for an ordinary PostgreSQL**: no extension, superuser right, `LISTEN`, advisory lock, temporary table or other state of a connection, since a managed server refuses some of these and a pool may give the next statement another connection.
- **What a follower writes into a database can be written again**: name it with `db.Named` and make it give the same rows when it starts from the beginning.
- **A connection may end at any moment**, and the next may reach another process: whatever it held is resumed from shared state.
- **Read a visitor's address only with `rest.Visitor` or `c.ClientIP`**, never from a header.

Known to stand in the way, to be fixed before a second machine: a collaboration room lives in the process that opened it (`collabservice/impl`, `rooms`), so two processes would edit one document apart. Do not build another feature on a map of open things in one process.
