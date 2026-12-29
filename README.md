# Foundation

The open source base of [Axiom](https://www.trafnoai.com/axiom/), a workspace where a business builds, grows and runs itself with its own apps and AI agents.

Foundation holds the server and the shared browser code: live collaborative data, server-driven UI, blueprints (logic drawn as graphs), AI chat with retrieval and memory, background jobs, connectors to outside services, and the server side of the business apps. Axiom itself is built on it in a separate, private repository, which adds the app builder and most of the apps' screens. So what you run from this repository is the workbench with chat, knowledge base Volumes, memory and administration, not the whole of Axiom.

It is part of **Veritas**, my "The Right Answer" architecture and collection of projects. It is under active development, and its APIs change without notice.

## What is in here

| Folder | What it holds |
|---|---|
| [`backend/`](backend) | The server, in Go: `cli/` is the command that runs it, `cmd/axiomd` the daemon that manages hosts, and `features/` has one folder per feature |
| [`frontend/common`](frontend/common) | The workbench, editors, components and service clients, in React and TypeScript, used as source by the apps built on it |
| [`frontend/example`](frontend/example) | The reference app: the smallest entry point that runs the workbench |
| [`frontend/engine`](frontend/engine) | The web game engine, on three.js |
| [`documentation/`](documentation/Index.md) | A document per feature, describing what is built, and the plans for what is not |

## Getting started

Commands are run from the repo root unless they say otherwise.

### 1. Install what it needs

- **Linux** with glibc 2.35 or newer (Ubuntu 22.04 or later). I have run it in a GitHub Codespace and in WSL2.
- **Go** 1.27.1 or newer
- **Node.js** 22.22 or newer
- **Yarn** 1.22 (`npm i -g yarn`); don't use npm for the frontend's packages

You don't need Rust or a C compiler. [DEPENDENCIES.md](DEPENDENCIES.md) lists the optional tools, such as `inotify-tools`, which `serve.sh` uses to notice changes.

### 2. Set your environment

Environment variables live in `backend/scripts/setEnv.sh`. It is in `.gitignore`, so your keys are never committed. Make it from the template:

```bash
cp backend/scripts/setEnv.example.sh backend/scripts/setEnv.sh
```

Then edit `backend/scripts/setEnv.sh` and set `GEMINI_API_KEY` to a key from [Google AI Studio](https://aistudio.google.com/apikey). Without a key the server still runs, but chat fails and nothing is indexed. The other variables in the file are optional and commented out.

You can also set keys later in the app, in Settings › AI › Providers. Chat can use Gemini, Anthropic, OpenAI, Azure OpenAI or your own OpenAI-compatible server, such as vLLM or Ollama ([documentation/AIChatEmbed.md](documentation/AIChatEmbed.md)).

`serve.sh` sources `setEnv.sh` on every start. To use it with other commands in your own shell, run `source backend/scripts/setEnv.sh`.

### 3. Start the backend

```bash
./backend/scripts/serve.sh
```

This builds `backend/out/cli`, then runs the server on port 8080. It rebuilds and restarts the server whenever a Go file changes. NATS and SQLite run inside the server, so there is nothing else to start.

The first build downloads the Go modules and takes a few minutes; later builds are much quicker. If the linker gets killed for lack of memory (as in a 7 GB Codespace), uncomment the `GOGC` and `GOFLAGS` lines in `setEnv.sh` and run it again.

### 4. Start the frontend

In a second terminal (or a tmux pane):

```bash
cd frontend
yarn
cd example
yarn dev
```

Vite serves the app on port 5173 and passes `/api/v1` requests through to the backend on port 8080.

### 5. Open the app

Go to <http://localhost:5173> in your browser (in a Codespace, use the forwarded port).

The app starts in **single-user mode**, with no sign-in. To create accounts, click *Single-user mode* at the bottom of the main menu and choose *Set up accounts…*. This creates the first user, who becomes *Super Administrator*. After that, everyone must sign in.

### Where your data is kept

Everything is in `~/.foundation`: the databases, the NATS streams, the search index and, in `kb/`, the knowledge base. To keep it somewhere else, pass both flags, since `--data-dir` does not move the knowledge base:

```bash
./backend/scripts/serve.sh --data-dir <dir> --kb-root <dir>/kb
```

`backend/out/cli serve --help` lists every flag.

### Optional extras

- **Logs**: `./backend/scripts/victorialogs.sh` runs VictoriaLogs on port 9428. Turn it on in Settings › System › Logging, or set `FOUNDATION_VLOGS_URL` in `setEnv.sh`.
- **Metrics**: `./backend/scripts/victoriametrics.sh` runs VictoriaMetrics on port 8428. Pass `--vmetrics-url http://localhost:8428` to `serve.sh` ([documentation/Monitoring.md](documentation/Monitoring.md)).
- **Vault**: to keep secrets in HashiCorp Vault instead of sealing them with `~/.foundation/secret.key`, see [documentation/Secrets.md](documentation/Secrets.md).
- **PostgreSQL**: pass `postgres://` URLs as `--db` and `--app-db` to use it instead of SQLite, with the password in `FOUNDATION_DB_PASSWORD` or in Vault.

## Working on the code

```bash
./backend/scripts/build.sh --test ./features/records/...   # the Go tests of one feature; all of them without a path
(cd frontend/common && yarn build && yarn lint && yarn test)
(cd frontend/example && yarn build && yarn lint)
```

- [CLAUDE.md](CLAUDE.md) describes the architecture and conventions. It is written for Claude Code, and is as useful to people.
- [documentation/Index.md](documentation/Index.md) lists every feature's document.
- `CLAUDE.md` and the indexes are generated from fragments, so never edit them by hand ([documentation/Fragments.md](documentation/Fragments.md)).

## Community and license

Join the [Trafno Community](https://chat.trafnoai.com/join/i2_VvmpMhIZ_WPkh6hAe5SMqrTYWZmDD7DLhKz5CUWTiXY) for feedback, bug reports, etc. Pull requests and feature requests are welcome!

Foundation is licensed under the [Apache License 2.0](LICENSE).
