### Forge 97c-3 (landing from two processes)

`apps/changes` lands one change sent from two processes at once: the one that finds its branch closed or gone looks again and finds the change in, instead of failing (`Apps.md` › *Changed in forge 97c-3*). `TestLandAtOnce` now runs two processes over one JetStream (`process(t, srv)` in `apps/installs`' tests).
