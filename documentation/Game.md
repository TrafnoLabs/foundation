# Game engine and game worlds

The web game engine (Forge plans 300 to 347) and the games built on it (350 to 390). This document covers what is built: **V1**, the voxel game's first tracer bullet ([forge 360-VoxelRPG.md › V1](../../forge/documentation/plans/archive/360-VoxelRPG.md#the-first-tracer-bullet-v1-in-detail)), in which two people fly over a generated moon and dig and fill it together, with the server deciding every edit.

In a deployment that packages the `gamebuilder` application, everything under `game.*` is there only in tenants that have it installed (forge 394a, [RBAC.md](RBAC.md)).

## Built in V1 (forge 360)

### The engine package, `@foundation/engine`

`frontend/engine` is a third Yarn workspace beside `common` and `example`, consumed as TypeScript source like `common` (`@foundation/engine/<path>` maps to `src/<path>`). It depends on `three` 0.187 only. `yarn test` runs its unit tests with `node --test`; `yarn dev` serves `demo/`, a stand-alone moon with local edits (`?seed=`, `?radius=`, `?voxel=`, `?view=`, `?webgl=1`), with no server.

| Module | What it is |
|---|---|
| `core/Loop.ts` | The fixed-step loop: simulation at 60 Hz, rendering every frame with the interpolation `alpha`, frame and work times |
| `render/Renderer.ts` | `Renderer.create(canvas, {forceWebGL})`: three.js `WebGPURenderer`, which falls back to WebGL 2 by itself; `backend` says which (`webgpu` or `webgl2`), `screenshot()` and `info()` (draw calls, triangles) |
| `input/Input.ts` | Keyboard and mouse, pointer lock on click, presses per step, the wheel. Keys count only while the pointer is locked or the canvas has focus, so a panel beside the view can be typed in |
| `camera/FlyCamera.ts` | WASD, Space up, C down, Shift faster, mouse look |
| `debug/StatsOverlay.ts` | The frame-time overlay |
| `voxel/` | The voxel world below |
| `assets/NoiseTexture.ts` | Placeholder textures made in code (models-as-code, plan 300 › 11) |

### Smooth voxels

- **Density and material.** Terrain is a signed distance field, negative inside, sampled at `voxelSize` (0.5 m, the user's decision) in chunks of 32³ cells (16 m). A chunk samples from index -1 to 32, so its mesh reaches its neighbour's and seams match.
- **Surface nets** (`SurfaceNets.ts`) put one vertex per cell that the surface crosses, with normals from the density's gradient, and make a quad per crossing edge the chunk owns, wound from solid to empty.
- **The moon generator** (`MoonGenerator.ts`): a sphere of `radius` with fractal simplex hills (`amplitude`, `frequency`, `octaves`) and `craters` of up to `craterMaxRadius`, all from `seed`; dust above `dustDepth`, rock below it and on rough ground. Hills are sampled on a lattice twice the voxel size and interpolated, and craters are culled per chunk. A chunk samples in about 7.6 ms and meshes in about 2 ms in Node.
- **Edits** are smooth spheres: a dig is a smooth max with the brush, a fill a smooth min, in the server's order (`seq`). `ChunkSampler.ts` applies the edits that touch a chunk. The tests check that chunk samples equal the point function, that neighbouring chunks share seam vertices, that faces wind with the gradient, and that digging removes and filling adds ground.
- **Workers** (`MeshWorker.ts`, `WorkerPool.ts`) sample and mesh chunks off the main thread: from 2 to 8 workers, 2 jobs each, buffers transferred back.
- **`VoxelWorld.ts`** loads the chunks within `viewDistance` (160 m) that the moon's shell can reach, meshes the nearest first (chunks already shown keep their mesh until the new one arrives), and re-meshes only the chunks an edit touches. `TerrainMaterial.ts` is a triplanar node material that mixes dust and rock by a per-vertex attribute.
- **`VoxelViewport.ts`** is what an editor embeds: `VoxelViewport.create(container, {params, onEditIntent, onCameraMove, forceWebGL, stats})`. A left click digs, a right click fills, held to repeat, and the wheel sizes the brush from 0.75 to 6 m. Its methods are `setParams`, `setEdits`, `addEdits(edits, mine)`, `setRemoteCameras` (cones labelled with names), `cameraState`/`setCamera`, `screenshot()` and `stats()` (frame times, chunks, triangles, mesh memory, heap, first load, edits, and the edit round trip from a click until the edit comes back from the server). It sends nothing itself: the host sends each `EditIntent` as a command.

### Game worlds on the server, `features/game`

- **Access**: resource type `game` with `read`, `write` (definitions) and `play` (digging and filling), on the tenant.
- **Worlds** are definitions on the `def` area, target type `gameWorld`, folded by `game.worlds` (keyed `gameWorld.<id>`). Each command is an op with its inverse:
  - `game.createWorld {name, generator?}` (id `w<TSID>`; undone by delete);
  - `game.setWorld {name?, generator?}` (the generator merged per field; the inverse carries only the changed fields);
  - `game.deleteWorld` and `game.restoreWorld`.
  The generator is `game.Moon`, with the same fields as the engine's `MoonParams` and checked against `moonSchema`. Queries are `game.worlds {deleted?}` and `game.world {id}`. Undo scopes are `gameWorld:<id>` (`ops.ParseScope`). `ops.Items` names a world's fields (`field name`, `field generator.<key>`).
- **Terrain edits** are play, not definitions: the `game` area, target type `terrain`, target the world's id, event `edited`. They are decided by **`game.editTerrain`, a built-in editable command graph** (`graphs/cmd-game-editTerrain.json`). It reads the world, refuses a missing world, a kind other than dig or fill, a radius outside 0.5 to 6 m and a brush far from the moon, then emits the edit.
  - `game.terrain` keeps a summary per world (`terrain.<id>`: count, last seq).
  - `game.terrainCells` keeps the edits **per 16 m edit cell** (`<world>.<cx>_<cy>_<cz>`, by the edit's centre; a reader of a cell also reads its neighbours, since a brush is at most 6 m). Each edit holds `seq`, `by` and `cmd`.
  - The live `game.terrainEdits {world}` gives a world's cells and then each changed cell. V1 subscribes to all of a world's cells; per-chunk subscriptions come with streaming (360d).
- **Tools**: `game.describeWorld {id}` gives the definition and a summary of its edits (`game.read`). The view itself is shown by Forge's chat client tool `game.screenshot`, and as a picture by the forge CLI's `game_screenshot`.
- `serve.go` calls `game.ContributeAccess` and `game.Contribute(registry, func() game.Deps)` with the projections. `apps/ops`' `TestEveryOpUndoes` and `apps/tools`' `TestMetadata` include the feature.

### Deep links

`/workbench?open=<workbench link>` opens any subject that a `workbench.subjectOpener` handles (`openDeepLink` in `ui/editorKinds.ts`), for example `?open=workbench:gameWorld/w123`.

## Areas and how a story is played

A story game is laid out as areas, edited together and walked at night or by day. What a story says, names and counts is its package's (*A story as data* and after, below); this is what the engine and the server do for any of them.

### Piece sets and areas, `features/game`

- **Piece sets** are JSON files embedded from `features/game/piecesets/` (`farmland.json`, cells of 10 m; `kitchen.json`, an interior with cells of 2 m). Each piece has a footprint in whole cells, a model name and the edge type of each cell along each side (`n`, `e`, `s`, `w`). `PieceSet.go` turns a piece clockwise (`Turned`) and checks a placement (`Fit`): inside the area, not over another piece, and every edge meeting a neighbour's edge of a type it may meet. A misfit names the cell, for example "the Farmhouse would cover the Road end at cell 7, 6". The browser's `area/PieceSet.ts` is a port with the same messages, tested against the same JSON.
- An `interior` set has walls round the area's edge and floor in every cell. A piece marked `boundary` (hearth, shelves, door, window) must stand on that edge, its wall side at the model's north, so a piece on the south wall is turned twice.
- **Areas** are definitions on the `def` area, target type `gameArea`, projection `game.areas`. The ops are `game.createArea {name, pieceSet, width, depth}`, `game.setArea` (refused when shrinking past a piece), `game.placePiece {id?, piece, x, z, rot}`, `game.movePiece`, `game.removePiece`, `game.deleteArea` and `game.restoreArea`, each with its inverse. A misfit is refused with `piece_misfit`. An area has at most 64 cells a side.
- **Doors**: a piece marked `door` (the farmhouse, the barn, the signpost, an interior's door) may lead to another area. `game.linkDoor {id, area}` sets the placement's `link`, or clears it with `area: ""`. It is refused for a piece with no door (`not_a_door`), for the area itself and for an area that does not exist.
- **People** stand in an area in metres: `game.placeNpc {id?, name, kind, x, z, facing, dialogue}`, `game.moveNpc` (fields left out keep their value) and `game.removeNpc`, each with its inverse. They are kept as the area's `npcs`.
- **Queries**: `game.areas {deleted?}`, `game.area {id}`, `game.pieceSets` and `game.dialogues` (the built-in story's). **Tool**: `game.describeArea {area}` returns the area, an ASCII map with one character per cell, its legend, a digest of each piece, the people and where each door leads. A model reads the layout from it without a picture.
- `apps/ops` knows the `gameArea` scope and its items (a piece or a person by id, a door's link, the area's fields), and `TestEveryOpUndoes` covers each area op.

### The area viewport, `frontend/engine/src/area`

- `Models.ts` builds each piece's placeholder model from code. A model names its night lights (`userData.lights`), what a walker cannot cross (`userData.blockers`, rectangles in the model's own metres) and where one stands to go through its door (`userData.door`).
- `AreaViewport` shows an area with an orbit camera (`camera/OrbitCamera.ts`: right-drag turns, middle-drag or W A S D pans, Q and E turn, the wheel zooms). With a piece in hand it shows a ghost model, a green or red footprint and the edge marks. Clicking places a piece, or selects one; R turns it, Alt and the arrows move it, Delete removes it. With a person in hand (`setNpcTool(kind)`) a click stands one there. It sends each change to its host as an intent and draws what the server sends back. Others' cursors and selections show in their colours.
- **Night** lights the area with two moons as directional lights with shadows, the models' point lights, and fog. The moons' brightness follows their phases from the calendar night (`sky/Moons.ts`), and a corner of the view draws both discs with their phase names, since the top-down camera never sees the sky.
- **Play** (`play(true)`) builds a walk grid from the placed pieces' blockers and stands a placeholder character on the area. A click on the ground walks it there along an A* path, straightened by line of sight, at 4 m/s; the camera follows. `walkTo(x, z)` and `player()` serve tests and tools. `nav/WalkGrid.ts` has 1 m cells, blocked rectangles grown by the walker's radius, and 8-way A* without cutting corners. It stands in for the Recast navigation mesh until areas have height levels, and it is deterministic, so the server can run the same grid when it takes movement over.
- **Talking and travelling**: clicking a person walks up to them and opens the talk panel (`area/DialoguePanel.ts`: their line and numbered answers, keys 1 to 9 and Escape). Clicking a linked door walks to it and calls `onTravel(area)`; the host reads that area and calls `travel(area, set)`, and the character comes in by the door that leads back. Stop returns to the area being edited.

### Fights and nights

- **`combat/Combat.ts`** is a pure simulation, deterministic from its seed and the orders given, so it runs in Node tests and later in the Node runner (346). The player chooses a target and a stance; the character's skills (`blade`, `polearm`, `reading`, 0 to 5) decide whether a strike lands (`hitChance`) and whether it is vital (`vitalChance`).
  - **Stances**: *Strike* attacks, *Pivot* circles the target, dodging half the claws and setting up a flank strike, and *Guard* turns claws on the knife arm (a fifth of the damage; none if the tell was read, which leaves an opening). Strike, Pivot, Guard held in turn and back to Strike is the **cadence**, from blade skill 2: the next strike is aimed. Once a story teaches stillness, each cadence spends one of the inner pool (`CombatOptions.cadenceAllowed`).
  - **Foes** are a story's `creatures`. One that is `vitalOnly` takes harm only to the neck or the heart; any other hit staggers it, and it keeps coming. They drive for the character, slide round blocked cells, and show a tell (`!`) before each claw to a character with reading 1 or more.
  - **Weapons**: *Sword and knife* (blade, reach 1.5 m) and *Pitchfork* (polearm, reach 2.3 m, slower, aiming for the heart).
  - Clicking a foe makes it the target; keys 1, 2 and 3 set the stance, or the fight panel (`combat/CombatHud.ts`). `setWeapon`, `setSkills`, `setStance` and `fight(id)` serve hosts and tests.
  - A **companion** (`story/Companion.ts`) keeps a step behind, comes through doors, and in a fight strikes from the foe's flank, decided by `Combat.allyStrike` as the character's own strikes are.
- **`defence/HearthNight.ts`** is a pure, seeded night of holding one house (an interior with a hearth). The hearthstone moves 20 to 40 s into the night; the first of the story's `raider` comes up through it 15 s later, and another every 20 to 30 s (2 by default). A **barrel** on the hearthstone (the cell before the hearth, `hearthOf`) holds it down 25 s longer, and a warded hearth (`warded`) lets nothing through.
  - A person of kind `watcher` whistles a code: one blast when the stone moves, two when something comes through, three when about to die (`defence/Whistle.ts`, Web Audio and no sound file). They hold off what came through, and are clawed; when they fall the night is lost. While the character is in the house they stand back. With no watcher nobody whistles, and the house falls as soon as something comes through. Dawn (3 minutes by default) ends the night: the house held.
  - `startHearthNight(house)` starts one while playing; it runs whatever area is shown (`defence/NightHud.ts`: time to dawn, the watcher's health, the stone, how many came).

### Playing a story, `frontend/engine/src/story`

- **`playStory(place)`** plays from the area shown, resuming from a saved place: the steps done, what is held, and the area and point last stood at. The steps panel stands below the moons and a caption tells the story at the bottom. Each step goes out through `onStory`, and the place every 15 s after moving 3 m and on Stop.
- **The body** (`Hum.ts`): an inner pool (`hum`) whose size the moons set, and Chill and Hunger from 0 to 100. Stillness by a hearth (B) fills the pool a breath at a time (`breathe`; moving or a fight breaks it); spending one chills and starves (`spendHum`); hunger grows, faster while chilled, and the chill fades (`stepBody`). C cooks at a hearth.
- **The clock** (`Clock.ts`): days and hours from the story's first night. The light follows dawn and dusk, and the calendar night, the moons and the pool follow the clock; the small hours belong to the night before. R by a hearth sleeps once it is evening. M opens the almanac of the coming nights with both moons.
- **The day's card** (`DayCard.ts`) is `drawCard(seed + day)`, so nothing new is saved; its effect and those of items held add up.
- **A reading** (`Reading.ts`) lays cards face down, turned by a click, then asks what to tell. How clear each vision is comes from the lesser moon's light, and stillness makes it at least half clear.
- **Senses** (`Senses.ts`): at most three smells or sounds within reach, strongest first, as soft cues at the screen's edge toward their source. Holding F carries every sense further and names where the clearest comes from.
- **The notes** (`Journal.ts`, N): what the story has written down; clicking two links them, or says that they do not fit.
- **Dreams, wards and waiting**: sleeping in a blessed area may bring a dream (`Remember.ts`); a ward is laid by walking to its place with what it takes; and a night, or the greater moon's dark (`NewMoon.ts`), is waited for by a hearth.

### A player's place

`game.reachStory` (`cmd-game-reachStory`) on the target `story.<areaId>` saves it, the story being known by its starting area: `{step, area, x, z}`, with `item` and `spot` (gathered, each spot once), `use` (one spent, refused unless held), `body`, `clock` and `told`. An empty step saves only the rest. It is refused for a step, item or answer the story does not have, a missing area or a point outside it. `game.stories` folds it per player, keyed `<areaId>.<userId>`; `game.story {story}` gives `{done, last, area, at, items, picked, body, clock, told}`; `game.storyLog`, keyed by target, is the command's own state. What a step gives and spends counts the first time it is reached, as its event says; an event from before 0.5 does not say, and gives nothing when it is folded again.


## Built in V2 (forge 360)

The voxel game's second tracer bullet: walk on the moon, fly to an asteroid with a thrust pack, carry what you dug.

- **Bodies** (`voxel/Bodies.ts`, a thin 361a): `WorldGenerator` joins the moon and the generator's `asteroids` (0 to 8, default 2 for new worlds) into one terrain, the smallest signed distance of each body's own `MoonGenerator`. A seed places each asteroid, 8 to 16 m in radius, 50 to 90 m above the moon; the first floats over the north pole, in sight of a new player. The chunk sampler, the mesh workers and collisions all read the joined terrain. `VoxelWorld.densityAt` and `sampleAt` give the terrain at a point with the edits that reach it.
- **Gravity** (361b, thin): each body pulls toward its centre with its surface pull (the moon 1.62 m/s² at 100 m, scaling with radius; an asteroid at least 0.35 m/s²) up to its highest ground, falling off as the 7th power of distance beyond it, so an asteroid's own pull wins a short way up.
- **The walker** (`character/Walker.ts`, a thin 362a and 362b): a character of three spheres that walks on whichever body pulls it, its up turning toward away-from-the-pull, with ground snapping so it does not launch off crests in the low pull. Space jumps; X turns the thrust pack on, which flies in the view's direction (Space up, C down) with dampeners that stop it when let go. It reads only a terrain (density and gravity), so its tests run in Node.
- **`VoxelViewport`** has two modes: **fly** (the editor's camera, as in V1) and **walk** (G switches; `setMode`, `onModeChange`). Walking, the brush reaches 8 m from the eyes, and each dig or fill sends what it takes (`took: {dust, rock}`) or needs (`needs`), reckoned from the terrain with `VoxelWorld.contentsOf`. A panel shows the pack, the pull, the speed and the thrust pack.
- **The pack** (a thin 362d and 363d): the `cmd-game-editTerrain` blueprint now reads the sender's pack (`game.packs`, keyed `<worldId>.<userId>`). A dig adds what it took, bounded by its sphere's volume, and is refused when the pack (4 m³) would overflow; a fill spends dust first, then rock, is made of whichever it spent more of, and is refused when the pack holds too little. Edits without `took` or `needs`, the editor's, leave the pack alone. Each edit carries the pack's change as `pack: {dust, rock}`. `game.pack {world}` gives the caller's own pack. The engine's `LocalEditLog` (the demo) runs the same rules.
- The edit's distance limit now reaches the asteroids: the moon's radius plus its hills plus 150 m.

## Built in V3 (forge 360)

The voxel game's third tracer bullet: lay out a small ship from a premade design, place its blocks one by one, sit in its cockpit and fly it.

- **Designs** are JSON files embedded from `features/game/packages/world/designs/` (parts of a game since forge 393l-2) (`skiff.json` first), read with the `game.shipDesigns` query: a grid of 1 m blocks (`armor`, `cockpit`, `gyro`, `light`, `thruster` with the way it pushes), x right, y up and -z forward. The skiff has 27 blocks: a cockpit at the nose, a gyroscope, two lights, three lift thrusters below and one thruster each other way. `ShipDesign.Check` refuses a design without exactly one cockpit or with two blocks in one cell.
- **Ships** are play on the `game` area, not ops (target type `gameShip`), decided by three blueprints:
  - `game.startShip {world, design, x, y, z, q}` (`cmd-game-startShip`) starts a ship with no block placed; the sender makes its id. It is refused when the ship exists, the world does not, the design is unknown or the point is far from the world's bodies.
  - `game.placeBlock {index}` (`cmd-game-placeBlock`) places one block of the design, in any order; it is refused for an index outside the design or a block already placed.
  - `game.flyShip {x, y, z, q, v?, pilot}` (`cmd-game-flyShip`) sets where it is, how it moves and whether the sender sits in it. It needs the cockpit placed and is refused while someone else flies it.
  - `game.ships` folds them by ship, and `game.worldShips {world}` lists a world's ships from `game.worldShips` (keyed `<worldId>.<shipId>`).
- **The flight model** (`ship/Ship.ts`, `ShipBody`, a thin 364 and 365) runs in the pilot's browser and in Node tests. Only placed blocks count: their mass, the thrust each way of the placed thrusters (6 kN each), and turning only with the gyroscope. Inertial dampeners hold the ship still against the pull of the nearest body when the helm is let go, within what its thrusters can give, so a skiff without lift thrusters falls. It rests on the ground, lifted along up from its lowest block faces. `lookQuat`, `rotate` and `blockWorld` are its quaternion helpers.
- **In the viewport** (`ship/ShipLayer.ts`): placed blocks are boxes, thrusters with a nozzle; blocks still to place are a translucent outline. Walking, an outline block within 8 m and nearer than the ground lights up, and a left click places it (`onShipIntent({kind: 'place'})`). F within 3 m of a placed cockpit sits in it. Flying, W and S push forward and back, A and D sideways, Space up, C down, the mouse turns and Q and E roll. A chase camera follows it, and its place goes to the server four times a second. F leaves the seat, standing beside the cockpit. Other people's ships are eased toward the server's place, carried on by their velocity. `startShip(design)` lays a ship out a few metres ahead on the ground, facing the player's way; `sit(id)`, `leaveSeat()`, `setShips`, `setShipDesigns` serve hosts and tests, and stats add `ships` and `piloting`.

## Built in V4 (forge 360)

The voxel game's fourth tracer bullet: power and a hold on the ship, and refining ore aboard.

- **The prospector** (`packages/world/designs/prospector.json`, 32 blocks) is the skiff with a battery, a cargo hold, a refinery and two solar panels. `ShipDesign.Check` knows the new block types.
- **Power** (`ship/Ship.ts`, a thin 367): a design with a battery or panels counts power; the skiff does not. Thrusters draw by how hard they push (10 kW each at full push), the gyroscope 2 kW while turning, and each panel gives 2 kW. A battery stores 3 MJ. When it runs flat, or with no battery placed, the ship gets only what the panels give, so a prospector sinks to the ground. The pilot's window sends the charge with `game.flyShip` (`charge`). Sitting down adds what the panels gave while it stood, from `updatedAt` (`ShipBody.recharge`).
- **The hold**: `game.loadShip {}` (`cmd-game-loadShip`) empties the sender's pack into the ship's hold, dust first, up to 6 m³ per cargo block placed. Its `loaded` event carries the hold's gain and the pack's loss. `game.packs` also folds ship `loaded` events, keyed by the loader, so one event changes both and no second target is needed.
- **Refining**: `game.refineShip {}` (`cmd-game-refineShip`) runs the refinery once. Up to 1 m³ of rock becomes half as much iron, for a tenth of the battery. It is refused while someone flies the ship, so the pilot's charge never overwrites it.
- `Ship` adds `cargo {dust, rock, iron}` and `charge` (a new ship starts charged).
- **In the viewport**: within 4 m of a ship, L loads the pack into its hold and R refines (`onShipIntent({kind: 'load' | 'refine'})`). The panel in the corner shows the ship's charge, power and hold while near it or flying it.

## Built in V5 (forge 360)

The voxel game's fifth tracer bullet: crash a ship, lose blocks, repair it.

- **Crashes** (`ship/Ship.ts`, a thin 366b and 366e): a landing harder than 5 m/s along up breaks some of the blocks that struck the ground, the deepest first, and every one of them at 12 m/s or more. `ShipBody` refits at once (mass, thrust, gyroscope, power) and gives the broken indices through `takeBroken()`.
- **`game.damageShip {blocks}`** (`cmd-game-damageShip`) is sent by the pilot's window, like movement. Only the ship's pilot may send it, and indices not placed are ignored. Its `damaged` event takes the blocks out of `placed`, so they show in the outline again. A broken cockpit seats nobody.
- **Repair** is placing them again from the outline with `game.placeBlock`.
- **In the viewport**: pieces of each broken block fly off and fade (`ShipLayer.debris`), and the hint says how many broke. A smashed cockpit throws the pilot clear beside the ship. Stats add `crashes`.

## Built in V6 (forge 360)

The voxel game's sixth tracer bullet: an outpost, a quartermaster, contracts and skills (a thin 372 and the 350 candidates for quests and skills).

- **The outpost** (`outpost/Outpost.ts`): a beacon mast with a blinking lamp, a landing pad and the quartermaster stand on the ground at each moon's north pole. The server reckons the beacon at `(0, radius + amplitude, 0)`; a ship within 40 m of it counts as parked there.
- **Contracts** (`features/game/packages/world/contracts/`, the `game.contracts` query): the quartermaster's name, title and line, and each contract's id, title, description, skill and experience. V6 has two: `first-flight` (bring a ship with every block placed; piloting 100 xp) and `beacon-iron` (hand over 1 m³ of iron from a ship's hold; prospecting 100 xp).
- **`game.handIn {contract}`** (`cmd-game-handIn`) targets the ship being handed in. It is refused when the ship is not parked at the beacon, the contract is unknown or already done by the sender, or its need is not met. Its `handedIn` event is folded twice: `game.ships` takes the iron out of the hold, and `game.players` (keyed `<worldId>.<userId>`) marks the contract done and adds the experience, so one event changes both.
- **Skills** (`game.player {world}`): `{done, xp, levels}`, a level per 100 xp from level 1. Each piloting level past the first makes thrusters answer a tenth harder (`thrustFor`, `ShipBody.thrustScale`).
- **In the viewport**: T beside the quartermaster opens the contracts panel (`data-contracts`), which says what each contract still needs from the ships parked at the beacon; Esc frees the mouse to click *Hand in* (`data-hand-in=<id>`). A level gained shows in the hint. Stats add `outpost` and `levels`.

## Built in V7 (forge 360)

The voxel game's seventh tracer bullet: a second player crews the ship (a thin 373).

- **`game.crewShip {aboard}`** (`cmd-game-crewShip`): boards a finished ship as its crew, or leaves it. Each design has one crew seat. It is refused for an unfinished ship, for its pilot, for someone already aboard, when the seat is taken, and for leaving a ship the sender is not aboard. Its `crewed` event keeps the ship's `crew` (user ids); whoever takes the pilot's seat leaves the crew seat.
- **The crew's job**: `game.refineShip` now also runs while the ship is flown when its sender is the crew, so one player flies and the other refines.
- **In the viewport**: B beside a finished ship boards it. The rider's camera follows the ship as others see it move (`ShipLayer.ride`), R refines and B leaves, standing on the ship's right (`ShipLayer.exitOf`). The pack panel shows the ship's line. Stats add `crew`.

## Built in V8, first part (forge 360)

The start of "the first hour above, end to end": a guide that leads a new player through V1 to V7's play.

- **`objectives/FirstHour.ts`**: `firstHour(input)` works out nine steps (set foot on the moon, dig, lay out a skiff, build it, fly it, report to the outpost, build a prospector, refine iron, bring iron for the beacon) from what the server already keeps (the pack, the world's ships, `game.player`) and what this window saw (walking, flying). A later step done counts the earlier ones, so the list only moves forward. Nothing new is stored on the server.
- **The panel** (`FirstHourPanel`, `data-first-hour`, a row per step with `data-step` and `data-done`) shows while walking, flying or riding, with the current step's how-to; J hides it. Stats add `firstHour`, the ids done.

## Built in V8, second part (forge 360)

The landing and the saved place.

- **`game.standAt {x, y, z}`** (`cmd-game-standAt`, on the world's terrain target): saves where the sender stands. Its `stood` event is folded by `game.players` into `at`, so `game.player` gives `at` once the player has landed and not before. Refused for a missing world or a point far from its bodies.
- **The drop pod** (`landing/DropPod.ts`): the first walk in a world with no `at` brings the player down in a pod that falls 160 m over 9 s onto the ground near the outpost, braking with its retro rocket at the end, watched from beside the landing point; the player steps out of the hatch and the place is saved. Later walks start where they last stood.
- **Saving**: while walking, the place is saved every 15 s when the player has moved 3 m and stands on the ground, and when the tab closes. Stats add `landing`.

## Built in V8, third part (forge 360)

A reason to leave the moon (the user, 2026-11-26: the moon has what a first ship needs, not what bigger ships need).

- **Ore** (`MATERIAL_ORE`, voxel material 2): `MoonParams.ore` (0 to 1) puts veins of ore in a body's rock; the moon has none and the asteroids `0.6`. Surface nets pass `(rocky + ore) / solid` per vertex, so the terrain material blends dust, rock and a blue-grey speckled ore. A dig's `took`, the pack (`game.pack`'s `ore`) and a ship's hold (`cargo.ore`) carry ore; fills never spend it; `game.loadShip` loads ore first.
- **Contracts with needs and unlocks** (`packages/world/contracts/`): each contract may give `needs` (`complete`, `iron`, `ore`), `design` (the ship it must be handed in from) and `unlocks` (a design). `game.handIn` reads them from one table, takes the iron and ore from the hold and records the unlock, which `game.players` folds into `unlocked` on `game.player`. Two new contracts: *Cobalt for the shipyard* (2 ore, Mining, unlocks the hauler) and *Ore haul* (12 ore, from a hauler, Mining).
- **The hauler** (`packages/world/designs/hauler.json`): 58 blocks with six holds (36 m³) and a refinery; `game.startShip` refuses it until the sender has it unlocked, and the ship graphs know its holds, refinery and crew seat.
- The first-hour guide has twelve steps: mine ore on an asteroid, hand in the cobalt, build a hauler.

## Built in V9 (forge 360)

A thin first step off the moon to a planet with air (the user's progression, 2026-11-26: plant food, fish and hunt, build a cabin).

- **The planet** (`Bodies.PLANET`, `planetOf`): a body of kind `planet` in every world, 1600 m along x from the moon, 140 m in radius with gentle hills and no craters. Its ground is **soil** (`MATERIAL_SOIL`, 3; `MoonParams.soil`), which the mesher passes as a negative attribute, so the terrain material blends a grassy green; dug soil goes into the pack as dust. Its pull is its own (2.27 m/s² at the surface), and the moon's gravity test allows its far, tiny pull.
- **The sky**: from afar the planet is a sphere just under its lowest ground with a thin glow of air; going down into its air (60 m) turns the background blue and hides the stars (`stats().air`).
- **Crops**: `game.plant {x, y, z}` (`cmd-game-plant`) plants barley on the planet's surface, refused off it or within 1.5 m of another crop; `game.harvest {crop}` (`cmd-game-harvest`) takes a ripe one (90 s, `RipeSeconds`) as a ration of food, which `game.packs` folds (`Pack.Food`). `game.crops` keeps each world's crops, keyed `terrain.<worldId>`, and the `game.crops {world}` query lists them. `editTerrain`, `standAt` and `startShip` allow points near the planet.
- **In the viewport**: walking, P plants where the player looks on the planet's soil and H harvests the ripe crop beside them; crops grow from small and green to full and gold. The pack line shows food, and the first-hour guide adds *Grow food on the green planet* (thirteen steps). Stats add `crops`.

## Built in V10 (forge 360)

The voxel game's tenth tracer bullet: the body's needs, a thin 362e (the user, 2026-11-26: full survival).

- **`survival/Needs.ts`**: `Needs {air, fed, health}` (0 to 100), `stepNeeds(needs, {breathable}, dt)` with the rates in `NEEDS` (a suit holds 240 s of air and refills at 25 a second; full to hungry in 30 minutes; no air costs 6 health a second, starving 0.25; health comes back at 0.5 a second while fed above 20), `eat` (a ration gives 35), `warning` and the `NeedsHud` (three bars at the bottom right).
- **In the viewport**: the needs run while the player walks, flies a ship or rides as crew. Air fills in the planet's air, aboard a ship and within 14 m of the outpost's quartermaster; E eats a ration from the pack (`ShipIntent` `eat`). At no health the player blacks out and wakes by the outpost with full air and 60 health. The needs go with each saved place (`stand` carries `needs`) and come back from `game.player`. Stats add `needs`, `breathable` and `blackouts`.
- **Server**: `game.eat {}` (`cmd-game-eat`, target the world) refuses an empty pack and emits `ate {pack: {food: -1}}`, which `game.packs` folds; `game.standAt` takes `needs {air, fed, health}` (each rounded and clamped), which `game.players` keeps as `needs` (a stand without them keeps the last).

## Built in V11 (forge 360)

The voxel game's eleventh tracer bullet: the job board (the user, 2026-11-26: the job board asks for larger and larger ships, and some skills rise only from jobs).

- **Jobs** are contracts with `job: true` in `packages/world/contracts/`, done again and again: *Rock for the landing pads* (3 m³ of rock), *An ore run* (8 m³ of ore, more than a prospector holds), *Bulk ore for the smelter* (30 m³, Trade 2) and *Ore for the new station* (50 m³, Trade 3, only a freighter holds it). Each pays **Trade**, a skill no other work teaches; `level` is the Trade level a job needs.
- **`game.handIn`** (`cmd-game-handIn`) knows the jobs: it refuses a job above the sender's Trade level and checks rock in the hold; it emits `job: true` and `rock`, and once the Trade experience reaches 200 (level 3) it unlocks the **freighter**. `game.players` counts each job in `jobs` instead of marking it done; the ship's hold gives up the rock.
- **The freighter** (`packages/world/designs/freighter.json`, 82 blocks, eleven holds): `game.startShip` refuses it until unlocked.
- **Engine**: `handInProblem` never calls a job done and checks its Trade level and rock; the quartermaster's panel shows a *Job board* section with how many times each was done, the skills line Trade, and scrolls when long.

## Built in V12 (forge 360)

The voxel game's twelfth tracer bullet: fishing and hunting on the planet with air (the user's progression: plant food, fish, hunt).

- **The sea**: a sphere of water at `SEA_RADIUS` (the planet's radius less 2.5 m) fills its hollows (`wildlife/Wildlife.ts`, `seaMesh`).
- **Fishing**: N while looking at the water within 14 m casts a float (`Fishing`, a small state machine: a bite comes after 3 to 8 s and lasts 1.6 s); N again strikes. A strike in the bite catches a fish (one ration), too early comes up empty, too late the fish gets away.
- **The herd**: twelve grazers in three groups from the world's seed (`herdOf`, ids `g00` to `g23`), each walking a slow circle round its home (`grazerDir`); they show where the ground is above the sea, and run along their circle when the player comes within 9 m. V within 2.6 m hunts one (three rations).
- **`game.forage`** (`cmd-game-forage`, area `game`, target the world's terrain) takes `{kind: fish|hunt, animal, x, y, z}`: refused away from the planet (120 to 160 m from its centre), for an unknown grazer, or one taken less than 300 s ago; it emits `foraged` with `pack: {food}`, which `game.packs` adds to the sender's pack. The `game.wildlife` projector (keyed `terrain.<world>`, folding **every** terrain event so the command's expected sequence holds) keeps `{taken, fish, hunted}`; the live `game.wildlife {world}` query sends it to every player, so a grazer one person hunts is gone for everyone until it comes back.
- The first hour's *Grow food* step counts only once the hauler is built, so a fish never finishes the guide.

## Built in V13 (forge 360)

The voxel game's thirteenth tracer bullet: a cabin on the planet with air (the user's progression: a cabin), and the engine's first **buildings**.

- **Static designs**: a `ShipDesign` with `static: true` is a building: no cockpit (`ShipDesign.Check`), never flown, and its placed blocks are **solid to the walker** (`buildingDistance` in `ship/Ship.ts`, a box distance per placed block, taken as the lesser with the terrain's in the viewport's walker terrain), so walls stop the player and a roof holds them up; `door` blocks stay open. New block types `log`, `door` (an open frame) and `bed` (a slab half a block high with a pillow).
- **The cabin** (`packages/world/designs/cabin.json`, 74 blocks): walls three logs high with a doorway at the front, a roof with a lamp, and a bed (block 73). `game.startShip` builds it only on the planet (120 to 160 m from its centre).
- **`game.sleep`** (`cmd-game-sleep`, target the cabin) refuses a ship that is not a cabin or a cabin without its bed; it emits `slept`, which `game.players` folds into `home` and full health. In play, F by the bed sleeps (*F: sleep in the bed*), and a blackout wakes the player by their home's bed instead of at the outpost.
- Fixed on the way: a player who has only stood or slept somewhere has no `levels`, which broke the viewport's progress (it now fills the empty maps).
- Known: a building is placed as a ship is (ahead of the player, its lowest blocks half sunk), so on a slope its downhill side floats a little, and a second building started where one stands goes on its roof.

## Built in V14 (forge 360)

The voxel game's fourteenth tracer bullet: the crafting ladder's first rung (the play design's *hand → field bench*) and its first moment, "crafting the first drill and tearing through rock that took minutes by hand".

- **Digging on foot depends on tools** (`craft/Crafting.ts`, `digLimits`): bare hands dig a brush of at most 1.25 m, a bite every 0.35 s; with a **hand drill** up to 4 m, a bite every 0.12 s. The hint says *Left: dig by hand* or *Left: drill*. Flying the camera digs as before (up to 6 m).
- **The field bench**: a new block type `bench` (a table on four legs with a vice), block 74 of the cabin (now 75 blocks). In play, U at a placed bench crafts (*U: craft a hand drill (2 m³ ore, 1 m³ rock)*), refused with the reason when the pack lacks the materials.
- **`game.craft {item}`** (`cmd-game-craft`, target the cabin) refuses a ship that is not a cabin, a cabin whose bench is not placed, any item but `drill`, a drill the sender already has, or a pack without 2 m³ of ore and 1 m³ of rock; it emits `crafted {world, item, pack}`, which `game.packs` folds (the materials spent) and `game.players` folds into `tools: {drill: true}`. The recipe is in the engine's `RECIPES` and the graph alike. `TestCraftDrill` covers it.

## Built in V15 (forge 360)

The voxel game's fifteenth tracer bullet: scavenging (the play design's "wrecks hold salvageable blocks; tearing down a block yields part of its materials, so salvage and mining feed the same chain").

- **Two wrecks** (`wreck/Wreck.ts`): derelict skiffs `k0` and `k1` lie half buried on the moon, 30° to 45° from its top on opposite sides (a walk of about 50 to 80 m from the outpost), placed from the world's seed (`wreckSites`) so every player sees them in the same place; drawn from the skiff's design in rust colours, each block a little askew. They are scenery to the walker (not solid yet).
- **Salvage**: by a wreck, Z tears off the nearest block still there (`nearestSalvage`, within 2.6 m; *Z: salvage scrap from the wreck*), and its scrap goes into the pack as 0.25 m³ of **ore**, so a wreck feeds the refinery and the drill's recipe as an asteroid does.
- **`game.salvage {wreck, index, x, y, z}`** (`cmd-game-salvage`, target the world) refuses a point off the moon, an unknown wreck or block (0 to 26), a block already salvaged or a full pack; it emits `salvaged`, which `game.packs` folds (the ore) and the new `game.wrecks` projection folds per world (`{salvaged: {<wreck>.<index>: true}, count}`; it folds every event on the terrain target, so the command's expected sequence is the target's). The `game.wrecks` query keeps the World tab current: a block salvaged is gone for everyone. `TestSalvage` covers it.

## Built in V16 (forge 360)

The voxel game's sixteenth tracer bullet: the first threat on a schedule (the play design's base defence: "a swarm surge when the Silent Fleet's drones wake on a cycle, shown in the HUD ahead").

- **The schedule** (`surge/Surge.ts`): a surge every 12 minutes of real time (`SURGE_PERIOD`; index = Unix ms / 720 000), lasting 75 s, the same for every player. On the moon a pill at the top of the view counts down (*Next swarm surge in 8:41*, amber in the last minute) and, during one, counts the drones left.
- **Drones**: eight a surge (`dronesOf(index)`), each waking at its own time, appearing 30 m up and 30 m off on its side of the sky and diving at the player at 6 to 9 m/s. One that reaches you takes 8 health (`DRONE_HIT`) and is spent. They are glowing red octahedrons, each player's own (they chase whoever sees them).
- **Q shoots** a bolt along the look (`shotHits`: within 1.1 m of the line, 45 m range): the drone falls and gives 0.1 m³ of ore scrap, so surviving a surge pays in salvage.
- **`game.downDrone {surge, drone}`** (`cmd-game-downDrone`, target the world) refuses a surge that is neither the current nor the last one, a drone outside 0 to 7, one the sender already downed or a full pack; it emits `downed`, which `game.packs` folds and the new `game.surges` projection keeps per world (`{downed: {<surge>.<drone>.<userId>: true}, count}`, a query too). `TestDownDrone` covers it.
- Known: drones are not shared between players and pass through walls; there are no turrets or shelters yet.

## Built in V17 (forge 360)

The voxel game's seventeenth tracer bullet: the base defence's second step, a turret that holds the line while you work.

- **The recipe**: the cabin's field bench now knows two recipes (`craft/Crafting.ts` `RECIPES`, `nextRecipe`): the hand drill, then the **sentry turret** (2 m³ of ore and 1.5 m³ of rock, so it fits one pack). U at the bench makes the next one not made yet. `game.craft {item: "turret"}` decides it (`cmd-game-craft`), and `game.player` then gives `tools.turret`.
- **Setting it down**: on the moon, Y sets your one turret down 3 m ahead of you, or moves it there. `game.placeTurret {x, y, z}` (`cmd-game-placeTurret`, target the world, projection `game.surges`) refuses a player without a turret or a point off the moon (more than 130 m from its centre) and emits `turretPlaced`; `game.surges` keeps the turrets by user id (`turrets: {<userId>: {x, y, z}}`), so every player sees every turret.
- **Firing**: during a surge each turret turns its head to the nearest drone within 28 m (`turretPick`, `TURRET_RANGE`) and shoots every 2.2 s (`TURRET_RELOAD`), a yellow tracer. A drone a turret downs counts as yours (`game.downDrone`), so its scrap goes to your pack.
- `TestTurret` covers crafting, the refusals and moving the turret.
- Known: drones are still each player's own, so a turret fires in each player's view at that player's drones; turrets cannot be damaged and need no power or ammunition.

## Built in V18 (forge 360)

The voxel game's eighteenth tracer bullet: a manual found while scavenging teaches a recipe outright (the play design's *perks and manuals*), and the mining ladder's next rung, the powered drill.

- **The manual**: block 13 of each moon wreck (`ManualBlock`, the engine's `MANUAL_BLOCK`), a cockpit plate, glows faintly green through its seams. Salvaging it with Z gives its scrap and a fabricator's manual: `cmd-game-salvage` adds `manual: "powerDrill"` to the `salvaged` event, and `game.players` folds it into `manuals` (`game.player` gives `manuals: {powerDrill: true}`). Each wreck holds one, so two players can each find one.
- **The powered drill**: the bench's third recipe (`RECIPES` `powerDrill`, with `manual` and `builtOn: 'drill'`; `nextRecipe(tools, manuals)` offers it only once the manual is found and the hand drill made), 2.5 m³ of ore and 1 m³ of rock. `game.craft {item: "powerDrill"}` refuses a sender without the manual or a hand drill. With it, digging on foot takes up to a 6 m brush every 0.07 s (`digLimits`).
- Before the manual, the bench says *a wreck may hold a manual for more*.
- `TestPowerDrill` covers it.

## Built in V19 (forge 360)

Working the ground by holding (the user, 2026-11-26: "use a tool to harvest resources over time by holding down the action button", as in Space Engineers and 7 Days to Die). Engine only; the server's commands are unchanged.

- **Mining** (`craft/Mining.ts`): on foot, holding the dig button on a spot works it. Each material takes work per m³ by its hardness (`HARDNESS`: dust 1, rock 3, ore 5), and the tool in hand brings work each second (`toolPower`: bare hands 1, hand drill 6, powered drill 16). When the bite under the brush has had its work (`workFor` over `VoxelWorld.contentsOf`), it comes away as one `game.editTerrain`, and the next bite starts. A bigger brush is a longer hold; turning to another spot starts over (`Hold`, `spotKey`). A ring around the crosshair fills in the colour of what is mostly there (ore blue, rock tan, dust pale), with *drill · rock · 1.4 s* under it, and chips fly from the tool.
- **Hold actions**: holding Z cuts a wreck's plate free (3 s by hand, under a second with the powered drill), and holding H cuts a ripe crop (1.5 s), with the same ring.
- Filling (right button) and digging from the flying camera act at once, as before.

## Built in V20 (forge 360)

The forge: ore becomes iron over time, the second rung of the crafting ladder after the bench.

- The cabin gains a forge (block 75, `forge`; 76 blocks now). A cabin started before keeps working: `game.placeBlock` lets a cabin place up to the design's 76, and the fold raises `blocks`.
- `game.smelt` (`cmd-game-smelt`, target the cabin): puts up to 2 m³ of the pack's ore in the forge (event `smelting {world, ore, at, pack}`), refused while it holds ore. The cabin keeps it as `forge {ore, at}` on `game.ships` and `game.worldShips`.
- `game.takeIngots` (`cmd-game-takeIngots`): once 45 s a m³ have passed (`SmeltMs`), takes 0.8 m³ of iron a m³ of ore (`IronYield`) into the pack (event `ingots {world, iron, pack}`); refused while smelting or without room. The pack gains `iron`, which counts against its 4 m³ in `game.editTerrain`, `game.salvage` and `game.downDrone`.
- Engine: `craft/Forge.ts` (`forgeAction`, `smeltLeft`, `ironFrom`), the forge's mesh (a stone furnace with a glowing mouth and a chimney), `ShipLayer.forgeNear`, and U at the forge in `VoxelViewport` (`forgeAt`, `forgeHint`: "The forge is smelting: n s left"). `TestForge` covers it.

## Built in V21 (forge 360)

The ore scanner: the first thing made from the forge's iron.

- `game.craft` knows a fourth recipe, `scanner` (1 m³ of iron and 0.5 m³ of ore from the pack); the refusal names iron when the pack is short ("a scanner takes 1 m³ of iron and 0.5 m³ of ore from your pack"). `game.player` then gives `tools.scanner`.
- Engine only for the pulse: `craft/Scanner.ts` (`scan`, `scanLine`) samples the voxel world on a 2.5 m grid within 36 m, gathers solid ore samples into 8 m pockets and returns the nearest six. In `VoxelViewport`, K with a scanner sends a pulse (6 s to recharge), draws a wireframe octahedron through the rock at each pocket, sized by how rich it looks, for 12 s, and says how many pockets it found and how far the nearest is. `Recipe.needs` and `Carried` take `iron`; `missing` says "an" before a vowel.
- `TestForge` checks the scanner's refusal; `Scanner.test.ts` and `Crafting.test.ts` the rest.

## Built in V22 (forge 360)

The iron air tank: the suit's first upgrade (the play design: gear answers the environment; a cheap suit forces short trips).

- `game.craft` knows a fifth recipe, `airTank` (1.5 m³ of iron and 0.5 m³ of rock). The refusal now names every material the item needs, iron first, joined with *and* (`join(filter(…))` in `cmd-game-craft`), so the older messages read as before.
- Engine: `survival/Needs.ts` `ratesFor(tools)` gives the suit's rates, with `AIR_TANK_SECONDS` (480, twice the plain suit's 240) when the player has the tank; `VoxelViewport` steps the needs and shows the air warning ("Air low: n s left") with them. The bench's hint once everything is made says so.
- `TestForge` checks the refusal; `Crafting.test.ts` and `Needs.test.ts` the rest.

## Built in V23 (forge 360)

The fabricator: the third rung of the crafting ladder ("fabricator (powered; electronics, thrusters, advanced blocks)"), thin: power from a solar panel and one product, the circuit board.

- The cabin gains a **fabricator** (block 76, type `fabricator`, across from the forge) and a **solar panel** on the roof (block 77, `solar`); 78 blocks now. `game.placeBlock` lets a cabin place up to 78, so cabins started before can add them.
- `game.fabricate` (`cmd-game-fabricate`, target the cabin): refused until both are placed ("the fabricator has no power: place the solar panel on the roof"), while it is at work, or without 0.5 m³ of iron and 0.25 m³ of ore in the pack; otherwise event `fabricating {world, item: "circuit", at, pack}`, kept as `fab {item, at}` on the ship.
- `game.takeFabricated` (`cmd-game-takeFabricated`): after 30 s (`FabMs`), event `fabricated {world, item, pack: {circuits: 1}}`. The pack gains `circuits`, a count that takes no room (at most 20).
- Engine: `craft/Fabricator.ts` (`fabAction`, `fabLeft`), the fabricator's mesh (a grey cabinet with a green screen and a tool arm), `ShipLayer.fabricatorNear` and `hasPlaced`, and U at the fabricator in `VoxelViewport` (`fabAt`, `fabHint`), the forge taking U when nearer. Circuit boards are for what the fabricator builds next (thrusters, bigger ships).
- `TestFabricator` checks the refusals and `TestCabin` the design; `Fabricator.test.ts` the engine's view.

## Built in V24 (forge 360)

Ion thruster kits: the fabricator's second product, the first ship part, a step towards the bigger ships the job board needs.

- `game.fabricate` takes `item`: `circuit` (the default, as in V23) or `ionKit`, 1 m³ of iron and 2 circuit boards, 60 s. `game.takeFabricated` gives a kit into the pack's `kits` (a count).
- `game.fitKit` (`cmd-game-fitKit`, target a ship): fits a kit from the pack, event `kitFitted {world, boost: 0.25, pack: {kits: -1}}`; the ship keeps `boost` (at most 0.5, two kits). Refused for a building, a ship with two, or a pack without a kit.
- Engine: `craft/Fabricator.ts` gains the kit (`KIT_MS`, `KIT_IRON`, `KIT_CIRCUITS`, `KIT_BOOST`, `MAX_BOOST`; `fabAction(…, item)`); at the fabricator U makes a circuit board and I a kit, the hint offering what the pack can make; by a ship, O fits a kit (`canFitKit`, `fitKit`). A ship's thrust is the pilot's skill times 1 + its boost (`thrustOf`).
- `TestFabricator` checks the refusals; `Fabricator.test.ts` the kit's timing and needs.

## Built in V25 (forge 360)

The ore barge: the job board's biggest ship, the first that needs ion thruster kits.

- `packages/world/designs/barge.json` (112 blocks): the freighter lengthened by five rows to 21 cargo holds (126 m³), with no more thrusters. A design's `lift` (`ShipDesign.Lift`, the barge's 0.5) is the share of its holds its stock thrusters lift; each kit's boost adds to it, so two kits lift a full hold.
- `game.startShip` takes `barge` once the player's Trade reaches 4 (`game.handIn` unlocks it at 300 trade xp, as it unlocks the freighter at 200).
- `game.loadShip` loads the barge up to `holds × 6 × min(1, lift + boost)` and then refuses with *the barge's stock thrusters lift only N of its M m³: fit ion thruster kits*. It also loads the freighter's eleven holds, which were missing from the blueprint since V11 (the *Ore for the new station* job could not be done).
- A new job, *Ore for the refinery* (`refinery-ore`, 100 m³ of ore, Trade 4, 200 xp), needs a barge.
- Engine: `liftOf(design, boost)` in `ship/Ship.ts`; a ship's line shows what its thrusters lift when that is less than its holds.
- `TestBarge` checks the unlock, the lift refusal and the freighter's holds; `Ship.test.ts` the lift and that the empty barge hovers.

## Built in V26 (forge 360)

Cargo weighs in flight: the barge's lift (V25) as physics, not only a loading rule.

- `ship/Ship.ts`: `CARGO_KG` (300 kg a m³) and `cargoOf(state)`; `ShipBody` takes `load` (m³) and adds it to its mass (`setLoad`), and `canLift(g)` says whether its thrusters, at the pilot's scale (skill times 1 + kits' boost), climb against a pull. `ShipLayer.sit` weighs the hold when a ship is taken.
- At 300 kg a m³ the ore barge climbs off the moon with half its hold on its stock thrusters, and with a full hold only with two kits; the freighter climbs full off the moon, the hauler and prospector full off the planet with air. A full barge cannot climb off the planet (2.27 m/s²) even with kits.
- While piloting, the ship's line says *too heavy to climb here* when the pull is more than its thrusters give.
- `Ship.test.ts` checks the weights and each ship's climb.

## Built in V27 (forge 360)

The jump drive: the first part made from something the moon's ground does not give.

- **The jump coil**: block 26 of each moon wreck is its drive core (`DRIVE_CORE_BLOCK` in `wreck/Wreck.ts`); salvaging it (`cmd-game-salvage`) also puts a jump coil in the pack (`Pack.Coils`), so a world holds two.
- **Making it**: `game.fabricate {item: "jumpDrive"}` takes a jump coil, 1 m³ of iron, 1 m³ of ore and 2 circuit boards, and 90 s (`DRIVE_MS` in `craft/Fabricator.ts`, which now has `fabTime(item)`); `game.takeFabricated` puts it in the pack as `drives` (`Pack.Drives`); a finished drive or kit is taken whatever boards the pack holds.
- **Fitting it**: `game.fitDrive` (`cmd-game-fitDrive`, event `driveFitted`, `Ship.Jump`) fits one from the pack to a powered ship, refused for a cabin, the skiff (no battery), a ship that has one or a pack without one.
- **Jumping**: `ship/Jump.ts` (`jumpTarget`, `canJump`): from the cockpit, M jumps a ship with a drive and at least half its battery (`JUMP_CHARGE`) to `JUMP_HEIGHT` (60 m) above the other body's top, the planet from the moon and the moon from the planet, spending half its charge; the pilot saves the place with `game.flyShip`, which has never limited distance.
- Keys: M at the fabricator makes a drive, M by a ship fits it, M in the seat jumps. `TestJumpDrive` checks the coil and the refusals; `Jump.test.ts` and the Fabricator test the rest.

## Built in V28 (forge 360)

The jump trial: the outpost's first contract that needs a jump drive.

- `contracts.json` gains `jump-trial` (Piloting, 150 xp, once): a ship with a jump drive fitted and 2 m³ of iron in its hold; a contract's `needs.jump` asks for `Ship.jump`.
- `cmd-game-handIn` refuses it with *this job needs a ship with a jump drive fitted*; `handInProblem` in `outpost/Outpost.ts` says the same on the contract board.
- Tests: `TestJumpDrive` (the refusal), `Outpost.test.ts` (the board's reasons), the contract count in `TestOutpost`.

## Built in V29 (forge 360)

Minerals in the ground: the first step of the user's *Ships from blocks* (forge `360-VoxelRPGDesign.md`), ships made from mined and refined materials rather than unlocked whole.

- `voxel/Types.ts`: six minerals as materials 4 to 9 (`MINERALS`, `mineralMaterial`, `mineralOf`, `MINERAL_TINT`): ferrite, silica and ice on the moon (`MOON_MINERALS`), malachite, wolframite and spodumene on the asteroids (`ASTEROID_MINERALS`, beside V8's generic ore); `MoonParams.minerals` gives each a share of the rock, veined by its own noise in `MoonGenerator.rockOrOre`.
- The mesher gives each vertex a `mineral` attribute (tint and weight); `terrainMaterial` tints the rock's grain toward it, so veins show on outcrops and in dug walls.
- `VoxelWorld.contentsOf` counts minerals by name; a dig's `took.minerals` goes to `cmd-game-editTerrain`, which keeps only the six names, bounds them by the sphere and the pack's room (minerals count against it), and adds them to the pack (`Pack.Minerals`, m³ by name).
- Mining: `HARDNESS.mineral` (4), and the work ring and label name the main mineral in its colour (`mineralsIn`, `workFor`). The scanner (K) finds minerals as well as ore, in pockets per kind, marked in each mineral's colour.
- Tests: `TestMinerals`, `Bodies.test.ts` (which minerals each body holds), `Mining.test.ts`, `Scanner.test.ts`.

## Built in V30 (forge 360)

Refining: the second step of *Ships from blocks*. The cabin's forge refines V29's minerals into components, the parts ship blocks will cost (V31).

- `game.smelt` takes `what`: `ore` (the default, into iron as in V20), a mineral or `rock`. A load is one kind, up to 2 m³, kept on the forge as `{ore, at, kind}`. `game.takeIngots` gives iron for ore, otherwise `parts` (counts that take no room, kept in `Pack.Parts`).
- Yields (`game.Refines`, the engine's `REFINES` and both blueprints agree): ferrite → 8 steel plates a m³, malachite → 10 copper wire, silica → 4 solar cells, wolframite → 3 tungsten nozzles, spodumene → 4 battery cells, all at 60 s a m³; rock → 6 bags of cement at 30 s a m³. Ice is not refined yet. A load too small to make one component is refused.
- Engine: `craft/Forge.ts` (`nextLoad`: ore first, then the mineral the pack holds most of, then rock of at least `CEMENT_MIN`; `forgeAction` gives `takeParts`; `partsFrom`, `msPer`, `PART_NAMES`). U at the forge loads and takes; the pack line lists the components.
- Tests: `TestRefine`, `Forge.test.ts`.

## Built in V31 (forge 360)

Blueprints from design chips: the third step of *Ships from blocks*, as the user chose ("blueprints first"). A design earned as a chip lays its outline out as a ghost, and each block costs components (V30) taken from the pack.

- `ShipDesign.Chip` marks such a design; the first is the **cutter** (`packages/world/designs/cutter.json`, 20 blocks: cockpit, two lights, six armour, gyroscope, battery, solar panel, eight thrusters). `game.startShip` refuses it until the sender's `unlocked.cutter`, and its `started` event carries `types`, the block types by index, kept on the ship (`Ship.Types`; `TestCutter` checks the blueprint's list against the design file).
- `game.placeBlock` reads the sender's pack for a ship with types: each block costs `game.BlockCosts` (armour 2 plates; cockpit 3 plates and 2 wire; thruster a nozzle, a plate and a wire; gyroscope 2 plates and 3 wire; battery 2 battery cells and a wire; solar panel 2 solar cells and a wire; light a wire; cargo 4 plates), taken with the `placed` event's `pack`, and is refused naming what the pack is short of. Other designs' blocks stay free until free building replaces them.
- The chip is earned by the outpost's new **cutter-chip** contract: 4 steel plates and 2 copper wire from the sender's pack (`needs.parts`; `game.handIn` reads the pack and its `handedIn` carries the pack's change), paying prospecting and unlocking the cutter.
- The contract formerly called *Cobalt for the shipyard* is now *Asteroid ore for the shipyard* (its id `cobalt-shipyard` is kept): the user asked not to use cobalt.
- Engine: `ship/Blueprint.ts` (`BLOCK_COSTS`, `blockCost`, `shortOf`, `costLine`, `pay`, `billFor`); the viewport's outline hint names a chip block's cost, a click on one the pack cannot pay is refused in place, and `handInProblem` checks a contract's parts in the pack.
- Tests: `TestCutter`, `Blueprint.test.ts`.

## Built in V32 (forge 360)

The hauler, freighter and barge become design chips: their outlines carry `types` (`cmd-game-startShip`'s `chips` table) and each block costs components like the cutter's; the contract and Trade levels that unlocked them now give the chip. A refinery block costs 6 plates and 4 wire. Ships started before V32 keep free outlines. `TestChipDesigns` checks every chip's list against its file; the test helper `refineParts` refines components in parallel cabins. The editor's *Start* tooltip gives a chip ship's whole bill (`billFor`).

## Built in V33 (forge 360)

Lime, coal and the landing pad.

- Two more minerals, under the green planet's soil (`PLANET_MINERALS`): **limestone** (material 10) and **coal** (11), dug into the pack by name (`cmd-game-editTerrain`'s names).
- The forge burns limestone into **lime** (6 sacks a m³, 30 s a m³). **Cement now takes lime**: 2 sacks a m³ of rock (`CEMENT_LIME`, `limeFor`), the load bounded by the lime carried. **Coal is fuel**: with 0.1 m³ in the pack a load burns it and is done twice as fast (`forge.rate` 2, `FUEL_COAL`, `FUEL_RATE`); coal is never a load.
- The **landing pad** (`packages/world/designs/pad.json`): a static chip design anyone may lay out, 25 `concrete` blocks (2 bags of cement each) and four lamps. A ship resting on a finished pad charges its battery (`ship/Pad.ts`, `padUnder`, `PAD_RATE`).
- Tests: `TestLimeAndPad`, `Forge.test.ts`, `Pad.test.ts`.

## Built in V34 (forge 360)

The bay floor (the user, 2026-11-27: small ships are hand-built only on a bay floor, whose docking clamp holds them, so ships need no wheels; an early building blueprint).

- `packages/world/designs/bay.json`: a static chip anyone may lay out: a `clamp` (4 plates, 2 wire) in a deck of 34 `deck` blocks (1 plate each) and four lamps.
- `game.startShip` takes `bay`: the cutter, hauler, freighter and barge are refused unless it names a finished bay floor of the same world within 12 m (`BAY_REACH`). The skiff, prospector and buildings stay free of bays.
- Engine `ship/Bay.ts`: `needsBay`, `bayNear`, `clamped`. The viewport's `startShip` stands a chip ship on the nearest finished bay's deck and names it (or says to lay one out); while flying, a ship resting on a bay with its helm idle is held by the clamp (`stepClamp`). A pad or bay floor is laid on the ground, not 2 m above it.
- Not built: one ship per bay (an empty bay), the outpost's own bay floor for the starting skiff.
- Tests: `TestBayFloor`, `Bay.test.ts`; the hauler, freighter, barge and cutter tests lay a bay first (`layBay`), and `refineParts` refines four components a load.

## Built in V35 (forge 360)

The refinery, the first industry building (360-VoxelRPGDesign.md › *Industry*).

- `packages/world/designs/refinehouse.json` (*Refinery*): a static chip of 12 concrete, a back wall of 4 armour, two `kiln`s (3 plates, 2 cement), a `control` block (2 plates, 3 wire) and two lamps; laid out once the `refinery-chip` contract (6 plates, 4 wire, 2 cement) unlocks `refinehouse`.
- Finished, its kilns smelt and refine like a cabin's forge (`game.smelt`, `game.takeIngots` on the building), but take loads of up to 8 m³ at rate 2, 4 with coal. Unfinished, it is refused.
- Engine: `ForgeSpec`, `forgeSpec(design)` (`craft/Forge.ts`; `nextLoad` takes the cap), `ShipLayer.kilnNear` (a finished refinery's kiln, found by `forgeNear`).
- Not built: two lines at once, feeding from storage (the pack still bounds a load).
- Tests: `TestRefinery` (`refineCement`), `Forge.test.ts`.

## Built in V36 (forge 360)

Storage, the second industry building.

- `packages/world/designs/depot.json` (*Storage*): a static chip of 12 concrete, four `rack`s (3 plates each) and two lamps; its blueprint comes with the refinery's chip or Trade level 2.
- `game.store {stock}` and `game.withdraw {stock}` move components (by count) and ore, rock, iron, dust and minerals (m³) between the sender's pack and a finished storage building's `stock` (event `stored`, folded into `Ship.Stock`; the pack's change rides on it). A withdrawal must fit the pack.
- `game.smelt {from}` feeds a refinery's kilns from a finished storage building within 30 m (minerals only, up to 8 m³; the pack still gives the coal), and `game.takeIngots {into}` puts what a forge made into one. Each also emits a `stored` event on the storage: Foundation's *Emit event* (`live.emit`) now takes a `target` pin and a `projection` config, so a command graph commits an event on another target of its type and area in the same batch, the commit expecting that target unchanged (`Decision.Read`).
- Engine: `storable`, `components`, `stockLoad` and `forgeAction`'s `stock` (`craft/Forge.ts`), `ShipLayer.depotNear`. In the viewport, U at a rack puts the pack in (all but the coal), H takes the components out, and a refinery with storage near is fed from it and puts its output into it.
- Not built: two kiln lines, the block works.
- Tests: `TestStorage`, `Forge.test.ts`.

## Built in V37 (forge 360)

The block works, the third industry building.

- `packages/world/designs/blockworks.json` (*Block works*): a static chip of 12 concrete, an `assembler` (4 plates, 3 wire, a nozzle), a `press` (6 plates, 2 cement), two robot `arm`s (2 plates, 2 wire, a cell each) and two lamps, laid out from the `blockworks-chip` contract (10 plates, 6 wire, 2 cells).
- `game.assemble {block, count, from}` (1 to 100 of armor, cockpit, thruster, gyro, battery, solar, light, cargo, concrete or deck) at a finished block works takes the block's components times `count` from a finished storage building within 30 m and puts `block:<type>` into its stock (events `assembled` on the works, `stored` on the storage, one batch).
- Storage keeps finished blocks as `block:<type>`; `game.store`/`game.withdraw` move them to and from `Pack.Blocks` (no room taken). `game.placeBlock` on a chip design's block takes one finished block of its type from the pack, when there is one, in place of its components.
- Engine: `ship/BlockWorks.ts` (`nextAssembly`: the block the blueprints laid out still want most that storage pays for, at most 10 a press; `wantedBlocks`, `affordable`), `blockCost(types, index, blocks)`, `ShipLayer.assemblerNear`. In the viewport, U at the assembler assembles from storage near it; H at storage takes blocks with the components; a ghost block says *place a finished armor from your pack*.
- Not built: robot arms placing blocks on a ship themselves (the shipyard, next).
- Tests: `TestBlockWorks`, `BlockWorks.test.ts`.

## Built in V38 (forge 360)

The shipyard, the fourth industry building (the user, 2026-11-27: arms build only a ship laid out on a bay in the yard).

- `packages/world/designs/shipyard.json` (*Shipyard*): a static chip of 12 concrete, two `crane` pillars (6 plates, 2 wire each), four robot `arm`s and two lamps, laid out from the `shipyard-chip` contract (12 plates, 8 wire, 4 cells, 2 nozzles).
- `game.armBuild {ship, from}` at a finished shipyard places up to 8 blocks of a cutter, hauler, freighter or barge (the designs only laid out on a bay) within 25 m of it, in block order, each taking one `block:<type>` from a finished storage building within 30 m. Events: `armsWorked` on the shipyard, `armPlaced {indices}` on the ship, `stored` on the storage, in one batch.
- Engine: `yardShip` and `armPicks` (`ship/BlockWorks.ts`, agreeing with the server), `ShipLayer.craneNear`. In the viewport, U at a crane sets the arms to the nearest unfinished ship the yard builds.
- Not built: arms that move, arms working on their own over time, and the spaceport.
- Tests: `TestShipyard`, `BlockWorks.test.ts`. The refining helpers of the game tests retry a smelt whose dig the pack does not hold yet (`smeltSettled`), seen once under load.

## Built in V39 (forge 360)

The spaceport tower, the first part of the spaceport (the user's industry plan: pads from blueprints, lights, generators and refuelling before it is operational).

- `packages/world/designs/tower.json` (*Spaceport tower*): a static chip of 9 concrete, a control desk, two fuel `tank`s (5 plates, a wire each), two solar generators and four lamps, laid out from the `spaceport-chip` contract (10 plates, 6 wire, 4 solar cells).
- `game.openPort {pad, pad2?, from}` at a finished tower opens a port over one or two finished landing pads within 40 m once a finished storage building within 30 m holds 10 m³ of ice for fuel (the ice stays). Event `portOpened {pads}`, folded into `Ship.Port`.
- Engine: `portOf`, `portPads`, `padCharge(charge, dt, rate)` (`ship/Pad.ts`), `ShipLayer.towerNear`. U at a tank opens the port over the nearest finished pads; a ship resting on an open port's pad charges three times as fast.
- Not built: launching the larger ships from the port, docking bays, fuel burned by flights.
- Tests: `TestSpaceport`, `Pad.test.ts`.

## Built in V40 (forge 360)

Docking bays and launches (the user's industry plan: a new ship needs an empty docking bay; the larger ships launch only from a spaceport).

- A chip ship (cutter, hauler, freighter, barge) started on a bay floor is held by its docking clamp: `started` carries `bay` (`Ship.Bay`), and `game.startShip` also emits `docked {ship}` on the bay floor (`Ship.Holds`) in the same batch. A bay floor that holds a ship refuses another (*already holds*).
- `game.launchShip {tower?}` lets a finished ship go: `launched` on the ship (clears `Bay`) and `undocked {ship}` on its bay floor (clears `Holds`). A cutter or hauler launches anywhere; a freighter or barge only through a spaceport tower within 40 m whose port is open (V39).
- `game.flyShip` refuses a pilot in a ship still clamped (*launch it first*).
- Engine: `ship/Dock.ts` (`docked`, `launchPlan`, `launchTower`, `bayFree`). F at a clamped ship's cockpit launches it (through the nearest open tower for a freighter or barge) and sits; the hint says why when it cannot.
- Not built: the shipyard's own bay launching the hauler, fuel burned by launches (parking back on a bay is V41).
- Tests: `TestDocking`, `Dock.test.ts`.

## Built in V41 (forge 360)

Parking back on a bay: a flown cutter, hauler, freighter or barge brought slowly over a free bay floor parks on it, so a ship comes home to the yard.

- `game.dockShip {bay}` (target the ship): `parked {bay}` on the ship (sets `Bay`, clears `Pilot` and `V`) and `docked {ship}` on the bay floor (`Holds`) in one batch. Refused for a ship that is not a chip ship, one already clamped, one someone else flies, one moving faster than 2 m/s, or a bay floor that is unfinished, full, in another world or more than 12 m away.
- A parked ship is clamped as in V40: `game.flyShip` refuses it until `game.launchShip`, and no new ship starts on its bay.
- Engine: `ship/Dock.ts` (`freeBayNear`, `parkPlan`, `PARK_SPEED`). While flying near a free bay floor the hint offers *P: park* (or asks to slow down); P stands the pilot up beside the cockpit and sends the `dock` intent.
- Not built: the shipyard's own bay launching the hauler, fuel burned by launches.
- Tests: `TestDocking` (parking), `Dock.test.ts`.

## A story as data (forge 393b-1)

The story game's steps, dialogues, captions and items are files, not code. `features/game/packages/<id>/` holds one folder to a game (`sample` is the built-in one, played where an area belongs to no game):

| File | Holds |
|---|---|
| `game.json` | `id`, `title`, `description`, `format` (1) |
| `story/lines/<id>.json` | a line of the story: its steps in order. One line is `main`; others are side lines |
| `story/steps/<id>.json` | `title`, `how` (what the player is told to do), `ready?` (when it can be reached; else once the step before it in its line was), `gives?` and `spends?` (`{<item>: n}`, the first time it is reached), `says?` (said once it is) |
| `story/scenes/<id>.json` | `captions` (`lines`, one every `every` seconds, then the `step` they end in) or `texts` (the engine's own words said another way, since 393b-4: below); `when?` |
| `items/<id>.json` | `title`, `note?`, `color?`, `gathered?` (`{at, order}`: a place where things are gathered) |
| `dialogues/<id>.json` | a talk: a speaker, a `start` node, and `nodes` of a line with answers that lead to another node or end it; `for` and `when` make it take the place of another person's talk for a while, and `reaches` is the step its end reaches |

- **Conditions** (`ready`, `when`) read `done.<step>`, `items.<item>`, `told`, `day`, `hour`, `night` (the calendar night), `dark`, `greater` and `lesser` (how much of each moon is lit), with `&& || !`, comparisons and arithmetic. They can call nothing and change nothing. Go's `story.Compile` and the engine's `story/Condition.ts` agree through `features/game/story/testdata/conditions.json`, which both test.
- **Checks**: `story.Load` refuses a file that names a step, item or dialogue that does not exist, a condition that does not read, a step in no line or one that waits for itself (through others too), an unknown field or a file of another kind, always naming the file. The server does not start with a package that fails.
- **Texts** may hold `{names}` which the engine fills, such as `{herb}` or `{card}`.
- **Server**: the `game.package` query gives the package whole; the *Story package* node (`game.storyPackage`) gives its step and item ids to the `game.reachStory` graph, and the `game.stories` projector gives and spends what a step's file says. A player's place keeps its shape and step names, so saves go on.
- **Engine**: `story/Package.ts` `Story` answers what is ready, held, next and said. Call `viewport.setStory(pack)` before `playStory`; without a package there is no story to play. How each mechanic works is code, what it is made of is data since 393b-2, where it happens since 393b-3, and which mechanics it has since 393b-4 (below).
- **Tests**: `features/game/story` (loading, refusals, conditions), `TestSamplePackage`, `story/Condition.test.ts` and `story/Package.test.ts`, which read the same files.

## Scenes and mechanics as data (forge 393b-2)

How a card is drawn, a body grows cold or a scent carries is the engine's. Which there are, how much, when and in what words is the package's:

| File | Holds |
|---|---|
| `rules.json` | required: `clock` (seconds to an hour, first night, start, dawn, dusk, wake), `moons` (`greater`, `lesser`: `period`, `offset`, and the share lit that counts as `dark` and `full`; `none`), `hum` (the inner pool: breath, cost, how it recovers, `pool`), `body`, `reading`, `senses` |
| `cards/<id>.json` | the deck a day's card is drawn from: `title`, `meaning`, `order`, `effect?` |
| `dishes/<id>.json` | what a hearth cooks: `title`, `line`, `herb`, `also?`, `chill?`, `hunger?`, `clears?`, `cleared?`, `dream?`, `when?`, `order` |
| `journal/notes/<id>.json`, `journal/links/<id>.json` | what is written down once a `step` is reached; what two notes put together tell, and the `step?` that reaches |
| `wards/<id>.json` | a ward to lay, its id the step it reaches: `at` (a place), `when`, `gathers?` (`item`, `place`, `spot`, `says`, `model`, `sense?`: what waits to be taken while it is the next to lay and none is held), `lacks` (what is said without an item it takes), `heals?`, `order` |
| `senses/<id>.json` | a `smell` or `sound`: `text`, `from`, `range`, `place?` (else where a ward's gathering names it), `step?`, `when?`, `order` |
| `finds/<id>.json` | what is looked at for a `step`: `title`, `text`, `model`, `place` and where from it (`x`, `z`, or `along` and `side` of its road), `sense`, `order`, `last?` with `early` (said before the others were seen) |
| `companions/<id>.json`, `nights/<id>.json` | who goes with the player and how they fight; a night of holding a house |

- **Effects**, of a card or of an item held: `speed`, `chill` and `cook` multiply, `hum` adds, `reveal` shows what is hidden, `ache` is what the chill does not fall below; `when?` limits it. `Story.effects(state, card)` adds them up.
- **Scenes** may also be `pages` (`title`, `lines`, then `step`) or a `reading` (`with`, the dialogue it takes the place of, `opening`, `kindly`, `thin`, `question`, `cards`, `tells`, `step`); captions may say that time `passes`. A step may teach a skill (`teaches`).
- **Checks** (`story/Mechanics.go`): everything named must exist, every order is given once, numbers are in range, and a scene holds only its kind's fields. The *Story package* node's `tells` is what `game.reachStory` lets `told` be.
- **Engine**: `Story` answers for all of it, `story/Rules.ts` has the types, and functions that need a number take the rules. `moons(night, calendar)` takes a sky; without a story the engine has one of its own.

## Where a story happens, as data (forge 393b-3)

An author lays the ground out as they like, so the story never says *at 12, 30*. An area is known by what is true of it, a place by the pieces that stand there, and what is seen there is a model of plain shapes:

| File | Holds |
|---|---|
| `areas/<id>.json` | `title`, and what it is known by, all of which must hold: `start` (the story begins in it), `inside` (rooms), `empty` (nobody lives in it), `with` (somebody with this dialogue does), `called` (its name holds this). `blessed?`: sleeping there brings a dream. `layout?` (`pieceSet`, `width`, `depth`, `pieces` whose doors `lead` to other areas, `people`): what the Area tab lays out |
| `places/<id>.json` | `area`, `at` (below), `reach?` in metres, `when?`; `does` (deeds in order: a `step` or a `scene` of captions or pages, on coming there or `by: rest`, `when?`, `waits: greaterDark`, `again?`, `hint?`), `says` (`on: enter` or `begins`, `text`, `when?`, `nights?`), `gather` (`step` reached when all is taken, `says`, `model`, `hidden?`, `spot?`) |
| `props/<id>.json` | `place`, `model`, `when?`, `step?` (while it can be reached), `hidden?`; `trail` (`to` another place, `every` so many metres) or `along` two shares of a road |
| `models/<id>.json` | `parts`: a `shape` (`box`, `ball`, `cylinder`, `cone`, `ring`, `disc`, `plane`, `torus`, `light`, `ashes`) with its `size`, or `parts` of its own; `at`, `turn` (degrees), `scale`, `color` (or `item`, the color of what is gathered), `glow`, `shine`, `opacity`, `rough`, `flat` |

- **How a place is found** (`at`), one way of: `piece` (its first, or the `southeast` one, by `cell` and metres `by`, or its `door`), `each` piece of some kinds (`shared`: what is gathered there spread over them), `hearth` or `hearthstone`, `edge` with `in` metres, `middle` (with a road `to` the north edge), `open` free cells `near` a piece, or `all`. An area without the piece has no such place, and nothing happens there.
- **Engine**: `story/Places.ts` finds areas and places, `story/Props.ts` builds models and trails, and `story/Ground.ts` (`Ground`) says for the area shown what stands there, can be gathered, found and sensed now. `AreaViewport` draws that and runs the deeds; it knows no place by name. `Samples.ts` and the files that each placed and drew one thing are gone.
- **Checks** (`story/Places.go`): everything named must exist; one area begins the story and each of the others says what it is known by; a place is found one way; a prop stands at one spot; a trail stays in its area; a ward's step spends what the ward says is lacking; a layout is within its size (`TestPackageLayouts` fits it to its piece set). A model has at most 400 parts, six deep, 64 segments to a round, and nothing over 500 m, so a file cannot stop a browser.
- **Tests**: `story/story_test.go` (a refusal for each check), `story/Places.test.ts`.

## Which mechanics a story has, and its words (forge 393b-4)

The engine knows how a fight, a night of holding a house, cooking or a dream works. Which of them a story has, which step each opens from or reaches, its foes and what is said are the package's:

| File | Holds |
|---|---|
| `play.json` | required, though it may be `{}`: `begins` (the step the opening ends in, `until` another), `road` (going to another area by a signpost), `fight` (winning one), `rest`, `sleep`, `card` (putting the day's card away), `body`, `stillness`, `cook`, `herbal` (with its `lists`, each `at` a place and `when`), `almanac`, `notes`, `focus`, each a `step` it reaches and a step it is there `from`; `greets` (`when`, `says`: said on coming to a blessed area) and `raider` (the creature that comes on a night of hearth defence). A mechanic left out is not in the story |
| `creatures/<id>.json` | a foe: `title`, `color`, `hp`, `vitalOnly?` (only the neck or the heart ends it), `speed`, `reach`, `clawEvery`, `claw`, `tell`. Somebody in an area whose `kind` is a creature's id is that foe |
| `nights/<id>.json` | also when a night begins and ends the story's steps: `step?` (reached when it comes), `holds` (reached by holding the house), `here?` (only in a blessed area), `far`, `come`, `begins?`, `says?`, `lost` |

- **A step may be followed by another by itself**: `then` (`step`, `after` seconds, `sound?`, one the engine makes: `howl`). Pages may come to a sleeper (`asleep` on the scene, once its step can be reached and its `when` holds). An item with `mends` is gone after a warm night's sleep.
- **Words**: `story/words.json` (Go) and `story/Words.ts` (the engine) hold the same plain words for every button, hint and line the mechanics say, grouped as `opening`, `light`, `card`, `body`, `stillness`, `cooking`, `herbal`, `sleep`, `dream`, `reading`, `notes`, `almanac`, `fight`, `defence` and `hints`; `story/Words.test.ts` fails when the two differ. A package says any of them its own way in a `texts` scene with the group's id, naming only those it changes. `story.Load` refuses a group or name the engine does not ask for, and a `{name}` it does not fill, so a story can never lack a text.
- **Engine**: `Story.play`, `open(mechanic, done)`, `words(group)`, `nightNow`, `asleep`, `mending`. `Combat` and `HearthNight` are given their creatures. No engine file names a step, a person or a place, or reads a package's files; only its tests and the demo do.
- **Piece sets** (`features/game/piecesets`) stay with the engine: they are the editor's library of plain farmland and rooms, for any game. A game's own sets come with its files (forge 393j).
- **The sample**: `packages/sample` is *The mill*, thirteen steps with invented people, using each kind of scene and most mechanics once. Its straw man is also who comes in a night of hearth defence (`play.raider`); a game that names none is offered no such night. `story/Sample.test.ts` plays its steps, and `yarn dev` in `frontend/engine` plays it at `/area.html?play=1`. Copy it to begin a package, and use it in tests and guides.

## Games as definitions (forge 393c-1)

A game people make is theirs: a definition on the `def` stream, and each thing it is made of a definition of its own. Two people at work on two steps never meet, and every change is an op that is undone by request.

| | |
|---|---|
| **Game** | target type `game`, projector `game.games`: `{id, title, description, format, deleted, version, createdAt, updatedAt}`. Its id is made from its title (*The mill* is `the-mill`, a second one `the-mill-2`) and never changes |
| **Part** | target type `gamePart`, id `<game>_<kind>_<id>`, projector `game.parts`: `{game, kind, id, value, deleted, version, updatedAt}`. `value` is exactly what the part's file in a package holds |
| **Kinds** | `story.Kinds` (`story/Files.go`), one per kind of file: `rules` and `play` (one of each, no id), `creature`, `line`, `step`, `scene`, `item`, `dialogue`, `card`, `dish`, `note`, `link`, `ward`, `sense`, `find`, `companion`, `night`, `area`, `place`, `prop`, `model`. Each has its folder, what it is, and `Fields()`, read from the Go type so that it is never out of date |

**Commands** (all need `game.write`; each a tool): `game.create {title, description?, from?}` copies its first parts from a package (`blank`, one step, unless told `sample`) in one commit; `game.set`; `game.delete` and `game.restore` (its parts are kept); `game.putPart {game, kind, id, value}`; `game.changePart {game, kind, id, set}`, a JSON merge patch, so two people changing two nodes of a dialogue both keep their change; `game.removePart`. The target of the part commands is worked out from their arguments: leave it out. Their tools report `check`, what the change left wrong.

**What is refused, and what is only said.** A part is refused when its own file would be: an unknown field, a wrong type, an id that is not its own. What it names of the rest of the game may not be there yet, so a step can be written before the line it goes in: `game.check {game}` gives `{ok, file, message}`, the first thing wrong by the path its file would have. `game.package {game}` is the game put together, sent again when it changed and is whole; while it is not, those following it keep the last whole one. Without `game` it is the built-in story as before.

**Queries**: `game.games {deleted?}`, `game.parts {game, kind?}` by `<kind>/<id>`, `game.check`, `game.package`. `game.partKinds {}` gives an editor what it needs to draw a form for any kind (forge 393c-5): its title, description, folder, whether there is only one, an example and a `schema`, read from the same Go type as `Fields()`: `type`, `properties` in `order`, `required`, `items`, and for a text what it may be, either the ids of a kind of part (`of`, or `condition`) or a fixed list (`in`). Those two come from struct tags, so **a new field that names another part takes an `of` tag**, and one that takes a few words an `in` tag. A game is put together again once it is still for 100 ms, since making one commits hundreds of parts at once. **Tools**: `game.describe {game?}`, `game.readPart`, `game.partKinds {kind?}` (a kind's fields and an example from the sample).

**Files and parts are the same thing.** `story.Files` takes a package apart into its parts, `story.Build` puts parts together and checks them as `story.Load` checks a folder, and `story.Write` gives a part's file its one form: keys in order, two spaces, a line end. The built-in packages are held to it byte for byte by `TestFiles`.

**Undo**: the scope `game:<id>` holds a game's ops and its parts'. Changes to two fields of one part are undone apart; making a game that others have changed since is not undone unless forced. Reading game ops in the log needs `game.read`.

Worlds do not belong to a game yet.

## Playing a game from its own parts (forge 393c-2)

**An area of a game.** A `gameArea` has `game`, the game it belongs to, and `part`, which of the game's `area` parts it is; both are set by `game.createArea` or `game.setArea` and refused when the game has no such part. The ground is laid out as any area's is. With a `part`, the engine takes the area for that one of the story's by it alone (`isArea`), whatever stands there. An area without a game is as before: it plays the built-in story and is known by what stands in it.

**`game.layOutAreas`** (its target the game) makes in one commit every area whose part has a layout and which is not made yet, with its pieces, its people and its doors leading to each other. Areas there already stay, but for a door that leads nowhere yet. An area it makes has the id `<game>_<part>` (`GameAreaID`), so two people asking at once make one, and one deleted is brought back. A layout that does not fit is refused by its area. Undoing it deletes what it made, and is a conflict once somebody has changed one of those areas.

**What people say.** `game.placeNpc` takes a dialogue of the area's game there, and of the built-in story elsewhere.

**Playing.** The Area editor follows `game.package {game}` of its area's game. A change to the game shows to who is playing it (`setStory` may be called while a story is played), and one that leaves it not whole does not until it is.

**A player's place.** `cmd-game-reachStory` reads the starting area's game and gives it to the *Story package* node (`game`), so a step this game does not have is refused. The node reads the parts as they are, whole or not, so a place is saved while somebody is in the middle of a change. The `reached` event carries what the step `gives` and `spends` as the command read them, since a projector may read nothing but its events and a game's steps change; an event from before gives nothing.

## A game as files (forge 393c-3)

A game is written as the files of a folder and read back, for a git repository, a copy, or somebody's own editor.

- **`game.files {game}`** (a query) gives `{game, files: {<path>: value}}`, whole or not. `story.Write` turns a value into its file's bytes, the same for the same value. An area's file holds the area as it stands in the Area editor: every piece and person with its id, in the order of the ids, and where its doors lead within the game. A door that leads out of the game is in no file.
- **`game.putFiles {files, whole?}`** puts, changes (whole) and removes (`null`) several parts in one commit, undone as one; `game.json` sets the title and description, never the id. With `whole` it is refused unless the game is whole afterwards. A layout put on an area that is made lays it out anew; a door that led out of the game keeps doing so. One that says the same already is left alone.
- **`game.create {title, files}`** makes a game of files, which must be whole; `game.json` gives its id.
- **`game.layArea`** replaces all of an area at once. It is what takes a relaid area back.
- **`story` (`Paths.go`)**: `ReadPaths` (a folder's game, checked), `Changes(have, want)` (what takes one to the other), `Same` (a layout whose pieces have no ids yet is the same as one laid out from it), `PartOf` (a path's kind and id).

One change is at most 4 MB of files and 1000 events. What else a folder holds, notes, pictures, a README, is no part of the game: Axiom neither reads nor keeps it, and whoever writes the files back leaves it there. Forge's `forge game check|export|import <folder>` do that for folders.

## Branches of a game (forge 393c-4)

A game has branches, commits and merges as an app does ([Apps.md](Apps.md) › *Built in forge 19a to 19e*), through the same code: `apps/branches` asks what kind of owner a branch has.

- **An owner of branches** is a `branches.Owner` on the point `apps.branchOwner`, registered with `branches.ContributeOwner`: which types it holds, which parts are one's own, its rights, how a part lands and what makes a merged one wrong. A game's branches are kept under `game_<id>` (`game.BranchOwner`). No app may have an id that begins so (`apps.KeptPrefixes`), and neither kind's commands reach the other's branches.
- **What a branch holds**: the game itself (`game.set`), its parts and its areas. An area is a branch's only when it is the game's, so on a branch one is made with `game` and never taken out of it. Making, deleting and restoring a game are `main`'s alone.
- **Changing on a branch**: every other `game.*` definition command, sent with the app `game_<id>` and the branch. The undo scope is `game:<id>@<branch>`.
- **Reading a branch**: `game.parts`, `game.files`, `game.check` and `game.areas` take `branch`, and so do the tools `game.describe` and `game.readPart`. Play is always `main`'s.
- **Commands**, all of `{game, …}`: `game.branch.create {name, from?, title?}`, `game.branch.abandon {branch}`, `game.commit {branch?, message, merge?}`, `game.discard {branch?, type, id}`, `game.merge.request {source, target?, again?}`, `game.merge.resolve {merge, type, id, path, take, value?}`, `game.merge.complete {merge}`; then `game.commit {merge}` on the target. **Queries**: `game.branches`, `game.history`, `game.partAt`, `game.merges`. All need `game.write` or `game.read`; nobody has to approve.
- **Merging** is by key: two nodes of one dialogue or two pieces of one area merge, the same field changed on both is a conflict at its path (`gamePart:mill_dialogue_miller.nodes.greet.text`). Each merged part is read again as its kind and each area checked as the Area editor would; what cannot be both, such as two trees on one cell, is on the part as `wrong` and stops the landing (`merge_wrong`) until one side changes. A part's own `version` and times are no difference and no conflict.
- **At most 1000 parts land at once**, one commit's limit.

Tests: `features/game` `TestGameBranchesMerge`, `TestGameBranchConflicts`, `TestGameBranchBounds`; `features/apps/ops` `TestUndoOnGameBranch`.

## Recording play (forge 393l-1)
With `GAME_RECORDING=<folder>` the package's tests write what they played, one file a test: every command with its answer, every event of the `game` stream, and the ships, packs, players, crops, wildlife, wrecks and surges at the end. Ids made on the way and times are written by their order, so two runs of the same game give the same files, and `diff -r` shows what a change did to it:

```bash
GAME_RECORDING=/tmp/before go test -count=1 -timeout 25m ./features/game
```

A test sends one command after another as a player does, so `stack.ok` waits until what the command changed can be read. The tests of ships and crops run beside each other: most of their time is waiting for a forge.

## A world of a game (forge 393l-2)

A world plays a game as an area does. `gameWorld` has `game`, set by `game.createWorld` or `game.setWorld` and refused for a game there is not; an empty one takes it out. A world without a game, and every world made before, plays the built-in package. What is built in a world stays when its game changes; a ship of a design the game does not have is not drawn.

**The parts.** Four more kinds in `story.Kinds`, each with its form in the Game Builder and its schema from the same struct (`story/World.go`):

| File | Kind | Holds |
|---|---|---|
| `world.json` | `world` (one) | the `outpost`: who speaks for it, and its `contracts` in order; and the world itself ([below](#the-world-itself-forge-393l-4a)) |
| `blocks/<id>.json` | `block` | `title`, `mass`, `color`, `glow`, `shape` (slab, glass, frame, bed, bench, furnace, desk; else a box), `does` (seat, thrust, turn, store, power, hold, refine), `cost` in components, `assembled` when an assembler makes it |
| `designs/<id>.json` | `design` | a ship's or building's `blocks`, `static`, `chip`, `lift`, `crew`, and the three below |
| `contracts/<id>.json` | `contract` | `skill`, `xp`, `needs`, `design`, `unlocks`, `job`, `level` |

A game with a `world` may have no `play` and no `rules`: it is a world alone, and has no story to play in an area.

**What a design can do stands in place of its name.** No blueprint, Go file or part of the engine asks which design it is:
- `can` names what people do in it: `bed`, `bench`, `forge`, `fabricator`, `store`, `assembler`, `arms`, `bay`, `pad`, `tower`. Each says the block it is done `at`; whether that block `alone` is enough or the whole building must stand; and what it needs `power` from. A forge says its `load`, its `rate` and whether it is `fed` from storage near it.
- `needsBay`, `launchesFrom` and `ground` say where it is laid out, launched and stands.
- `opens` says when a player may build it: once they unlocked it or one of `with`, or have a `skill` at a `level`. `says` is what they are told until then. Left out, it is open from the start.

**Where it is read.** The *Story package* node takes a `world` and gives the `designs`, `blocks` and `contracts` of the game it belongs to, worked out for a command to decide by (the indices of the blocks a use is done at, the seat, the holds). The engine reads the same package through `game.package`: `VoxelViewport.setPackage`, with `story/World.ts` for what follows from it (`opened`, `finished`, `contractList`). `game.shipDesigns {world}` and `game.contracts {world}` stay for tools.

**Names that are left** are listed in `TestGraphsNameNoDesign`; the list may only get shorter. 

Tests: `features/game` `TestWorldsOfGames`, `TestWorldInGame`, `TestGraphsNameNoDesign`; `story` `TestWorldAlone`; the engine's `story/World.test.ts`.

## What a world gives and what is made of it (forge 393l-3)

Three more kinds of a game's parts, beside those of *A world of a game* (`story/Making.go`, each with its form and its schema). What is dug, refined and made is read from these by the blueprints and by the engine, neither of which names any. The constants the V sections above speak of (`RECIPES`, `REFINES`, `MINERALS`, `PART_NAMES` and their like) are gone; what they held is in `packages/world`.

| File | Kind | Holds |
|---|---|---|
| `materials/<id>.json` | `material` | `title` and `many`, `kind`, `order`, and what goes with it: `color` and `found` (a vein's), `most`, `how`, `fuel`, `fits` |
| `recipes/<id>.json` | `recipe` | `at` (bench, forge, fabricator, or a ship's refinery), `takes`, `gives` or `tool`, `seconds`, and what the player is told (`starts`, `made`) |
| `tools/<id>.json` | `tool` | what having it changes: `digs` (bite, pace, power), `air`, `scans`, `guards` |

- **A material's `kind` says how it is counted.** `ground` is what the engine's ground is made of (`dust`, `rock`, `ore`), a `vein` runs through the rock and `bulk` is made: they are m³ and take room in a pack. A `part` (what blocks cost and a store keeps) and a `thing` are counted and take none. A pack keeps veins under `minerals` and parts under `parts`, as it always did.
- **A vein** is at `found` of a body's rock (a share, by moon, asteroid or planet) and runs by the pattern of its `order`, so a changed order moves it and two may not share one. A window meshes no ground before its world's game is known, and meshes it again when its veins change (`VoxelWorld.setGround`).
- **Amounts at a forge are for a m³** of its `load`; one forge recipe is `plain`, made when a load is not named. A material with `fuel` burns under any load. A fabricator makes three things at most, one for each of its keys, and a refinery one.
- **`fits`** is what a material does fitted to a ship: `thrust`, up to `most` for all of them, or `jump`.
- **A contract's `needs`** are `complete`, `jump`, and amounts by material in the ship's `hold` or in the `pack`. A tower's use says what it `burns`.
- **In a blueprint**: *Story package* gives `materials`, `recipes` and `tools` of the world's game. *Pack holds* (`game.packHolds`), *Bill* (`game.bill`) and *Pack change* (`game.packChange`) say what a pack has, what it is short of in the materials' own words, and the change an event carries. In the browser the same is `craft/Making.ts`.
- **What was made with is kept, what comes out is read.** The event that starts a load or a job holds what was taken from the pack; how long it takes and what it gives are read from the recipe when it is taken out. A recipe that is gone gives nothing and says so.
- **Events** `handedIn` and `refined` say what they changed as `cargo {<material>: m³}`, and `ingots` as `gives`. The folds still read the fields of before.

Tests: `story` `World_test.go`; `features/game` `TestWorldsOfGames` (a game with a vein, a tool and a recipe of its own) and the tests of every use; the engine's `craft/*.test.ts` and `voxel/Bodies.test.ts`, over the built-in package (`story/World.fixture.ts`).

## The world itself (forge 393l-4a)

`world.json` also says how a world is made beside its moon and what there is in it (`story/Land.go`, where each number is described; the form and the schema come from it). A world's moon stays its own, the generator set in the World tab. The constants the V sections above speak of (`PLANET`, `RipeSeconds`, `SurgePeriodMs`, `NEEDS` and their like) are gone; what they held is in `packages/world/world.json`.

| Key | What it is | Left out |
|---|---|---|
| `planet` | where the planet with air is, its size, hills, soil, air, colour from afar and `sea` | there is none, and `crop`, `herd`, `fish` and `jump` are refused |
| `asteroids` | the sizes, heights, ore and pull of those a world's generator asks for | there are none |
| `wrecks` | what lies broken on the moon: a `design`, how many and where, the `work` to tear a block off, what each `gives`, and `finds`, what single blocks hold (material or a manual) and the words for it | there are none |
| `crop`, `herd`, `fish` | what is grown, hunted and caught on the planet: its `title`, times and the rations it gives | not offered |
| `surge` | what comes down on the moon at set times, how many, how hard and what one gives | nothing comes |
| `turret` | how far and how often a tool that `guards` shoots | needed when a tool guards |
| `body` | how fast air, food and health go and come back | a player needs nothing |
| `jump` | the battery a jump takes and where it comes out | there is nowhere to jump to |
| `landing` | the pod a player first comes down in | they stand there |
| `outpost` | who speaks for the contracts, as before | none is built at the pole |
| `goals` | the line of steps shown as goals ([below](#goals-and-words-of-a-world-forge-393l-4b)) | no goals are shown |

- **In a blueprint**: *Story package* gives it as `land`, and *Where in a world* (`game.where`) says how high a point is above the moon and the planet and whether it is near enough to either to be played in. No blueprint has a world's distances in it.
- **In the browser**: `VoxelViewport.setPackage` makes the ground from it (`groundOf`, `VoxelWorld.setGround`) and lays the planet, herd and wrecks again when they change. Nothing is made, and nobody lands, before the game is known.
- **A pack holds 4 m³** still, a constant (`PackCapacity`): a pack is a projection, which cannot read a game's parts.
- **A block torn off a wreck** needs room for all it gives that is measured in m³, and is refused in a world there is not.

Tests: `story` `World_test.go`; `features/game` `TestWorldsOfGames` (a game with a planet, wrecks, crop, herd and guard of its own); the engine's `voxel/Bodies.test.ts` and the tests of every piece, over the built-in package.

## Goals and words of a world (forge 393l-4b)

**Goals.** `world.json`'s `goals` names one of the game's lines, and its title and steps are the panel at the side of the view. Each step has `reached`, a goal, in place of what a story's step has (`ready`, `gives`, `says`). The first one not reached shows its `how`; one after it may be reached first. A world that names no line has no panel. Nothing is stored: the panel is worked out from what the server keeps and what the window saw (`objectives/Goals.ts`).

A goal is written as a condition is, and reads other facts:

| Fact | Is |
|---|---|
| `walked`, `flown` | whether this window's player set foot in the world, and flew in it |
| `laid.<design>`, `built.<design>` | whether one was laid out in the world, and finished |
| `handedIn.<contract>` | whether the player handed it in |
| `pack.<material>`, `hold.<material>` | how much the player carries, and all the world's holds have |
| `food` | the rations carried |

An id with dashes is written `handedIn['first-job']`. `story.CompileGoal` and the engine's `goal` agree through the `goals` of `testdata/conditions.json`. `game.check` refuses a goal that reads a fact there is not, or a design, contract or material the game does not have, and a step of `goals` without `reached`.

**Words.** Every line the world view says is in `story/WorldWords.ts`, plain, and in `story/words.json` beside the story's: `world`, `ships`, `buildings`, `making`, `wilds` and `outpost`. A game says any of them its own way with a `texts` scene of that id, as a story does; `{names}` in a line are filled in, and a scene may only name lines there are. A change reaches a window that is open.

- **To add a line**: put it in `WorldWords.ts` and `words.json` (`Condition.test.ts` compares them), and say it with `this.say.<scene>(name, vars)`; never write one in the viewport.
- **What is said about something done** (what was crafted, forged or fitted) stays 2.5 s, a landing 5 s, before the line of keys comes back.

Tests: `story` `TestWorldGoals` and the tests of conditions; the engine's `objectives/Goals.test.ts` and `story/Condition.test.ts`.

## Decisions to review after seeing it

- A terrain edit is a command graph of the existing `command` kind, not a new `game.command` kind; a game kind comes with the Node runner (346), when rules run per tick.
- Edits are kept per 16 m cell and V1 reads them all. Streaming (360d) reads only the cells in view.
- Undo covers world definitions only; digging is play and is not an op.
- Play walks on a 1 m grid rather than a Recast navigation mesh, and moves the character in the browser. Recast comes with height levels; the server takes movement over later.
- The moons are drawn in a corner of the view rather than in the sky, since the camera looks down. Bloom is left out until it is needed.
- V2's pack trusts the browser's reckoning of what a dig takes or a fill needs, bounded by the brush's volume. The server reckons it itself once the generator runs on the server (346).
- Asteroids are generated from the world's seed, not placed one by one; bodies as their own definitions come with 361a.
- People stand still; schedules and routines come later. Editing dialogues in Forge comes with the dialogue editor.
- Travel through a door reads the other area in the browser and shows it as it was read; the server holds the player's area when play moves to the server.
- A fight runs in the browser and nothing of it is stored. The Node runner (346) takes it to the server, with the same `Combat` rules. Skills are fixed at the start, but for what steps teach, until there is a character sheet.
- V3's pilot's browser decides where the ship is and the server keeps what it sends (one pilot at a time); the Node runner (346) takes the flight model to the server. Blocks are placed from the design for free; costing them from the pack comes with crafting (363).
- A night of holding a house runs in the browser on a fixed timeline, nothing of it stored. One house only.
- V4's power is counted in the pilot's browser and stored as one charge; a power network per grid (367a) replaces it. Refining is one run per command rather than a queue that works over time (368c). The block indices of a design's hold and refinery are written in the two blueprints, as the block counts are in `cmd-game-startShip`.
- V5 trusts the pilot's window to say what a crash broke, as it trusts where the ship is; the Node runner (346) decides it on the server. A block is whole or broken, with no integrity in between (366a), and a ship never splits in two (366d). Repair costs nothing until crafting (363, 368).
