# Phone calls

Calls a person makes from their browser through a phone carrier the tenant has an account with. Carriers sit behind one connector contract.

## Built in forge 63c-1

### The contract `voice.calls@1`

`features/voice` holds it. How a call is made:

- The person's browser joins at the carrier with a token (`client.token`), and the sound goes between the two: **it never passes through Axiom**.
- `call.start` rings that browser, which picks up by itself, and then the other number. So the server knows of every call from its start, and a browser alone can never make one.
- **Only a person starts a call** (`Person`): never an agent, an app, a job or the chat. A person has one call at a time.
- **A recorded call is always announced.** `call.start` with `record` is refused without an `announcement`, and whoever answers hears it before anything else, wherever they are.

| Operation | What it does |
|---|---|
| `numbers.list` | The numbers the account holds, the only ones a call may come from |
| `client.token {client}` | A token for one browser, for at most an hour (`Person`) |
| `call.start {key, from, to, client, record?, announcement?}` | Calls, keyed, so a retry calls once (`Person`) |
| `call.get`, `call.hangup {call}` | The call as the carrier has it; ends it. Hanging up twice changes nothing |
| `call.hold {call, on}`, `call.digits {call, digits}` | On an answered call (`Person`); `notSupported` where a carrier cannot |
| `recording.get {key, recording, name?}` | Copies a recording into the file store, as a file the caller uploaded |
| `recording.delete {recording}` | Deletes the carrier's copy; one already gone is no error |
| `check` | Tests the connection |

A call is `ringing`, `answered` or `ended`, with an `outcome`: `completed`, `busy`, `noAnswer`, `canceled` (hung up before an answer) or `failed` with a `reason`. Its events are `ringing`, `answered`, `ended` and `recordingReady`. They may come out of order or twice, so whoever keeps calls never goes back from `ended`.

### Phone numbers

`voice.Number` reads a number as people write it and gives E.164 with the extension apart. Ten digits are North American; any other number needs its `+` and country. It refuses numbers that bill the caller extra (1-900, 976) and anything short, such as 911. Its errors never repeat the number, since errors are logged. `voice.CheckStart` checks a call's arguments the same way for every type.

### The Telephony test server

`voicetest.phone` is a pretend carrier in memory. It calls nobody. Settings: `account`, `numbers` (+15125550100 when empty) and `answerAfter`. With `answerAfter` its far end acts by itself: a number ending in 91 is busy, in 92 rings out after 25 seconds, in 93 does not work, and any other answers. Without it, the far end does only what `voicetest.control@1` says: `answer`, `busy`, `noAnswer`, `unreachable`, `hangup`, `fail`, `state`. A recording is a quiet tone as long as the call. `voicetest.call` drives it for `forge voicetest`, and the `voicetest.state` query keeps its state current.

### Tests

`go test ./features/voice/...`. Every type passes `voice/contracttest.Run`, a carrier's against a simulator, never the carrier.

### Not built yet

A real carrier, the browser's side, calls kept in the CRM, transcripts, incoming calls and voicemail.
