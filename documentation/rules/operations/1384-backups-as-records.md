
**Backups as records** (forge 23d-7c, `documentation/ControlPlane.md` › *Backups*): what a host knows and an app shows is reported in the daemon's facts and folded into records by the control plane (`foldBackups` is the model), never read from a run's output; a daemon's events wait on its disk while NATS is stopped (`daemon/outbox.go`), so publish them only through it.
