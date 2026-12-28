# Foundation Dependencies

## Claude

```bash
curl -fsSL https://claude.ai/install.sh | bash
```

## Others

```bash
go install github.com/spf13/cobra-cli@latest
```
## Headless browser

Playwright, installed globally at a version whose Chromium (revision 1248) is in `~/.cache/ms-playwright`, for screenshots and driving the app from scripts. `playwright install` fetches the browser if the cache is missing it, and `install-deps` the system libraries it needs.

```bash
npm i -g playwright@1.64.1
playwright install chromium   # only if ~/.cache/ms-playwright has no chromium-1248
```

## Azure

```bash
curl -sL https://aka.ms/InstallAzureCLIDeb | sudo bash
```

## Backend

`backend/scripts/build.sh` installs what it needs on first use, but these can be installed ahead of time:

- **LanceDB**: nothing to install. lancedb-go v0.2.0 is pure Go and brings LanceDB's native library as a Go module (`go.lancedb.io/lancedb-go/artifacts/<target>`), extracted on first use into the user cache directory or `$LANCEDB_C_CACHE_DIR`. It needs glibc 2.35 or newer (Ubuntu 22.04+); Intel macOS is not supported.
- **PDFium**: nothing to install. `github.com/klippa-app/go-pdfium` (MIT) holds PDFium (BSD-3-Clause and Apache 2.0) as WebAssembly, run by `github.com/tetratelabs/wazero` (Apache 2.0); it is compiled on first use into the same cache directory. Their licences are in `backend/features/text/pdfread/licenses/`.
- **excelize**: nothing to install. `github.com/xuri/excelize/v2` (BSD-3-Clause) reads and writes Excel files, in a child process only.
- **inotify-tools** (`inotifywait`): file watching for `scripts/serve.sh`; without it serve.sh polls every second.

```bash
sudo apt-get install -y inotify-tools
```

- **Test-only Go module**: `github.com/santhosh-tekuri/jsonschema/v6` validates the connector tool mappings against the MCP and OpenAPI 3.1 JSON Schemas kept in `features/connectors/testdata` (forge 07b); no production code imports it.

- **`GEMINI_API_KEY`**: the Gemini API key for the AI services (or `serve --gemini-api-key`).

- **VictoriaLogs** (optional): log storage for the Log Explorer. `backend/scripts/victorialogs.sh` downloads the pinned release into `backend/third_party/victorialogs/` on first use and runs it on `:9428`; then turn it on in Settings › System › Logging, or pass `serve --vlogs-url http://localhost:9428`. Without it, logs go to stderr only.
