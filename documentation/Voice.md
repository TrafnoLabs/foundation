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

A call is `ringing`, `answered` or `ended`, with an `outcome`: `completed`, `busy`, `noAnswer`, `canceled` (hung up before an answer) or `failed` with a `reason`. Its events are `ringing`, `answered`, `ended` and `recordingReady`. They may come out of order or twice, so whoever keeps calls never goes back from `ended`. Each carries the `key` its call was started with, so a call is known by it even before `call.start` has answered.

### Phone numbers

`voice.Number` reads a number as people write it and gives E.164 with the extension apart. Ten digits are North American; any other number needs its `+` and country. It refuses numbers that bill the caller extra (1-900, 976) and anything short, such as 911. Its errors never repeat the number, since errors are logged. `voice.CheckStart` checks a call's arguments the same way for every type.

**Phone number** (`voice.number`, forge 63c-2) is the same as a node, for graphs: `text` gives `number`, `extension`, `shown` as people read it, `zones` and `problem`.

**Where a number is** (forge 63d-1): `voice.Zones(number)` gives the time zones its area is in, by the longest prefix in `zones.txt`, which is libphonenumber's table (Apache 2.0) kept in the program, so no service is asked. An area in several zones gives them all; a toll-free number, or an area newer than the table, gives none. A mobile number may have moved, so it is a guess. **Phone numbers in a text** (`voice.numbers`) reads up to 500 pasted numbers, one a line or apart by commas: `numbers`, `unread` (what is no number) and `more`.

### The Telephony test server

`voicetest.phone` is a pretend carrier in memory. It calls nobody. Settings: `account`, `numbers` (+15125550100 when empty) and `answerAfter`. With `answerAfter` its far end acts by itself: a number ending in 91 is busy, in 92 rings out after 25 seconds, in 93 does not work, and any other answers. Without it, the far end does only what `voicetest.control@1` says: `answer`, `busy`, `noAnswer`, `unreachable`, `hangup`, `fail`, `state`. A recording is a quiet tone as long as the call. `voicetest.call` drives it for `forge voicetest`, and the `voicetest.state` query keeps its state current.

### The browser's end (forge 63c-3)

`frontend/common/src/voice`:

- **`voice.phone`** (`points.ts`) is the extension point for a carrier's browser half, its id the connector type: `join({client, token, microphone, lost})` gives `{mute, heard?, leave}`. Load the carrier's own library inside `join`. The test server's (`testPhone.ts`) plays a ringing tone and joins nobody.
- **`line.ts`** is the window's one line: it asks for the microphone, says so, joins, mutes and lets go. It knows nothing of React or of a carrier.
- **`voice.line`** is the primitive an app page puts it on. Props: `call`, `state`, `client` (the name that has the sound, empty until a window took the call), `provider` (the connector type), `token`, `since`, `held`. Events: `take {window}` (this window has the microphone and asks for the call), `ready` (it has joined; forget the token and have the carrier ring), `refused {reason}` (no microphone, or it could not join). It shows how long they have talked and *Mute*; in another window, that the sound is elsewhere.

The window in focus takes a call that is starting. Its tag is `windowTag` (`ui/windowTag.ts`), as for the rest of the workbench. **Ring nobody before `ready`.** A page loaded again has lost the sound and says so. Keep `voice.line` on the page until the call has `ended`: that lets go of the microphone at once. When its page goes before, nothing rings on, and the line is let go of after 10 seconds unless another page shows it (forge 099-173).

### The microphone and the speaker (forge 099-176)

A person chooses which ones this browser calls with. The browser keeps the choice (`devices.ts`), since another computer has others.

- **`voice.devices`** is the primitive to choose and try them. It needs no props and sends no events. `voice.line` opens the same beside *Mute*.
- **Open a microphone only with `openMicrophone`.** It opens the one chosen, or the computer's own when that one is not connected. Browsers change a device's id now and then, so one is known by its name too.
- **`speakerOf(audio)`** is where a page's own sounds go to be heard on the speaker chosen. `voice.ring` does not use it: an incoming call rings on the computer's own speaker, since a headset on the desk is not heard.
- **During a call** a new choice is used at once. A carrier's browser half takes it through `microphone(stream)` and `speaker(id)`, both optional; the old microphone is stopped once `microphone` has resolved. Twilio's does both, not yet tried on a real call.

### Twilio (forge 63c-4)

`voice.twilio` (`features/voice/twilio`) makes calls on the tenant's own Twilio account. Not yet tried on a real account; its tests run against `twiliosim`.

- **Settings**: `accountSid` and `authToken` (a secret), and nothing in Twilio's Console. When the connection's hook registers, the type makes an API key in the account, which signs the browsers' tokens. The hook's secret keeps the key with the hook's address. Until then `client.token` and `call.start` answer `unavailable`. The hook needs a public address (`--public-url`).
- **A call is two of Twilio's**, which meet in a conference named after the call's key: the other number's, made first, and `client:<name>`, the person's browser. Each carries its instructions (TwiML), so nothing here answers Twilio. The announcement plays in the other number's call before it joins, and the recording is the conference's, so it never starts before.
- **A call's id** is `<call SID>.<r or n>.<key>`: the other number's call, whether it is recorded, and the conference.
- **`call.hold`** holds the other side in the conference. **`call.digits`** has the other side's call play the keys and join again, so for that moment the two do not hear each other.
- **Callbacks** are signed with the auth token over the hook's whole address and the form (`X-Twilio-Signature`, scheme `twilio`). When one side of a call has ended, the other is hung up.
- **A retry** of `call.start` whose first try was never answered looks for the call by its two numbers since then, since Twilio has no idempotency key.
- **Tokens** last an hour and let a browser take calls, never make one.
- **The browser's half** (`twilioPhone.ts`) loads `@twilio/voice-sdk` when a window joins, signs in, picks up the one call and gives Twilio a copy of the microphone. `tones.ts` plays the ringing, since the line is silent until somebody answers.

### Calls that come in (forge 63c-6a)

A number takes calls only once `number.receive` says so, since it changes the business's own account.

| Operation | What it does |
|---|---|
| `number.receive {number, on, replace?, welcome?, greeting?, ring?}` | Has this connection answer the number's calls, or stop. One answered elsewhere is a `conflict` without `replace`. Said again, it changes the words and the seconds to wait (`ring`, 10 to 60, 25 when left out) |
| `call.answer {call, client, record?, announcement?}` | Joins a person's browser to whoever is waiting (`Person`). The first has the call; for another it is a `conflict` |
| `call.voicemail {call, greeting?}` | Sends whoever is waiting to the voicemail now |

`numbers.list` tells who answers each number: `takes` is `here`, `elsewhere` or left out.

Whoever calls hears the welcome and waits: the event `incoming {call, key, from, to}`, with `from` empty for a withheld number. The call is `ringing` until a person answers (`answered`) or the time is up (`voicemail`), and a message comes as `recordingReady` with `voicemail` true. Unanswered, it ends as `noAnswer`. Its `key` begins `in-` and is the carrier type's own. **Waiting and the voicemail need nothing from Axiom**: the carrier was told all of it beforehand, so they work while Axiom restarts.

**On Twilio**: the number's address is the hook with the words in it. Twilio is answered with TwiML ([Connectors.md](Connectors.md), *Answering a callback*): the welcome, a conference `wait-<call SID>` with Twilio's own music for `ring` seconds, then the greeting and the recording. `call.answer` calls the browser from `client:<key>`, by which that call is found again and tells how long they talked, and moves the caller to the conference `<key>`, after the announcement. A browser that never picks up sends the caller to the voicemail. Deleting the connection lets go of its numbers; a new hook address takes them along. Not checked on a real account: that Twilio ends the wait after `timeLimit` when the `Dial` holds a conference.

**The sound**: the primitive `voice.ring {call}` rings for as long as it has a call, in one window of a browser. A browser plays nothing on a page where nobody has pressed anything yet, so show who calls beside it.

**The test server**: `voicetest.control@1` has `incoming {from?, withheld?, to?}` and `message {call?}`, and `hangup` gives up waiting.

### Tests

`go test ./features/voice/...`. Every type passes `voice/contracttest.Run`, a carrier's against a simulator, never the carrier. `src/voice/line.test.ts` tests the window's line.

### Not built yet

Transfer, and buying numbers. The CRM keeps its calls: [CRM.md](CRM.md#built-in-forge-63c-2-phone-calls).
