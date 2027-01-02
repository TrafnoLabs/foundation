# Speech

Text to speech for narrated help, guided lessons first (forge 170k-4), and [speech to text](#speech-to-text-forge-63c-5b) for recordings. Narration is written in Axiom's own markup, never as SSML; a renderer turns it into a provider's SSML, and providers sit behind one connector contract.

## Built in forge 170k-4

### Narration markup and the SSML renderer

`features/text/ssml` holds the narration model and the only code that writes SSML:

- A `Narration` is a list of `Segment`s (`{id, style?, spans}`), one clip each. A `Span` is text with optional marks (`emphasis` `strong|moderate|reduced`, `rate`, `pitch`, `volume` as percentages from -50 to 100, `sayAs` (`characters`, `cardinal`, `ordinal`, `date`, `time`, `telephone`), `alias`, `phoneme` in IPA) or a pause (`breakMs`, at most 5000).
- `Check` names problems by path (`segments.0.spans.2.rate`), with at most 100 segments of 2000 characters.
- `Render(segment, voice, dialect, lexicon)` escapes every text, refuses a bad voice id or language, and nests prosody, emphasis and sub/phoneme/say-as. In the `azure` dialect it adds `mstts:express-as` only when the voice lists the style. Lexicon words (`[{word, say}]`) become `<sub alias>` wherever they appear.
- `Hash(rendered, voice, type, format)` names a clip by what it says, so an unchanged segment keeps its clip.
- `Parse` reads narration JSON, `FromText` makes plain text into one segment per paragraph, `Sentences` splits text, `PlainText` and `Characters` give what is said (an alias counts as said, as providers bill).

The golden test `ssml_test.go` (`testdata/narration.json` to `narration.ssml`, `-update` after a deliberate change) pins the output.

### The contract `speech.synthesize@1`

`features/speech` holds the contract:

- `synthesize {segment, voice, format?, lexicon?, key, name?}` is keyed by `key`. It stores the clip in the tenant's file store as a file the caller uploaded, and returns `{file, durationMs, characters, voice, provider, hash, spokenAt, request}`. Formats are `mp3`, `opus` and `wav`, and the type's own is used when none is given.
- `voices {language?}` lists `{id, name, language, gender, styles}`; `en` matches every `en-*`.
- `check` tests the connection.

Types share `speech.Prepare` (check, find the voice: `notFound`; the format: `notSupported`; render; hash) and `speech.Store`. Every type passes `speech/contracttest.Run`.

`speech.Synthesize(args, deps, connection, a)` calls through the connector bus as the caller, on the tenant's first usable `speech.synthesize@1` connection when none is named (`wiring/speech.go`). When there is none, it refuses with `refused`: text to speech is off. It charges usage under the feature `speech`, at the type's `speech.Profile` price per character. Each call carries a new `request`, so a retry the ledger answers (same key, an earlier request) is not charged again. `speech.ListVoices` lists a connection's voices.

The *Synthesize speech* node (`speech.synthesize`, External, with a sample) takes a segment (or a plain string), voice, key, lexicon and connection. It leaves by *Error* with `{code, message, retryable}`.

### Types

- `speech.azure` is Azure AI Speech's REST API: settings `region`, `key` (secret) and `endpoint` (https, or http on localhost for tests; on a private network only where the operator allows it, [Connectors.md](Connectors.md) › *Changed in forge 099-184*). It reads the voices list (cached an hour per session) and speaks through `cognitiveservices/v1` in 24 kHz MP3, Ogg Opus or WAV. Durations come from the audio. A 401 or 403 is `auth`, 429 is `rateLimited`, 400 is `invalid`, and anything else is `unavailable`. It is priced at 15 micro-USD a character. Tests run against an `httptest` stand-in that parses the SSML, never against Azure.
- `speechtest.voice` is the Speech test server. It has the voices test-ada (en-US, with the calm and cheerful styles), test-bo (en-GB) and test-cy (sv-SE). It speaks a quiet tone as long as saying the text takes (55 ms a character plus pauses), in WAV. `speechtest.control@1` (`fail`, `clear`, `check`, `state`) scripts it and shows every call with its SSML. The live call `speechtest.call` drives it for `forge speechtest`.

Not built yet: a tenant lexicon setting (the lexicon is passed per call), voices chosen per guide, and the narration job (170k-5).

## Speech to text (forge 63c-5b)

`features/ai/transcripts` writes down what is said in a sound file, over a model that listens (`providers.Listener`, the Gemini provider's `Listen`, recorded by `usage.Listener` and given through `wiring.Env.Sounds`).

- **`speech.transcribe@1`**, `transcribe {file, speakers: [{id, about}], key, seconds?, instructions?, model?}`, gives `{lines: [{at, who, text}], language, cut, model}`: `at` is the second a line begins and `who` a speaker's id, the last speaker being anybody else. The file is one the caller uploaded, or one a record they may read holds, named by `heldBy {entity, record, field}`. It is keyed, so a retry pays once. `transcripts.Transcribe` calls it and waits up to ten minutes.
- **`speech.gemini`** needs no connection: it uses the AI key chat does, and `gemini-3.8-flash` unless told another Gemini chat model. The model policy and what is closed to AI are checked first; a policy's fallback is not taken, since it may be a model that cannot listen. A sound over 12 MB is uploaded to Google's Files API and deleted there once it was heard (Google itself deletes it after 48 hours). At most 100 MB.
- **The *Transcribe audio* node** (`speech.transcribe`): the instructions and the model are on it. It leaves by *Error* with `{code, message, retryable}`; run it in a job.
- **Its answer is checked**: lines are kept in order and within the recording, a line said more than three times in a row is dropped (a model that lost its way), and one that ran out of room keeps its whole lines with `cut`.
- **Usage** is recorded under `transcribe`. Gemini counts 32 tokens a second of sound at the price of text, so an hour is about 115,000 tokens in and up to 20,000 out.

Google also has a model made for this (`gemini-3.5-transcribe`). It is not used: it tells speakers apart for 30 minutes at most, takes no instructions about who they are, and is reached through another API. The contract leaves room for it.

Tests: `go test ./features/ai/transcripts`, against a stand-in for the Gemini API. It has not been tried with a real model.
