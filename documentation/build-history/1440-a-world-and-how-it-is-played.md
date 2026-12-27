## A world and how it is played
Walking, digging, ships, buildings, making, the outpost and the wild ([Game.md](Game.md) › *A world and how it is played*). Later game work must:
- read the terrain only through `WorldGenerator` (and `VoxelWorld.densityAt` for edits), never a `MoonGenerator` alone, since a world has several bodies; a density is a signed distance, negative inside the ground;
- keep pack rules in the `cmd-game-editTerrain` blueprint and mirror them in `LocalEdits.ts` for the demo;
- give new play state that follows a player a projector keyed `<worldId>.<userId>`, as `game.packs` is, and change a player's progress only through events folded by `game.players`; a missing `at` there means that they have not landed yet;
- keep the flight model and the crash rules in `ship/Ship.ts`, free of rendering, so the Node runner (346) can fly ships on the server;
- move material between a player and a ship with one event on the ship that the pack projector also folds, as `loaded` does, rather than a command with two targets;
- refuse a command that changes a ship's charge while someone flies it, since the pilot's window owns the charge then;
- read a `damaged` event's `blocks` as indices, apart from the `started` event's block count of the same name;
- add a new kind of a contract's need to `cmd-game-handIn` and `handInProblem` together, so the panel and the blueprint agree;
- read a skill's effect from `game.player`'s levels (`thrustFor` is the first);
- keep a rider's camera on the ship's eased pose, so a crew member sees what everyone else sees;
- keep saves infrequent: `stood` events share the terrain target with edits, so each one moves that target's expected sequence.
