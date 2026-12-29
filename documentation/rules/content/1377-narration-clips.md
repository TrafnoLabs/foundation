
**Narration clips** (forge 170k-5, `documentation/Guides.md` › *Changed in forge 170k-5*): a guide's audio is made only by the keyed `guides-narrate` job (enqueued by the `guide.*` commands, keyed by `ClipKey`) or recorded through `guide.record`, and read only through `guide.clip`; a Go command that enqueues jobs calls `wiring.Env.Outbox` first.
