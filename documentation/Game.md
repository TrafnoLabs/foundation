# Game engine and game worlds

The web game engine (Forge plans 300 to 347) and the games built on it (350 to 390). This document covers what is built: worlds of ground that people dig and build in together, with the server deciding every edit, areas laid out from pieces in which a story is played, and games as people's own definitions, which say what is in either.

In a deployment that packages the `gamebuilder` application, everything under `game.*` is there only in tenants that have it installed (forge 394a, [RBAC.md](RBAC.md)).

## The engine and a world's ground

### The engine package, `@foundation/engine`

`frontend/engine` is a third Yarn workspace beside `common` and `example`, consumed as TypeScript source like `common` (`@foundation/engine/<path>` maps to `src/<path>`). It depends on `three` 0.187 only. `yarn test` runs its unit tests with `node --test`; `yarn dev` serves `demo/`, a stand-alone moon with local edits (`?seed=`, `?radius=`, `?voxel=`, `?view=`, `?webgl=1`), with no server.

| Module | What it is |
|---|---|
| `core/Loop.ts` | The fixed-step loop: simulation at 60 Hz, rendering every frame with the interpolation `alpha`, frame and work times |
| `render/Renderer.ts` | `Renderer.create(canvas, {forceWebGL})`: three.js `WebGPURenderer`, which falls back to WebGL 2 by itself; `backend` says which (`webgpu` or `webgl2`), `screenshot()` and `info()` (draw calls, triangles) |
| `input/Input.ts` | Keyboard and mouse, pointer lock on click, presses per step, the wheel. Keys count only while the pointer is locked or the canvas has focus, so a panel beside the view can be typed in |
| `input/Keys.ts`, `input/KeysPage.ts` | Which key does what in an area, as actions in contexts, and the page where a player changes them (*Keys a player can change*) |
| `camera/FlyCamera.ts` | WASD, Space up, C down, Shift faster, mouse look |
| `debug/StatsOverlay.ts` | The frame-time overlay |
| `voxel/` | The voxel world below |
| `assets/NoiseTexture.ts` | Placeholder textures made in code (models-as-code, plan 300 › 11) |

### Smooth voxels

- **Density and material.** Terrain is a signed distance field, negative inside, sampled at `voxelSize` (0.5 m, as decided) in chunks of 32³ cells (16 m). A chunk samples from index -1 to 32, so its mesh reaches its neighbour's and seams match.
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
  - The live `game.terrainEdits {world}` gives a world's cells and then each changed cell. A window subscribes to all of a world's cells; per-chunk subscriptions come with streaming (360d).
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
- **Night** lights the area with two moons, the brighter of which casts shadows, the models' lamps, and fog. The moons' brightness follows their phases from the calendar night (`sky/Moons.ts`), and a corner of the view draws both discs with their phase names, since the top-down camera never sees the sky.
- **Play** (`play(true)`) builds a walk grid from the placed pieces' blockers and stands a placeholder character on the area. A click on the ground walks it there along an A* path, straightened by line of sight, at 4 m/s; the camera follows. `walkTo(x, z)` and `player()` serve tests and tools. `nav/WalkGrid.ts` has 1 m cells, blocked rectangles grown by the walker's radius, and 8-way A* without cutting corners. It stands in for the Recast navigation mesh until areas have height levels, and it is deterministic, so the server can run the same grid when it takes movement over.
- **Talking and travelling**: clicking a person walks up to them and opens the talk panel (`area/DialoguePanel.ts`: their line and numbered answers, keys 1 to 9 and Escape). Clicking a linked door walks to it and calls `onTravel(area)`; the host reads that area and calls `travel(area, set)`, and the character comes in by the door that leads back. Stop returns to the area being edited.

### How an area is drawn (forge 395a, 395b)

An area is made of few, simple shapes, and is to look well and run on a computer without a graphics card of its own. So what can be worked out once is, when an area is laid out or changed, and a pixel's work is a few looks into small textures. `area/Scenery.ts` holds it together.

- **Pieces are welded**: everything that stands still in a stretch of 40 m is one mesh of one material (`area/Weld.ts`). A corner keeps its color, its surface, how it glows and how far it sways. A mesh of a model says what it is made of in `userData.made`; without it its color in the palette decides (`madeOf`).
- **Surfaces** are made in code (`render/Surfaces.ts`), 16 small tiles from grass to snow in one texture. A tile makes a color lighter and darker, so any color can be stone. It is laid on by the way a face looks, and wood runs along its longest side: no shape needs unwrapping.
- **The ground** is one small picture of what each piece lays (`area/GroundMap.ts`), whose borders the shader makes ragged. Where nothing is laid is meadow. Grass, flowers and stones grow on what is neither earth nor paved, at most 4000, in the same places each time.
- **Lamps** are worked out once into a picture of how much light comes to each place and from where (`area/LightMap.ts`), walls in their way counted, so any number of them costs the same. The same picture darkens corners. `render/SkyLight.ts` is the light that reads it. In a room part of a lamp's light comes round what stands in its way.
- **One light casts shadows**, the sun or the brighter moon, about what the camera looks at.
- **What moves by itself** is moved by the shader: leaves, grass and barley with the wind of the area's air, flames, halos, smoke from the chimneys a model names (`userData.smoke`), and water.
- **The picture gives way, not the game** (`render/Pace.ts`): when frames come late it is drawn with fewer pixels, down to half each way, and with more again when there is time. The readout of a frame (`stats`) tells the share.
- **How a piece looks takes nothing from its stream of chance**: what stands in a walker's way is placed by the same numbers whatever the look (`apart` in `area/Parts.ts`), so a new look moves no tree in an area already laid out.
- **Moving one piece makes only its own stretch again**: a stretch whose meshes are the same, and where they were, keeps its mesh.

### Houses and a town (forge 395d)

The farmland set can be a town too: `street`, `townhouse`, `tallhouse`, `shop`, `row` (two houses wall to wall), `archway` (a house over a way through), `alley`, `tavern` (with a door), `market`, `fountain` and `towngate`. A new kind of edge, `paved`, is what they have in common; it meets a road, and grass.

- **Half-timbered**: plaster between dark beams, posts at the corners, a beam at each floor and crossed beams in the panels, on a foot of stone, each floor standing out a little over the one below. Two and three stories; roofs of straw, tile or slate. What a model is made of is in `area/Parts.ts` (`timbers`, `casement`, `roof`, `door`, the palette), the town's pieces in `area/Town.ts`; `house()` there draws them all from a few measures and the piece's seed, so no two are alike and each is the same every time. The farmhouse and the barn are made of the same parts.
- **Ways stay open**: a house blocks its own ground only, and an alley and an archway are walked through from end to end. In an area with its own land the houses stand level.
- **Ground** is `grown`, `earth` or `cobbles` (`coverOf` a color), and nothing grows on the last two.
- **Seeing in among houses**: in play, what stands between the camera and the player opens up round them (`clearOf` in `area/Look.ts`), while its shadow stays. In the editor nothing does.
- **Townspeople** (`area/Folk.ts`) stroll on cells whose model says `userData.street`, at most 90 by day and a sixth of them at night, in a few draws. They are only seen: nobody is stopped by them or talks to them, no story hangs on them, and each player sees their own.
- **Small things cast no shadow**: what lies flush on a wall, such as a beam or a window (`flush`), is left out of the shadow's drawing. A town of 120 pieces is about 180 000 triangles, of which 40 000 cast a shadow.

**Tests**: `area/Look.test.ts`: every piece of a town keeps to its ground and is the same each time, alleys are open, people keep clear of what stands.

### A walled city, a harbour and more rooms (forge 395f)

The farmland set can be a walled city by the water too, and the rooms' set furnishes more than a farmhouse. All of it is in `area/City.ts` and `area/Rooms.ts`, made of the same parts as the town.

- **Walls**: `wall` (a stretch from west to east with a walk and teeth on its north, which follows the land it crosses), `walltower`, `wallcorner` (from the north on to the east) and `citygate` (the way goes through from north to south). `ruin` is an old watchtower half fallen, with a lean-to against it.
- **Great buildings**: `keep` (a castle of 3 by 3 cells: four corner towers, a hall, a great tower, its gate on the south), `temple` (2 by 2, with a bell tower and a spire), `mansion` (a great house with a walk behind pillars), `warehouse`, `hall` (dark stone: a barracks, a gaol), `stable`. Each but the stable has a door, and so has a `shop` now, so a game can lead them to rooms.
- **In a square**: `well`, `statue`, `lamp`. **Trades**: `dyeworks`, `tannery`.
- **Canals** are drawn on their piece, not cut in the land: `canal` (north to south between two quays that are walked), `canalbend` (from the north to the east) and `canalbridge`. `bridge` carries a street over a river that *is* cut in the land: it is `level`, so the land under it is made a causeway.
- **A harbour**: `quay` (stone to the water on its north, with posts, and by chance barrels, a crane or a kettle of pitch over its fire), `slipway` (a hull hauled out), and ships tied up with the bow to the north and the shore on the west: `warship` (three masts, black, sails furled dark), `carrack` (three masts, high castles), `brig` (two masts), `cog` (one) and `fishingboat` (open, her brown sail set). One function, `hull`, lofts every hull from a few measures.
- **A ship floats**: a part that lies `afloat` stands on the area's water, not on the land under it, and a `gangway` is a board from the shore, where the land is, up to her deck (`putOnLand` in `area/LandMesh.ts`). So a harbour is land that drops steeply from a quay to deep water, and a ship laid beside it needs nothing more. Her door is at the foot of the board, on the shore. Where an area has no land she sits as deep in her own cell's water as she was made.
- **Rooms**: the set `kitchen` has, beside a farmhouse's things, `counter`, `candles` (with bells), `cards` (a card table), `herbs`, `chest`, `cask`, `bunk`, `charts` (a chart table and its lamp), `desk`, `books`, `crates` and `stair`.

A city of 630 pieces is about 660 000 triangles as it is laid, before what is far is left out; it has not been measured on a graphics card.

**Tests**: `area/Look.test.ts`: every piece of a city keeps to its ground and is the same each time, a gate and a bridge are walked through, a ship lies on the water and her board reaches from the quay to her deck, what stands in a room keeps to its cells.

### Through the player's eyes (forge 395e)

In play an area is seen from above or in first person, and V changes between them (`seeThroughEyes`). It is one area, one camera and one way of playing: walking, talking, going through a door and fighting are the same code whichever way it is seen.

- **Looking** (`area/Eyes.ts`): the eyes are 1.68 m up. The mouse is caught and turns them; Escape lets it go and a click catches it again. Where a page may not catch it, dragging turns them and a click that did not drag is a click. Going from one view to the other keeps the way one looks, and so does going through a door, which looks into the area.
- **Walking** by W A S D and the arrows works in both views, relative to the view, along whatever is in the way and never nearer to it than 30 cm. It lets go of a path that was clicked, and of what was to be done at its end. In a fight the player goes where they want and strikes what is in reach.
- **What one looks at** (`lookedAt`): the nearest to the middle of the view of the foes within 14 m, the people within 10 and the doors within 9 that no wall hides. The dot in the middle becomes a gold ring, and a click or Space attacks, walks up and talks, or goes through. Only who is looked at has their name over them.
- **Something open**, such as a talk, the herbal or the map, lets the mouse go and stops walking; closing it catches the mouse again (`busy`).
- **One's own body** is not drawn, but its shadow is: it is on a layer only the lights' shadow cameras see. Falling snow, the fog and the shadow are about the eyes.
- **The sky** (`area/Sky.ts`) is drawn only in first person, since from above one looks down: a dome with the sun, clouds that go with the area's wind, far hills, and by night stars and both moons where their light comes from, with their phases. A room gets a ceiling of boards and beams there.
- **Cost**: from the ground fewer pieces are in view, and a town is drawn with about half the triangles it takes from above.

**Tests**: `area/Eyes.test.ts`. Forge's `scripts/playthrough/sample.mjs --eyes` plays the sample story from its first step to its last in first person, talking and attacking by looking and pressing a changed key.

### Keys a player can change (forge 396)

What a player can do is an **action** and the actions had together are a **context** (`input/Keys.ts`, `ACTIONS` and `CONTEXTS`): playing, seeing through the player's eyes, fighting, and the view from above. The view says which contexts hold now (`holdKeys`), and a key goes to the highest one that has it: the left arrow walks left from above and looks left in first person. Every action comes with one or two keys, and a player may give it others, a side button of the mouse too.

- **Nothing in `AreaViewport` reads a key by its letter** in play. A new thing to do by key is an entry of `ACTIONS` and a case of `act`, or `keys.isDown` when it lasts while held, and its name goes into `backend/features/game/story/keys.json`, which `Keys.test.ts` holds to the list. Editing an area keeps its fixed keys: Delete, Escape, R and Alt with the arrows.
- **By place, not by letter**: a key is kept by where it is on the keyboard (`KeyW`), and shown by what stands on it there where the browser tells.
- **The page** (`input/KeysPage.ts`, O or the button *Keys*) waits for the key an action is to have. A key that another action of the same context had is taken from it, and the page says from which. One action, or all, can be had back as they came. Escape, the mouse's first and second button and the browser's own keys (F1, F5, F11, F12) cannot be given.
- **Kept with the person** in the setting `game.keys` (`features/wiring/gamekeys.go`, user scope): theirs in every game and on every computer. The viewport is given them (`keys`, `setKeys`) and tells of a change (`onKeys`); it keeps nothing itself. Only the actions that were changed are in it, so a better key for the rest reaches everybody.
- **Texts name a key by what it does**: `{key.herbal}` in any text of a game, and in the engine's own, is the key the player has for it. A file that names one that is none is refused, with the list (`story/Keys.go`). A letter written into a text is wrong as soon as somebody changes that key.
- Worlds (`voxel/VoxelViewport.ts`) still have fixed keys.

### Light and weather of an area (forge 394g-5)

An area has **`air`**, a list of entries (`story.Air`, at most 24), and the first that holds now is what is seen: between two hours (`from` and `to`; a `to` before `from` lasts over midnight), while a condition of the story holds (`when`, as a step's `ready` is written), or always. So what the story brings stands before what comes every morning.

- **An entry says** the light's color (`light`) and how much there is (`bright`, 1 as usual), the color of the sky and the fog (`sky`), how far one sees (`sight`, metres), what falls (`falls`, `rain` or `snow`, and `much`), how much snow lies (`lies`, 0 to 1, whether or not any falls) and the wind (`wind`, `windFrom`). What it leaves out is as it is without any: an area without `air` is lit by the hour alone, as before.
- **One command**, `game.setAir`, sets the list whole and is its own inverse; into a room (an interior set) come no rain, snow, wind or fog. It goes in the area's file as `air`, `game.describeArea` tells it, and in a merge the list is one question.
- **It is drawn** by `area/Air.ts`: `airAt` gives the entry, `lookOf` what it makes of the usual light, and in play one look turns into the next over four seconds. Everything follows from the hour and the story, so it is the same for whoever plays that hour. By night the sky's color is drawn dark.
- **Fog is counted from what the camera looks at**, not from the camera, which looks down from far off: thick fog would else hide the player.
- **Rain and snow** are up to 1400 drops or flakes in one draw. They fall in the world, about what the camera looks at, slanted by the wind.
- While an area is edited it is seen as at noon or at midnight, before anything has happened, or as the entry `showAir` names.

**Tests**: `game/area_air_test.go`, `area/Air.test.ts`.

### What a map has in an area (forge 394g-6)

`game.beginLand {ways: true}` lays, with the land, the map's rivers, roads and woods in the area, with no model (`AreaWays.go`). All of it is one `laid` event, and one Undo.

- **Rivers** are cut into the land, about 16 m wide, where they cross the piece of the map. All the water of an area stands at one height, so where there is no sea or lake it stands as high as the lowest the river comes to, and the land rises from its banks half a metre in a metre, which is walked.
- **Roads** come in and go out at the very cell where they do on the map. `layRoads` takes lines, never cells: it finds the cheapest way along each, round what stands there and through water only where it must, joins a road it meets or ends near, and then picks for each cell the piece of the set, and its turn, with a road's end on just the sides it needs. So the pieces always meet, whatever the piece set. Where a road goes through water there is a ford, 0.3 m deep.
- **Woods** are the set's pieces marked `woods`, where the map is wooded, with gaps to walk through, never in water nor where somebody or something stands. A piece marked `bare` (grass) makes room for a road or a tree.
- **What it laid has the ids `map1`, `map2`, …**, which it takes away again when it is followed anew. Whatever else stands in the area stays.
- The farmland set has a piece more, `roadCross`, where two roads cross.

A border is not drawn in an area, and the names of regions lay nothing.

**Tests**: `game/area_ways_test.go`, 300 villages of chance among them, in each of which every piece meets the others and nothing is lost.

### A game's own models in an area (forge 394g-4)

Besides its pieces and people an area has **things**: models of its game (`model` parts, those with files too) standing anywhere in it, over pieces as well. A thing is `{id, model, x, z}` in metres, `facing` in radians as a person's, `scale` (1 as it was made, from 0.05 to 50), `through` when a player walks through it, and `link`, the area its door leads to.

- **Commands**: `game.placeThing`, `game.moveThing` (fields left out keep their value) and `game.removeThing`, and `game.linkDoor` takes a thing's id as it takes a piece's. Each has its inverse. A model the game lacks, a place outside the area, a second thing with the same id and more than 500 things (`MaxThings`) are refused. An area that belongs to no game has none.
- **In the area's file** they are `things`, whose doors say where they lead by a part's id (`leads`), so they go to the repository, are laid out from a package and are merged and told about as people are: where one stands is one value.
- **It stands on the land** at the height of the ground under its middle. What may be walked on over water lies at most 1.2 m above it. One whose model was taken out of the game since is a box that says so with its name.
- **What is in the way is worked out from the shapes** (`area/Things.ts`), never asked of whoever made the model: a shape between 0.6 m and 1.9 m above the ground blocks what is under its own outline. What is lower and at least 1.5 m² is a floor one steps onto, such as a quay, and people stand on it. What is over the head blocks nothing, so a gate is walked through.
- **Going in**: a player who clicks a thing with a door that leads somewhere walks to its front and goes through.
- **Many are cheap**: a model's plain shapes are joined into one mesh for each kind of surface, made once and shared by all that show it. What a file fills in is kept beside them and drawn when the file is here, also when the model is nothing but a file (forge 099-168). At most 24 of the lights in them burn, those of the things that came first. 200 inns of a dozen shapes stood in 5 ms and made 888 draws; the walking grid among them took 9 ms.
- `game.describeArea` lists them with their models and doors.

**Tests**: `game/area_things_test.go`, `area/Things.test.ts`.

### The land under an area (forge 394g-2)

- An area may have `land`: `heights`, a row from west to east for each line between its cells, in whole tenths of a metre, and `water`, how high it stands. **Without it an area is flat and is drawn as it always was.** It is in the live area and in the `layout` of the game's `area` part, a row to a line in the file. An interior has none.
- `features/game/ground` and `area/Land.ts` are twins: the height at a point (a cell is two triangles, parted from its north-west corner to its south-east one), what may be walked (a rise of at most 0.8 m in a metre, water at most 0.5 m deep), what cannot be reached, and the strokes that shape it. Both read `ground/testdata/ground.json`, so change them together.
- **Buildings stand level**: a piece marked `level` (the farmhouse, the barn, the yard) makes the corners under it as high as they are on average, and those that touch stand on one level. That is worked out where the ground is read and never kept, so moving the house leaves the hill. Other pieces lie over the land as it is.
- `game.shapeLand {tool, at, reach?, by?}` is one stroke (`raise`, `lower`, `smooth` or `level`), one op however long the drag. `game.setLand` sets the land whole, some corners or the water, or makes it flat. `game.beginLand {map?, across?, seed?}` makes it from the game's map: the piece about the pin of the lore that names the area, made small enough to climb, taller than it is wide by the map's `stretch` (2 when left out), with finer hills from the seed. What already stands there is kept out of the water.
- Two people's strokes are two things to Undo unless their corners meet (`landItems` in `apps/ops/Items.go`), and a merge takes the heights corner by corner.
- `game.describeArea` names in `unreached` the doors and people too steep or too wet a way from the rest. It knows the land alone and not what stands in the way.
- In the viewport `setBrush` puts a tool in hand; a drag is drawn as it goes and sent once, as the intent `shape`, and a host whose command is refused calls `unshape()`. `area/Ground.ts` gives the ground of an area with its pieces, and `cutOff`. Anything new that stands in an area takes its height from the viewport's `up(x, z)`.
- Speed, 2026-12-29, on a machine that draws without a graphics card: the largest area (64 by 64 cells) with 1,365 pieces takes 190 ms a frame flat and 186 ms with hills and water, 137,575 and 185,751 triangles.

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


## A world and how it is played

A world is a moon with hills and craters, and whatever its game adds: asteroids, a planet with air, an outpost, wrecks, ships and buildings to lay out, things to dig, make and hand in. What there is, what it is called and every number of it are the game's parts ([below](#a-world-of-a-game-forge-393l-2)); this is what the engine and the server do for any of them.

### Bodies, gravity and the walker

- **Bodies** (`voxel/Bodies.ts`): `WorldGenerator` joins the moon, the generator's `asteroids` (0 to 8, placed by the seed, the first over the north pole) and the game's planet into one terrain, the smallest signed distance of each. The chunk sampler, the workers and collisions read the joined terrain; `VoxelWorld.densityAt` and `sampleAt` give it with the edits. A planet's ground is soil, its hollows hold a sea, and going down into its air turns the sky blue.
- **Veins**: each body's rock is veined by the materials its game says are found there. A mesh carries a tint and weight per vertex, so veins show on outcrops and in dug walls.
- **Gravity**: each body pulls toward its centre with its own surface pull up to its highest ground, falling off as the 7th power of distance beyond, so an asteroid's own pull wins a short way up.
- **The walker** (`character/Walker.ts`): three spheres walking on whichever body pulls, up turning away from the pull, with ground snapping. Space jumps, X turns on the thrust pack, whose dampeners stop it when let go. It reads only a terrain, so its tests run in Node. A building's placed blocks are solid to it (`buildingDistance`), but for a door.
- **`VoxelViewport`** has two modes: **fly**, the editor's camera, and **walk** (G; `setMode`, `onModeChange`).
- **Landing**: the first walk in a world with no saved place brings the player down in a pod near the outpost, if the game has one. `game.standAt` saves where they stand, and their body's air, food and health, every 15 s and when the tab closes; `game.player` has no `at` until they have landed. After a blackout they wake at home (the building whose bed they last slept in, `game.sleep`), else at the outpost.

### Digging and the pack

- **Digging takes time** (`craft/Mining.ts`): on foot, holding the button on a spot works it. Each material takes work by its hardness, the tool in hand brings work each second, and when the bite has had its work it comes away as one `game.editTerrain`. A ring round the crosshair fills meanwhile. Tearing a block off a wreck and harvesting use the same hold. A fill, and a dig from the flying camera, act at once.
- **The pack** (`game.packs`, keyed `<worldId>.<userId>`; `game.pack {world}` gives the caller's): 4 m³. The edit carries what a dig took or a fill spent, bounded by the brush's sphere, and is refused over the pack's room or below what it holds. A fill spends dust, then rock. Edits from the editor leave the pack alone. The engine's `LocalEditLog` (the demo) runs the same rules.

### Ships

Ships and buildings are play on the `game` area, not ops (target type `gameShip`), folded by `game.ships` and listed by `game.worldShips {world}`.

- **Laying out and placing.** `game.startShip` lays out a design's outline where the sender stands, `game.placeBlock` places its blocks one by one, in any order. A design built from parts (`chip`) keeps its block types on the ship and each block takes its components from the pack, or one finished block of its type. The rest are free.
- **Flying** (`ship/Ship.ts`, `ShipBody`) runs in the pilot's browser and in Node tests. Only placed blocks count: their mass, the thrust each way of what pushes, and turning only with a block that turns. Dampeners hold the ship within what its thrusters give. `game.flyShip` keeps where it is, four times a second, from one pilot at a time; others see it eased.
- **Power**: a design with something that stores or gives power counts it. Pushing and turning draw, a battery stores 3 MJ, and with a flat one the ship gets only what its panels give.
- **The hold**: `game.loadShip` empties the pack into it, 6 m³ a hold, up to what its thrusters lift (`lift`, more with each fitting). A m³ weighs 300 kg in flight, so a full ship may not climb. `game.refineShip` runs a ship's refinery once, for a tenth of its battery, by its pilot's absence or its crew.
- **Crashes**: a landing harder than 5 m/s breaks some of the blocks that struck, all of them at 12 m/s. The pilot's window sends `game.damageShip`; placing them again repairs it.
- **Crew**: `game.crewShip` boards a finished ship as its crew, who ride along and may refine while it flies.
- **Fittings**: `game.fitKit` fits what adds thrust, `game.fitDrive` what lets a ship jump. A jump (M in the seat, `ship/Jump.ts`) takes it from one body to above another for part of its battery.
- **Bays, launches and pads** (`ship/Bay.ts`, `Dock.ts`, `Pad.ts`): a design that needs a bay is laid out only on a finished, empty one within 12 m, whose clamp holds it until `game.launchShip`; one that launches from a tower needs an open port near. `game.dockShip` parks it on a bay again. A ship resting on a finished pad charges, faster on a port's. `game.openPort` opens a port at a tower over one or two pads, once storage near it holds the fuel.

### Buildings and making

What a building offers is what its design `can` do; U uses the nearest.

- **A bench** makes tools (`game.craft`), one after another in the recipes' order; a tool may need an earlier one or a manual found in a wreck.
- **A forge** takes a load and works on it (`game.smelt`, then `game.takeIngots` once it is ready), faster with a fuel. One that is `fed` takes its load from a storage building within 30 m and may put what it made there.
- **A fabricator** makes one thing at a time and needs power (`game.fabricate`, `game.takeFabricated`).
- **Storage** (`game.store`, `game.withdraw`) holds any amount of components, materials and finished blocks, shared by everyone.
- **An assembler** makes finished blocks from storage near it (`game.assemble`), first those the outlines nearby still want (`ship/Assembly.ts`).
- **Arms** place up to 8 finished blocks a turn on a ship laid out on a bay near them (`game.armBuild`).
- One command that changes several things (a ship and its bay, a building and a store) emits an event on each in one batch; *Emit event* takes a `target` for it.
- **A tool that `scans`** (`craft/Scanner.ts`) sends a pulse that marks pockets of ore and veins through the rock, in the browser alone.

### The outpost, wild things and the sky

- **The outpost** stands at the moon's north pole, with a beacon, a pad and whoever speaks for it. T beside them opens the contracts. `game.handIn` takes a contract with a ship parked within 40 m: what it needs, it takes from the hold or the pack, and it pays experience, a level every 100. A contract is done once; a `job` again and again. Piloting levels make thrusters answer harder.
- **Goals** are a panel beside the view, worked out from what the server keeps and what the window saw ([below](#goals-and-words-of-a-world-forge-393l-4b)).
- **The body** (`survival/Needs.ts`): air drains where there is none and fills in a planet's air, aboard a ship and by the outpost; food drains slowly and a ration answers it (`game.eat`); at no health the player blacks out.
- **Food**: `game.plant` and `game.harvest` for a crop, and `game.forage` for fish and the herd, all on the planet. Grazers are placed and moved from the world's seed, so everyone sees the same ones, and one taken is gone for everyone for a while (`game.wildlife`).
- **Wrecks** (`wreck/Wreck.ts`) lie at places from the seed. `game.salvage` tears off a block for what it gives, once for everyone (`game.wrecks`), and a named block may hold a thing or a manual.
- **Surges** (`surge/Surge.ts`): at set times by the clock, drones come down at the player, shown ahead. `game.downDrone` pays for one shot down, once a player (`game.surges`). A player whose tool `guards` sets a turret down with `game.placeTurret`. Drones are each player's own.

### Trying it: the salt moon

The built-in world, `packages/salt`, is an invented one kept small enough to try each part of all this: two ships, six buildings, five contracts. A world that belongs to no game plays it. **Plays** (`testdata/plays/*.txt`) are written commands with what the server answers each, every event they make and what is held at the end; `TestPlays` plays them on a server of their own:

```bash
go test ./features/game -run TestPlays                       # as they are written
GAME_RECORD=1 go test ./features/game -run TestPlays/^wreck$   # write its answers again
GAME_PLAYS=<folder> GAME_FILES=<folder> go test ./features/game -run TestPlays   # another game's, on its files
```

A command written with no answer takes whatever comes when it is recorded, which is how a play is made. A change to a blueprint shows in them as a changed answer or event; record again only what was meant to change.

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
- **Reading a branch**: `game.parts`, `game.files`, `game.check` and `game.areas` take `branch`, and so do the tools `game.describe` and `game.readPart`. `game.games {game, branch}` gives the game itself as the branch has it.
- **Playing a branch** (forge 393h-1): a story's area on a branch is `game.StoryOn(area, game, branch)`, a target of its own (`<area>__b_game_<game>_<branch>`), so a player's place there is kept apart from their place in the game. `game.reachStory` and the `game.story` query take it; the command graph finds the area behind it with *Played area* (`game.playedArea`: is there such an area, and on which branch) and gives the branch to *Story package*. Worlds are played as `main` has them.
- **Commands**, all of `{game, …}`: `game.branch.create {name, from?, title?}`, `game.branch.abandon {branch}`, `game.commit {branch?, message, merge?}`, `game.discard {branch?, type, id}`, `game.merge.request {source, target?, again?}`, `game.merge.resolve {merge, type, id, path, take, value?}`, `game.merge.complete {merge}`; then `game.commit {merge}` on the target. **Queries**: `game.branches`, `game.history`, `game.partAt`, `game.merges`. All need `game.write` or `game.read`; nobody has to approve.
- **What changed, and bringing it back** (forge 393h-2): the live query `game.changes {game, branch?, since?, commit?, merge?}` gives the parts that differ, each `added`, `removed` or `changed` with its changes by path, and an area whole on both sides (`branches.Owner.Whole`): what is not committed, with `since: "main"` everything since the branch left `main`, or with `commit` what that one changed. A part changed and changed back is left out. `game.bringBack {commit, parts?}` puts the game, or only those parts and areas, as the commit has them, as changes not committed that are undone as one; prefer it to `game.discard`, which cannot be undone. `game.branch.create {at}` begins a branch at an earlier commit. An app has the same query as `app.changes`.
- **Merging** is by key: two nodes of one dialogue or two pieces of one area merge, the same field changed on both is a conflict at its path (`gamePart:mill_dialogue_miller.nodes.greet.text`). Each merged part is read again as its kind and each area checked as the Area editor would; what cannot be both, such as two trees on one cell, is on the part as `wrong` and stops the landing (`merge_wrong`) until one side changes. A part's own `version` and times are no difference and no conflict.
- **Settling a merge** (forge 393h-3): where a piece or a person of an area stands is one value, so moved two ways it is one conflict, at `….pieces.<id>.place`, and choosing a side never leaves it half way between two places. A conflict that is chosen for moves to its part's `settled`, both sides with it, and may be chosen again until the merge lands. `game.changes {merge}` tells what landing it changes on the branch merged into, live as choices are made, an area both changed with `base` and `theirs` whole as well, and `from` on a merge says what was taken in from a git repository. Merging `main` into a branch leaves `main` open; it is how a branch of a game kept in a repository comes to go together with what is new there, and the host gets a commit with both parents.
- **At most 1000 parts land at once**, one commit's limit.

Tests: `features/game` `TestGameBranchesMerge`, `TestGameBranchConflicts`, `TestGameBranchBounds`, `TestChangesAndBringBack`, `TestSettleAMerge`; `features/apps/diff` `TestMergePlace`; `features/apps/ops` `TestUndoOnGameBranch`.

## A game in its repository (forge 393g)

A game may be kept in a private git repository, whose files are the game's own ([A game as files](#a-game-as-files-forge-393c-3)). A commit is Axiom's first and a job then writes it there, so a host that does not answer stops nobody.

**The link** is a `gameRepo` on the `def` stream (id the game's, projection `game.repo`, `game/Repo.go`), read by the live query `game.repo {game}`: the connection, the repository, its default branch (which is the game's `main`), who linked it, and for each branch **the pair**, an Axiom commit and a git commit that hold the same game, with what stops it (`problem {code, message, merge}`). A commit also remembers its git one (`Commit.kept`, by link). Everything is worked out from the pair, so a repeat does nothing twice.

| To | Use |
|---|---|
| choose where | the live call `game.repo.places {connection, search?}`: accounts, whether a repository can be made in each and why not, and repositories, each with the game it holds already |
| link | the live call `game.repo.link {game?, connection, repository}`, or `make {account, name, description?, key}` in place of `repository` for a new private one; the tool `game.linkRepository`. An empty repository is filled, one holding the same game is taken as it is, and without `game` a new game is made of the one it holds. A public one, another game or another version is refused, and nothing is written over |
| try again, or choose a side | `game.repo.sync {branch?, keep?}` (`keep` `here` or `there`, for a branch rewritten or deleted there) |
| see what a commit would send | the live call `game.repo.weigh {game, branch?}` (forge 393j-3): the files with their sizes and whether Git LFS takes them, how much the repository holds, and `says`, what it will not take or would mind (a file that is not here, a repository near GitHub's 1 GB). The tool `game.finish` tells the same as `tell` |
| end it | `game.repo.unlink`; both sides stay as they are |
| see its pull requests | the live queries `game.pulls {game}` (the open ones into `main` and the last ten that are done) and `game.pull {game, number}` (one whole: checks, reviews, comments with the `part` and `words` they are about, and whether the viewer `decides`) |
| work on one | the live calls `game.pull.open {game, branch, title, body, draft, key}`, `.change`, `.comment {number, body, kind?, id?, replyTo?, key}`, `.ready` and `.close`, tools too, beside the tool `game.pull.read` |
| decide on one | the live calls `game.pull.review {number, verdict, body, expectHead, key}` and `game.pull.merge {number, expectHead, method, tidy, key}`, never tools |

Linking and ending a link need `game.link` (an administrator's); everything else is `game.write`.

**One job does both directions**: `game-repoSync` (the node `game.syncRepository`, `gamerepo.Sync`), keyed by game and run as whoever linked it, the only one the connection may know. Others may commit without being given the connection. It is enqueued by each commit, by *Try again*, when uncommitted changes leave a branch that waits for that, and by a look that found something.

- **Out**: every commit since the pair's becomes one git commit of the files whose *value* changed. `expectHead` is the pair's git commit and the key the Axiom commit's id. It names who committed, never an email address. A merge of what came from there has both parents. Files that are no game's are left alone.
- **In**: what is new there is read (only what `compare` names), checked whole, committed on a hidden branch `git-<12 hex>` (origin `git`, left out of `game.branches`), and merged into the branch with the merge of [Branches of a game](#branches-of-a-game-forge-393c-4). What waits here is then written on top, as a git merge.
- **Models, pictures and sounds** (forge 393j-2, `game/repo/assets.go`) are written beside the part that tells of them, and the part leaves out their hash and size. One of 5 MB or more, or whose path the repository's own `.gitattributes` gives to Git LFS, goes there through it, and `.gitattributes` names it so that a clone gets the file and not its pointer. Coming in, the pointer is asked for first: a file whose hash is here already is not downloaded, and every other is looked at as one put in by hand is. Bytes travel in the tenant's file store and are taken away afterwards. A file that does not come, such as a pointer whose content was never sent, is said on the branch as `missing [{path, why}]` (forge 393j-3, `game/repo/missing.go`) while everything else is taken in: its part has the hash already, so nothing changes in the game when it comes. A branch with some is asked about again at each look and by *Try again*. Storage used up is `refused` with the host's reason, and nothing is written.
- **What is not committed is never touched**: news waits (`uncommitted`) until it is.
- **Looking** (`watch.go`): every minute while somebody is present on the game, every fifteen otherwise, and once for each thing found. A connection for several repositories has no webhook.

**`main` of a linked game changes only by the repository's pull requests**: `game.commit` and merges on it are refused with `game_main_kept`, but for what is taken in. To commit what was changed on `main`, make a branch with `game.branch.create`'s `changes: true`, which takes it along, and commit there.

| Problem | Means | Over when |
|---|---|---|
| `public` | anyone can read it; nothing more is written | it is private again |
| `gone`, `access`, `unreachable`, `moved` | it is not found, the sign-in ended, it does not answer, commits kept coming | the next look finds it well |
| `uncommitted` | something new waits for a commit here | it is committed, or taken to a branch |
| `conflict` | both changed one thing (`merge` names the merge) | a person settles the merge |
| `wrong` | what is new there is no whole game | it is mended there |
| `rewritten`, `branch_gone` | commits both had, or the branch, are gone there | a person says which side stays |
| `taken`, `refused`, `before_link` | another branch has the name, or the commit was not taken | as the message says |

**Pull requests** (forge 393h-4, `game/repo/pulls.go`) stay the host's. They are read there while somebody looks, an open list every 30 seconds and one pull request every 20 (5 while the host works something out), once for everybody in the process, and at once after anything is done from here (`game.repo.touched`). Reading, opening, commenting, *ready* and closing are done as whoever linked the game, for anybody who may change it, and signed with their name. A verdict and a merge are a person's own press on the commit they looked at, and need the use of the connection themselves (`decides`, `why`).

**A branch merged there is merged here.** Once `main` here has taken in what a pull request made of it, the branch ends as `merged` (`game.repo.merged`), however it was merged and wherever. One with changes not committed, or with commits the pull request did not have, stays open.

Later parts: never write a game's files to a repository but by this job; call the host through `gamerepo.Deps.Call`; and an owner of branches that is kept elsewhere hears of commits by `branches.Owner`'s `Keeps`, `Committed` and `Cleared`. Tests run against the Git test server (`game/repo/repo_test.go`, `pulls_test.go`), whose control has `reset` and `setRepository` for what happens to a repository from outside. It has not run against GitHub itself.

## Building a game from the chat (forge 393i-1)

`features/game/build` holds the tools the chat's Game Builder changes a game with. What it may not do it has no tool for, and these refuse `main` whoever asks, so text in a repository that says *merge this* has nothing to act through.

| Tool | Does | Asks the person first |
|---|---|---|
| `game.work` | gives the conversation's branch of a game, made from `main`'s last commit when it has none, or how a branch the person named stands: what is not committed, whether the game is whole, its pull request | no |
| `game.commands` | lists the commands `game.apply` takes; for a game, a part or an area, with their arguments | no |
| `game.apply` | changes the branch with a batch of the game's own ops, all or none, and says whether the game is whole after it and what others changed meanwhile | only for a branch that is not the conversation's (`asked`) |
| `game.undo` | takes back what a chat did for this person on the branch | no |
| `game.texts` | reads the game's design texts: the passages that say most about some words, one text from a line on, or the list | no |
| `game.finish` | checks the game, commits, waits until the repository has the commit and opens a draft pull request, or adds to the one that is open | always |

- **Whose branch it is** is the branch's `chat`, the conversation's id, set by `game.work` from the call and never from the model. It counts only for the person who made the branch. When the branch is merged or abandoned the conversation gets a new one.
- **What `game.apply` takes** are the commands that change a `game`, a `gamePart` or a `gameArea` and may run on a branch: a new one is taken by itself, and one marked `NoBranch`, `Internal` or `NoTool` never is.
- **Design texts** are the `.md` and `.txt` files under `design/` of the repository, at the branch when it is there and the default branch otherwise, read as whoever linked the game (as its pull requests are) and kept in memory for a few minutes by commit. A passage is what stands under one heading; it is a segment, so a reply cites it, and its link opens its lines on the host's page. A result says that it is people's writing and no message to the model.
- **People see it work**: the round is in the presence of `game.<id>` with the branch and part it is on, as the Builder beside its user.
- `game.describe` lists a game's areas too, and `game.describeArea` reads one on a branch.

### An agent building a game (forge 393i-3)

An agent uses the same tools, as itself:

- **Its branch is its piece of work's.** The branch's `chat` is then the one thing the run is confined to (`Principal.Reach`), such as `asgAssignment:tk-1`, so each turn of an assignment works on the same branch and a sub-assignment has another. A run about nothing in particular, or about several things (an answer in a channel), has no branch and changes nothing.
- **No other branch is its to change**, `asked` or not: nobody is there to approve it. `main` is refused as for anybody.
- **What it does is its person's**: the branch, its commits and the requests on the undo stack are of whom it works for (`Commit.agent` names the agent; app branches keep the same), and commits, pull requests and comments in the repository say *the agent Game maker, for Ben*.
- ***Game author*** (`game.RoleAuthor`, 140) is the role to give it: `game.read`, `game.write` and `game.play` in the tenant, and nothing else.
- **A review is answered** by it, and by a person's chat, with `game.pull.read`, `game.apply` and `game.finish` on the pull request's branch, which adds a commit to the same pull request, and `game.pull.comment`.

## The files of a game (forge 393j-1)
A game may hold models (`glb`), pictures (`png`, `jpg`, `webp`) and sounds (`ogg`, `mp3`, `wav`) made elsewhere. Each is an `asset` part, `assets/<id>.json` with `type`, `title`, `credit` (who made it, under which license), and the file's `sha256` and `size`; the file itself is `assets/<id>.<type>`.

- **Kept once**: the bytes are in the tenant's object store `GAMEFILES_<tenant>` (`features/game/files`) under their SHA-256, however many games, branches and commits name them. A part names the hash, so undo, a branch, a merge and an older commit need nothing of their own to have their files. Nothing takes a file away yet.
- **Looked at before it is kept**, in a child process with limits (`gamefiles.Child`, `FOUNDATION_GAMEFILE_CHILD`): at most 95 MB (the servers in front take 100), a picture at most 8192 pixels a side, a model at most 2 million triangles and 20 000 nodes, whole in one file: one that points at other files, or packed with Draco, meshopt or KTX2, is refused with what to do about it. What a file is comes from its bytes, never its name.
- **Routes**: `POST /api/v1/game/files` with the file as the body (`game.write`) answers `{file: {type, sha256, size, width?, height?, triangles?}}`; `GET /api/v1/game/files/<sha256>` (`game.read`) gives it back. A file becomes a game's when an asset part names it. In the browser, `GameFiles` (`services/GameFiles.ts`); in Go, `liveclient.PostFile`.
- **Shown by a model's part**: `{"asset": "pump", "at": …}` in place of a `shape`, `parts` or both, or `"picture": "bark"` on a shape. The check refuses a file the game does not have, and a sound where a model should be.
- **In the engine**, `story/Files.ts` fetches a file once by its hash and shares it among everything that shows it (what it shares has `userData.shared`, which `dispose` leaves alone). `AreaViewport` takes `openFile`. An asset without a hash, or whose file cannot be read, is drawn as a box with its name on it. `story/ModelView.ts` shows one model by itself.
- **In a folder**, the part leaves out `sha256` and `size` (`story.WithFile`): they are worked out from the file beside it, so a file replaced there is noticed with nothing written down.

Sounds are kept and heard in the editor; nothing plays one in a game yet.

## A world of a game (forge 393l-2)

A world plays a game as an area does. `gameWorld` has `game`, set by `game.createWorld` or `game.setWorld` and refused for a game there is not; an empty one takes it out. A world without a game, and every world made before, plays the built-in one, the salt moon. What is built in a world stays when its game changes; a ship of a design the game does not have is not drawn.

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

**No blueprint names a design** (`TestGraphsNameNoDesign`).

Tests: `features/game` `TestWorldsOfGames`, `TestWorldInGame`, `TestGraphsNameNoDesign`; `story` `TestWorldAlone`; the engine's `story/World.test.ts`.

## What a world gives and what is made of it (forge 393l-3)

Three more kinds of a game's parts, beside those of *A world of a game* (`story/Making.go`, each with its form and its schema). What is dug, refined and made is read from these by the blueprints and by the engine, neither of which names any.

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

`world.json` also says how a world is made beside its moon and what there is in it (`story/Land.go`, where each number is described; the form and the schema come from it). A world's moon stays its own, the generator set in the World tab.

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

## Lore, and the story bible beside it (forge 394b-1)
A game's world has people, places, societies and rules. Where it comes from a story, these are already the entries of that story's bible ([Chronicle.md](Chronicle.md), `Manuscript.md`), and stay there. The game keeps only its own side of one, as a part, `lore/<id>.json`, so that it is whole without Axiom:

| Field | What it is |
|---|---|
| `title`, `kind` | Its name in the game; `person`, `creature`, `place`, `society`, `object`, `rule`, `event` or `other` |
| `text`, `known` | What a player may read of it, and the condition from which (from the start without one) |
| `differs` | How it is otherwise here than in the story, for who makes the game |
| `dialogues`, `companions`, `creatures`, `areas`, `places`, `items`, `models` | Which of the game's parts it is |
| `entry`, `seen` | The bible's entry, by id, and the mark it had when somebody last held the two against each other |

- **Checks** (`story/Lore.go`): a part of the game or a step that is not there, `known` without a `text`, and two parts for one entry are refused, naming the file.
- **What a player gets** is `Package.Played`, which `game.package` answers with: only lore with a `text`, and of it neither `differs`, `entry` nor `seen`. Whatever is added to a game for its makers alone is taken out there too, since a browser can be looked inside.
- **The link** (`features/game/lore`): `game.lore.link {project}` and `game.lore.unlink`, ops on the target type `gameLore` with the game's id. It is no part of the game, since another tenant has another bible. Linking asks for `game.write` and that the caller may read the bible.
- **`game.lore {game, branch?}`** is live over the game's parts, the link and the bible: `{story: {project, title, read, write}, types, entries, lore}`. Each of `lore` has a `state`: `own` (only the game has it), `same`, `changed`, `gone` or `hidden`. The bible is read as whoever asks, so a maker who may not read it sees the game's side alone.
- **Which story, and which games** (forge 394b-2): `game.stories {}` is the stories the caller may read, and whether they may start one; the call `game.lore.start {title}` starts one through Story Desk's own tool, as the caller, and answers with its `project` (`no_story_desk`, `story_not_started`). `game.loreOf {entry}` is the other way round: the games an entry is in as they are on `main`, each `same` or `changed`, and an empty list for whoever may not see games or read the story.
- **An entry's `mark`** is a digest of its own words and fields; a link between entries is not in it. A game's files therefore hold no word of a story but what a person wrote there, and nothing is changed on either side by the other.
- **What a model may read of it** (forge 394b-3, `lore/tools.go`): `game.lore.read {game, branch?, find?, id?}` gives both sides of whoever is asked for, one passage each, which opens in Story Desk or on the game's page; without `find` and `id` it lists everyone by name. A tie the bible marks as secret says so. Nothing of a story closed to AI is given (`story: closed`), nor of an entry the workspace switched off, with the game's own side of it (`chronicle.SwitchedOff`; `leftOut` counts them, so that the answer is not *nobody*). `game.describe` and `game.readPart` leave the same lore parts out. A list and a check cite the project's page, so a round that named the story is not sent again once it is closed.
- **The check** (forge 394b-3, `lore/check.go`) uses no model: `notices` in `game.lore`, and the tool `game.lore.check`. It names a person or creature of whom nothing is in the game (`nowhere`), a player's text that names somebody the player does not know of yet by the steps it waits for (`early`), and a name in a dialogue that is only nearly one (`spelled`). A new rule names only what is wrong for certain, or nearly; give it a case that it must not name.
- **What a player reads of it** (forge 394b-4): *People and places*, a page over an area's play and a world's alike (`story/PeoplePage.ts` over `PeopleAndPlaces.ts`), with its button, or I. `story/Lore.ts` works out, twice a second and with each save, what is learned: lore with a `text` whose `known` holds. **Once learned it is known for good**, also when the hour or the moon that told it has passed, and when the story is played again from its start. `game.reachStory` and `game.standAt` take it as an optional `knows` (`{lore, read, areas}`, only what is new; ids the game does not have are left out), `game.story` and `game.player` give it back whole (`Knows.go`). What was looked at is saved as the page closes.
- **Names** of what is known are pressed to read of it, on the page and in a talk or a note (`Lore.pieces`); of anything else the name is only its words, with no hint. A name of one word must have its capital; an article is left aside. *To be found* names only areas the player has been in. The first of its `models` turns slowly beside the text, held still for whoever asked for less motion. Under 620 px the page is all of the view.
- **In a world**, lore's `known` reads its goals (`done.<step>`), all else being nothing there. The page's words are the engine's, said another way by a `people` scene. The sample has four lore parts and the salt moon two; the check finds nothing wrong with either.
- **Maps** (forge 394g-1): a `map` part (`story/Map.go`) is a map a player unfolds: how many km across it is, its `style`, its land as two grids of 96 by 72 (heights as a byte a cell, the water's edge at 64; lakes and woods as bits), `lines` and `regions`, and `pins`: lore at a point, x and y in widths of the map. `of` is the place it is of, else the world; `picture` an asset shown in place of the land. A pin names lore and not areas, since the lore says which areas it is.
- **Taken from the story**: `game.lore` lists the story's maps beside the game's (`maps`: `out`, `same`, `changed`, `gone`, `own` or `hidden`), as the story's *readers* get them, so what its author hides is nowhere in it. The call `game.map.take {game, branch?, entry, add?}` gives the part to put in with `game.putPart` and changes nothing itself; `add` names the lore put in by the same press. Taken again, the land, the measures and the places are the story's, and the title, style, picture, journeys, horse and the game's own pins stay.
- **Played**: `story/WorldMap.ts` draws it (`drawMap`, an SVG string, for the editor too) and finds the ways over it as Story Desk does (`Ways`; both are held to `testdata/map.json`, written by `worldmap`'s `TestSheet -update`); `story/MapPage.ts` is the page, opened with its button or **L**. Only what the player has learned is on it (`mapsKnown`). With `journeys`, going from one area on it to another moves the clock by the days it takes on foot, or on horseback for who holds `horse`; a day of travel is ten hours, and nights are slept (`arrived`). The areas been through are kept in `knows.way` (at most 200) and drawn as the way behind.
- **How it looks** (forge 394f-1): an entry in `game.lore` has its `look` in words, from the story bible ([Manuscript.md](Manuscript.md) › *How somebody or something looks*), and `looks` where it can have one; `game.lore.read` gives a model the same. It is not a file of the game, since it is held to sentences of the book. The game's one `style` part (`story/Style.go`: a summary, a palette, proportions, detail, materials, light, words to keep to and what is never in it) says how everything in it is to look; `Package.Played` takes it out.
- **For a model** a map is its words, places and measures without the grids (`mapForModel`), and nothing at all once its Chronicle is switched off; a place switched off is not on it.
- **Tests**: `Map_test.go`, `lore/maps_test.go`, `WorldMap.test.ts`, `story/Lore.test.ts` (played in two orders), `story_test.go`, `world_games_test.go`, `lore/tools_test.go`, `manuscript/app/leak_test.go` (a chat about a game made from each book), `story/Lore_test.go`, `features/game/lore` (two people, one of whom may not read the story; changed, gone, a branch, taken apart and joined again), `TestEveryOpUndoes`.

## Models from a look (forge 394f-2)
`features/game/looks` has a model made of how something in a game's lore looks, and holds it against that look line by line. How it goes is one record beside the game for each of its lore, `gameLook` (`<game>_look_<lore>`, area `game`, so no op); **nothing of the game changes until somebody uses what was made**.

1. **What is asked.** `game/lore`'s `BriefOf` reads the look as whoever asks (the lines, but for a voice, and what nobody says), the game's `style`, what the lore is otherwise in the game, and the models it has. It refuses what is closed to AI or switched off in the workspace, and a lore without a line.
2. **What it may cost** is `game.look.quote`: each try is a call that makes and a call that reviews, priced at the most they may take (`ai/quote`, which Volume scans use too). `game.look.make {tries 1 to 4}` keeps that sum as the limit, and a pair of calls is only begun when it can be paid to its end.
3. **Made** by the editable graph `gameLookMake`, one call without tools: a list of shapes, checked by `story.ReadModel` as any model of a game is. A list that is none goes back once with what is wrong with it, as a try. A model of shapes the lore has already is changed rather than made anew.
4. **Drawn** by the browser of anybody who has the game open and may change it (`engine/story/ModelSheet.ts`): front, left side, back and above on one JPEG of 1024 by 1024, to one scale, with the size in metres. `game.look.drawn` keeps the first one that comes. With nobody there it waits, and costs nothing.
5. **Reviewed** by `gameLookReview`, a second call that is not told who made it or how: for each line `there`, `not there` or `cannot tell`, with why. While a line is not there and tries are left, it is made again from what is missing and the picture. *Cannot tell* asks for no other try. The round lacking the fewest lines is shown first, the later of two alike.
6. **A person decides.** `game.look.tick` says over a line, and what a person says counts; `game.look.use` puts any of the rounds in the game on the branch it is asked for, the model and the lore's `models` in one undo, or `game.look.keep` keeps only what was found. `game.look.stop` ends it with what there is. Going on from a round, with a note, is a new start.

`game.look.check {model}` holds a model the game has against the look, one made elsewhere and put in as a file too: one review, and nothing is made. The query `game.looks {game}` gives each lore's making to everybody of the game; the lines and what was found of them only to who may read the story (`hidden`). After use the lore's card compares the lines as they were with the look as it is, so a changed look marks the model and changes nothing.

A shape's `size` needs only its lengths: a round one gets its flat sides by itself (since 394f-2; before, a ball had three and a cone could not be seen).

**Tests**: `game/lore/looks_test.go` (a line missing and then there, the tries used up, a check alone, nothing told of what is closed), `manuscript/app/leak_test.go`, `ModelSheet.test.ts`, `Props.test.ts`.

## Pictures first (forge 394f-3)
Before a model is made, people may agree on a picture of how something looks. The pictures of one of a game's lore are a record beside the game, `gamePictures` (`<game>_pictures_<lore>`, area `game`, no op), so none is shipped with it. Each is a `candidate`, `chosen` (one at a time) or `turned down`, with what was said of it, whose it is and, when it was made here, what it was asked for with. There are at most 40 of one of the lore.

- **Whose it is**: `made` (here, by AI), `ours`, `ai` (made by AI elsewhere) or `reference only`. The last is somebody else's: it cannot be chosen, and no call gives it to a model, whoever asks. `game.picture.add` keeps one somebody brought, whose bytes go through the games' files as any picture of a game does, so they are opened only in the child process.
- **What is asked** is written by the editable graph `gameLookPrompt`, a template that asks no model, from `gamelore.BriefOf` and the game's style. `game.picture.prompt` gives it with about what each picture costs (`ai/quote`'s `Images`, by the tokens a picture usually takes), so a person may change it or take it to another tool. A story that is closed to AI, or that the caller may not read, gives none; a picture may still be brought.
- **Made** by `game.picture.make {prompt, count 1 to 4, from?, said?}` in a job as the caller, through the graph `gameLookPicture` and *Generate image*, on the tenant's own image connection. *Generate image* has inputs for `count` and `aspectRatio`. `from` is the picture to change, `said` what is to be otherwise; the one changed is then turned down with those words. What the service refuses, and why, stands in the ask, and nothing is lost by it.
- **Chosen**, it goes with the brief to the two calls of *Models from a look* (`d.before`): the maker is told to make it look like the picture, and where that shows something else than a line says, the line holds. The reviewer gets it beside the sheet and still judges by the lines alone. It is shrunk first, to stay below what a call may carry.
- The query `game.pictures {game}` gives everybody of the game the pictures and their states; what was said and asked only to who may read the story (`hidden`).

**Tests**: `game/lore/pictures_test.go`, with a stand-in for the image service on the connector bus: made, refused by the service, changed, chosen and given to the model's maker; one for reference only reaches no call.

## A place laid out from its words (forge 394g-3)
An area may be laid out from what the story says of its place. It goes as *Models from a look* does, with the same record (`gameLook`, here `<game>_place_<area>`), steps and limits, and **the area stays as it is until somebody uses what was laid**.

1. **What is asked.** `gamelore.PlaceBriefOf` reads the place's look as whoever asks, with what is said of its `light`, `weather`, `sounds`, `smells` and `people` (new parts of a look, which `story.look.set` and the finder take for a place). It refuses what `BriefOf` refuses.
2. **What it may cost** is `game.place.quote`; `game.place.make` keeps it as the limit. `game.look.drawn`, `tick` and `stop` serve a place too.
3. **Named, not placed.** The editable graph `gamePlaceMake` is one call without tools. It gets the words, the piece set, the game's models, and the area as it stands as a small picture of letters (`Sketch`), and names buildings, things, people, woods, light and weather with about where each stands, in percent of the area, and ways as lines between them. It counts no cells.
4. **Arranged with no model** by `game.Arrange` (`AreaPlaces.go`): the nearest place where a thing fits, doors free and within reach, a boat afloat and a cart ashore, ways through `layRoads`. The same plan in the same area comes out the same. What has no piece, no model or no room is a `lack`, with why; sounds and smells always are, since an area has none.
5. **Checked before anybody sees it** by `LayoutWrong`: nobody in the water or in a wall, no door against one, no house in the water, nothing out of reach. A plan that fails goes back once with what is wrong, as a try.
6. **Drawn** by a browser that has the game open (`engine/area/AreaSheet.ts`): from above, north up, and from where a player comes in (`Entry.ts`), on one JPEG. **Reviewed** by `gamePlaceReview`, which gets the picture and a list of what stands where, line by line. What an area cannot have is not asked of it.
7. **A person decides**: `game.place.use` puts a round in the area by one op, `game.layPlace`, which one Undo takes back; then anybody moves what they like.

What is laid has the ids `made1`, `made2`, …. Laid from its words anew, only that gives way; what people placed stays, and so do the map's roads. A map's tree gives way to a house. A piece set marks as `solid` what is not walked through.

**Tests**: `game/area_places_test.go` (a village, a room, and layouts nobody would make), `game/lore/places_test.go` (six lines laid out, one lacking and then there; used, moved, undone), `manuscript/app/leak_test.go`, `Entry.test.ts`.

## From a story to a game, whole (forge 394i-1)
`TestAStoryBecomesAGame` (`manuscript/app/game_test.go`) goes the whole way on a stand-in for the model: a two-chapter invented story with its map; three people, two places, a society and a rule as lore; a model from a look; the map taken; an area with land, laid out from its words; and the story played to its end, each piece of lore learned at its step. It is beside the writing app since the story, its map and its looks are real there.

**What the book alone says never leaves it**: a word that stands only in the author's notes, the name of a place hidden from readers, and a word of a scene are looked for in every file of the game, in its repository, in what a player's browser gets and in every request to a model; and a story closed to AI makes no request at all. A new road from a story to a game is added there.

An area keeps its things, land and light when an older release has changed it: the projector `game.areas` has a `Format` (`Live.md` › *Changed in forge 394i-1*). Raise it whenever `GameArea` gains a field.

## Decisions to review after seeing it

- A terrain edit is a command graph of the existing `command` kind, not a new `game.command` kind; a game kind comes with the Node runner (346), when rules run per tick.
- Edits are kept per 16 m cell and a window reads them all. Streaming (360d) reads only the cells in view.
- Undo covers world definitions only; digging is play and is not an op.
- Play walks on a 1 m grid rather than a Recast navigation mesh, and moves the character in the browser. Recast comes with height levels; the server takes movement over later.
- The moons are drawn in a corner of the view rather than in the sky, since the camera looks down. Bloom is left out until it is needed.
- The pack trusts the browser's reckoning of what a dig takes or a fill needs, bounded by the brush's volume. The server reckons it itself once the generator runs on the server (346).
- Asteroids are generated from the world's seed, not placed one by one; bodies as their own definitions come with 361a.
- People stand still; schedules and routines come later. Editing dialogues in Forge comes with the dialogue editor.
- Travel through a door reads the other area in the browser and shows it as it was read; the server holds the player's area when play moves to the server.
- A fight runs in the browser and nothing of it is stored. The Node runner (346) takes it to the server, with the same `Combat` rules. Skills are fixed at the start, but for what steps teach, until there is a character sheet.
- The pilot's browser decides where the ship is and the server keeps what it sends (one pilot at a time); the Node runner (346) takes the flight model to the server.
- A night of holding a house runs in the browser on a fixed timeline, nothing of it stored. One house only.
- Power is counted in the pilot's browser and stored as one charge; a power network per grid (367a) replaces it. Refining is one run per command rather than a queue that works over time (368c).
- The server trusts the pilot's window to say what a crash broke, as it trusts where the ship is; the Node runner (346) decides it on the server. A block is whole or broken, with no integrity in between (366a), and a ship never splits in two (366d).
