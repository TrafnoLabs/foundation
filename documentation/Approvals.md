# Approvals

The approvals library app (forge iteration 66, `forge/documentation/plans/066b-Approvals.md`): someone asks people to approve a content item, a social post or a Docs page as it is now, and a publish goes ahead only while the approval still holds. Foundation holds the `approvals` library app: entity types, roles, command, trigger and tool graphs. Forge seeds it into every tenant right after `clients` and draws its cards and lists (66b-2).

## Built in forge 66b-1: the `approvals` library app

`features/approvals/app` (`approvalsapp`, app id `approvals`) is laid out as `clients`' is: `files/app.json`, `files/entities/*.json` and `files/graphs/*.json`, embedded as `approvalsapp.Files` and given as an export document by `approvalsapp.Document()`. Forge's `starter.LoadApps` loads it after `clientsapp.Files`. It names `gtm` and `docs` as optional apps and lists their `gtmContentItem`, `gtmSocialPost` and `docsPage` in its manifest's `entities`, because its *Approvals manager* role reads them, so the app's change triggers can start on them.

- **Entity types** (owner `app:approvals`):
  - *Approval request* (`apprRequest`): `entity` and `record` (the subject), `version` (the subject's `_seq` when asked), `shown` (the text the approvers see and the gate compares: an item's title and body, a post's `network: text`, a page's content `hash`), `title`, `requestedBy`, `approvers` (user ids, a relation to `user` since 66b-3), `rule` (`any`, the default, or `all`), `due`, `status` (`waiting`, `approved`, `changes`, `withdrawn`, `stale`), `group` (requests asked together), `approvedBy`, `decidedAt`, `note`. Only the app changes a request; a person creates one only waiting, unapproved and as themselves.
  - *Approval decision* (`apprDecision`, id `<request>-<user>-<version>`): `request`, `by`, `verdict` (`approve` or `changes`), `comment`, `version`, `audience` (the asker and approvers, who read it), and `outcome` (`counted` or `refused`, with `reason`), set by the app.
- **Roles**: *Approvals member* (`members: true`, every member holds it) asks for approval, decides, and reads only the requests they asked or are asked to decide and the decisions whose `audience` names them (row rules). *Approvals manager* (the installer's) holds every action on both types and reads the subjects. The app's principal holds both.
- **Commands** (installed as `approvals.<type>`):
  - `request.ask {entity, id, approvers, rule?, due?, group?, title?}` reads the subject and makes a waiting request at the target with its version and `shown`; refused for a missing subject, another entity type, or no approvers.
  - `request.decide {verdict, version, comment?}` at a request makes the sender's decision; refused when the sender is not an approver, the request is not waiting, or with `version_changed` when `version` is not the request's.
- **Triggers** (as the app):
  - `onDecision` folds a new decision into its request with the request's `_seq` expected (a conflict fails the job retryably): `changes` sets `changes`; `approve` under `any` sets `approved`, and under `all` adds the approver to `approvedBy` and approves once every approver has. It marks the decision `counted`, or `refused` with why (a request no longer waiting), and notifies the asker (`approvals:<request>:<status>`).
  - `onContentItem`, `onSocialPost` and `onPage` (on `updated`) call `fn-approvals-recheck`, which marks the subject's waiting and approved requests `stale` when its `shown` text changed, so an edit after asking holds the publish until approval is asked again.
- **Tools** (`approvals.<name>`):
  - `ask {subjects: [{entity, id}], approvers, rule?, due?}` (write) sends `request.ask` per subject with one `group`, and gives `{group, requests, refused: [{entity, id, reason}]}`.
  - `gate {entity, id}` gives `{approved, status, request, reason}`: approved only when the subject's latest request is approved and its text is still the text approved (else `stale`). A publish checks it at the moment it publishes (62h-2).
  - `status {entity, id}` adds the latest request and its decisions, newest first.
  - `waiting` gives `{toDecide, asked}`: the waiting requests the caller has yet to approve, and those the caller asked.

Tests: Forge's `go test ./features/starter/crm -run TestApprovals` covers asking a group with a refused subject, who reads a request, two approvers under `all`, a stranger's and a wrong version's verdicts refused, the gate before and after approval, an edit making it stale, and `changes` ending a request. Foundation's `go test ./features/approvals/app` checks the document.

## Changed in forge 66b-3

`requestedBy`, `approvers` and `approvedBy` of `apprRequest` and `by` of `apprDecision` are relations to `user` (to-many for the lists), still holding user ids as text, so a page names the people by expanding them (`expand: ["approvers"]`, `_expanded.<field>._title`); rules and graphs read them as before.

## Changed in forge 66c-1: the Client approver role

The manifest's third role, *Client approver* (`clientApprover`, `guests: true`), is what a client's reviewer holds as a guest of the tenant: it reads only the `apprRequest`s naming them in `approvers` and the decisions on those (the member role's decision rule), and creates decisions, so `request.decide` takes their verdict; it reads no subject (content item, post or page), since the request holds what was asked about (`shown`). It is granted on the tenant, by the clients app's `inviteApprover` tool (`documentation/Clients.md` › *Changed in forge 66c-1*); a guest never holds `member`, which is `members: true` only.

## Changed in forge 66c-2: review links

A client reviewer decides on a public page, `/r/<token>`, without an account session (`features/approvals/public`, registered by `wiring/approvals.go` through `wiring.Feature.Routes`).

- **The link** is an *Approval link* record (`apprLink`): `title` (the client's name, the page's heading), `token` (`r<tenant>_` and 43 base64url characters, from *Random token*), `guest` (the reviewer, a guest of the tenant), `client`, `by` (the member who sent it), `connection` (the sender's outgoing `mail.transport@1` connection), `from`, `expiresAt` and `revoked`. Members create and update only their own links (row rule on `by`); the tenant's Owner deletes them. The tool `approvals.link {guest, title, client?, connection?, from?, days?}` (graph `fn-approvals-link`, default 30 days) makes one and gives `{link, token, path}`.
- **The code**: opening a link shows *Email me a code*; the code (six digits, ten minutes, single use) is mailed to the guest's email through the link's connection as its sender (`sendReviewCode`). Five wrong codes lock the link for an hour; a link sends at most three codes in ten minutes. Codes, rate counts and the signing key live in the tenant's JetStream (`approvals_codes_<t>`, `approvals_rates_<t>`, `approvals_keys_<t>`), so any process verifies a code another sent.
- **The session** is a signed, HTTP-only cookie (`axiom_review`, path `/r/<token>`, 30 days), so a forwarded link still asks its holder for a code, and one link's session never opens another.
- **The page** lists, as the guest (`authz.MarkGuest`, the *Client approver* role's row rules), the waiting and recently decided requests naming them, with what was asked about (`shown`, never the subject). *Approve* and *Ask for changes* (a comment required) send `approvals.request.decide` as the guest with the version shown, so a request changed since the page was drawn is refused (`version_changed`, 409, "changed since you opened"); *Approve all* decides every waiting one. A revoked, expired or unknown link, or one whose `guest` is not a guest, answers 404 *This link does not work*. The page works without JavaScript, follows the reader's colour scheme, and is sent with `no-store` and a strict CSP.

Tests: `go test ./features/approvals/public` (the code flow across two processes, a wrong code from a forwarded link, single use, comments for changes, the guest's decision, a stale version, sessions per link, revoking, rate limits, expiry and locks).

## Changed in forge 66c-3: links mailed and revoked

- *Review link address* (`approvals.reviewUrl`, `features/approvals/nodes`, pure) gives a link's full address, `<public address>/r/<token>`, or a `problem` when the token is empty or no public address is known (the forms section's *Public address*, then the connector hooks' public base URL, then `serve --public-url`; `wiring/approvals.go` passes Forms' `formsBase`). Every Forge fixture that seeds the starter registers it (`approvalsnodes.Contribute(reg, nil)`).
- `approvals.link` also gives `url` from it, and leaves `connection` empty when none is given.
- `approvals.revoke {guest?, client?}` (graph `fn-approvals-revoke`) revokes the caller's links that still work for a guest, a client or both, leaving other people's, and gives their ids.
- The review page lists a waiting request the guest already decided at its version under *Decided* (*You approved it*, *You asked for changes*), read from their own `apprDecision`s, so a second decision right after a first never posts the first request again while `onDecision` folds it, and a request under `all` stops waiting for them once they decided. A refused decision is logged with its reason.

## Changed in forge 66d-4b: connect requests

A client may be asked to sign their own social account in from their review link, so the freelancer never holds the client's password. `apprConnect` is one such request: `title`, `guest` (the reviewer asked), `by`, `connection` (a tenant connection), `client`, `network`, `status` (`asked`, `connected`, `withdrawn`), `account` and `connectedAt`. `approvals.askConnect {guest, connection, title, client?, network?}` (`fn-approvals-askConnect`, as the caller) withdraws the caller's earlier asked requests for the connection and makes the request; a member makes and changes only their own, a manager all, the Client approver reads those naming them, and only the app marks one connected.

The review page lists the guest's asked requests under *Connect your accounts*, each with a *Connect* link (`GET /r/<token>/connect/<request>`, a navigation since the page's CSP allows forms only to itself): after checking the session and that the request names this guest, it starts a hand-off sign-in (`oauth.StartHandoff`, Connectors.md › *Changed in forge 66d-4a*) with a fresh nonce in the cookie and returns to `/r/<token>?oauth=done`. When the page next sees a request's connection signed in, it marks the request `connected` as the approvals app (command id `review-connected-<request>`, so once) and shows it as connected. Tested by `public` `TestConnectAccount`.

Since 66d-4b Forge's starter seeds `approvals` before `clients`, whose manifest reads `apprConnect`.

## Changed in forge 66e-3: shared documents

A finished document (a client's monthly report) can be shared with a client's reviewers to read, not to approve. `apprShare` holds a copy of it as sent: `title`, `guests` (the reviewers who may read it), `by`, `client`, `entity` and `record` (what it was made from; one share per record), `doc` (the document file `{format: 1, doc}`, its live tables holding the values they showed), `note`, `sharedAt` and `revoked`. `approvals.share {title, guests, doc, client?, entity?, record?, note?}` (`fn-approvals-share`, as the caller) makes it, or replaces the caller's earlier share of the same record (copy, guests and note, shown again if revoked). A member makes and changes only their own, a manager all, and the Client approver reads those naming them until revoked.

The review page lists them under *Shared with you*, newest first (a link made for a client shows only that client's), each with *Read* (`GET /r/<token>/s/<share>`: the document as a page through `prosemirror.HTML`, with print styles so the browser's print makes the PDF, and a CSP allowing only inline styles and `data:` images) and *Download Word file* (`GET /r/<token>/s/<share>/docx`, `docx.Write`). Both need the link's session and a share naming the guest, not revoked, of the link's client. Tested by `public` `TestSharedDocument`.

## Changed in forge 66f: a post passes by its item

A client approves a content item (the Clients app asks for its drafts as items), while a publish asks the gate about the social post. So `fn-approvals-gate` judges a `gtmSocialPost` that nobody asked about on its own by its content item: approved when the item's latest request is approved and the item's title and body are still what was approved; stale once the item changes after asking. A post with requests of its own is judged by those alone, as before.

## Changed in forge 66g-2: approval cards in the space

- **A request posts itself.** `approvals.request.ask` enqueues the job `approvals-postCard` once per group (job id `apcard-<group>`, three seconds later so the group's other requests are there, run as the asker through the command's outbox). The job finds where the group belongs: a content item's or post's `company`, or for a Docs page the client whose `home` is the page or one of its ancestors; a client whose space is open (`cwClient.spaceOpen`, 66g-1) gets the card in `<space>-approvals`, a client whose space is not open gets none, and a subject of no client goes to the channel named by the `gtm` app's setting **`approvalsChannel`** (empty: nowhere). It posts with `nexus.message.post` at the target `appr-<group>`, so a retry posts nothing more: a subject line (*Approval asked: <title> and N more*), the group's titles, the due date, the approvers as mentions (so their notifications point at the card) and the record card `{entity: "apprRequest", id: <request>, view: "approvals.card"}`. A subject asked again (`askAgain`) whose earlier group has a card is posted as a reply in that card's thread (*Asked again: …*). The job returns `{status: posted|none|refused, channel, message|why}`; a refusal (the asker may not start posts in the channel) is not retried.
- **`approvals.card {request}`** (a query guests may hold) is what a card draws: the request's group as the reader may read it, each subject's **latest** request (so a card moves back to *Waiting* when a subject is asked again), its `shown` text, status, rule, approvers, `approvedBy`, `note`, `mine` (the reader is asked to decide it) and its counted decisions `{by, verdict, comment, at}`, with the group's `title`, `requestedBy`, `due` and overall `status` (`approved` when every item is, else `changes`, `waiting`, `stale`, `withdrawn`). `shared: false` when the reader may read none of it: the card shows *Not shared with you* (a guest approver not named on the request, under 66c-1's row rule).
- Deciding from the card is `approvals.request.decide` as the reader, under the same role and row rules as the review page; the card's buttons and the comment posted in its thread are the clients' (66g-4).

## Changed in forge 66g-3: reports, connect requests and the overview in the space

- **Cards for reports and connect requests**: for a client whose space is open to them, `clients.sendReport` also posts the report in `<space>-reports` (target `apshare-<share>`, the report's title as subject, the note as text, the reviewers mentioned, the card `{entity: "apprShare", id, view: "approvals.share"}`), and `clients.askConnect` posts in `<space>-general` (target `apconn-<request>`, the reviewer mentioned, the card `{entity: "apprConnect", id, view: "approvals.connect"}`). Both are posted as the caller and keyed, so sending again posts nothing more; a refused report post is one of `sendReport`'s problems. A card's record comes from `nexus.card`, as the reader may read it: a reviewer reads their own shares (not revoked) and connect requests, nobody else's.
- **Guest routes for those cards** (`public.SpacePath`, `/api/v1/guest/approvals/<tenant>/…`, on the guest host under the guest session's cookie, `Deps.Guest` = `guest.Authenticate`): `s/<share>/docx` downloads a report shared with the signed-in guest as a Word file; `connect/<request>` starts the hand-off sign-in of a connect request asked of them (as the review page's *Connect*), coming back to `connected/<request>`, which marks it connected once the connection holds a sign-in and goes back to the guest client. A guest of another tenant, another guest's request or share, or a revoked share answers 404. The hand-off cookie is set on the guest host, so the OAuth callback must be reachable there (as the review page's must be on its host).
- **`approvals.overview {space, month?}`** (guests may hold it) is a client space's overview, read as the reader: for those who read the client, the month's deliverables (`clients.progress`'s retainer lines and counts), how many approval requests wait for its reviewers, the last report shared and the next report's date (the first of next month while reports are on); for a guest, who never reads a client's drafts or records, what waits for them and the last report shared with them. It lives in the approvals app because guests hold its *Client approver* role; it reads the clients and gtm types by name. The clients draw it under the space's document (66g-4), in place of bound blocks there, which a guest could not read.
- **The review page** shows *Join your space* (the guest's personal invite's link) for an approver who has not joined the client's open space, and *Open your space* (`https://<guest host>/<tenant>/<space>/<space>-approvals`) once they have; links keep working for those who never join.

## Changed in forge 66g-4: the cards drawn

- **`approvals.card`'s items** also carry `version` (the latest request's version, which a decision names, so a card's *Approve* sends `approvals.request.decide` with it) and each decision's `byName`, and the card `requestedByName` (the people's names, expanded as the reader may read them).
- Forge's Messaging draws the cards (`msgApprovalCard`, `msgShareCard`, `msgConnectCard`) and the overview (`msgClientOverview`) for members and guests alike (forge `MessagingApp.md` › *Changed in forge 66g-4*).


## Changed in forge 66c-4: posts as they will go out, and buttons in chat

**What was asked is kept per network.** `approvals.request.ask` keeps, beside `shown`, the request's `posts`: each network post of the content item (or the social post itself) with its text and its images (`{post, network, text, images: [{volumeId, path, name, alt, hash}]}`), read as the asker by *Posts as shown* (`social.postsShown`). The version is of all of it, so a changed text, image, image description or picture under the same name makes the request stale (`onSocialPost`, `approvals.recheck`), and `approvals.gate` compares the same before a publish.

**Where they show**
- The review page (`/r/<token>`) draws each post with its account, network, text and images, the long draft folded below. A Docs page asked about opens read-only at `/r/<token>/p/<request>`, with suggestions left out.
- `approvals.card`'s items carry `posts` without where the files are; Forge draws them with *Post preview*.
- Images are served only to someone the request concerns, and only while the file's hash is the one shown: `/r/<token>/i/<request>/<post>/<n>` (the link's browser session), `/api/v1/guest/approvals/<tenant>/i/<request>/<post>/<n>` (a guest's session) and `/api/v1/approvals/<request>/i/<post>/<n>` (a member's). An image replaced since is a 404, so an approver never sees a picture other than the one asked about.

**In a bridged channel** a request's card goes out with its drafts and buttons (`Nexus.md` › *Changed in forge 66c-4*). The `onAsked` trigger writes the card's words outside (`nexusCardOut`): each draft per network, quoted, with *Approve* and *Ask for changes* for one draft, or *Approve all* and *Changes to n* for a group. The card has buttons only when the chat shows everything asked: at most 4 drafts and 1500 characters, no Docs page and no images. Any other card says to open the request in Axiom or on the review page. A press reaches `onCardPress` as the linked person: it decides for them when they were asked and the request still waits, as `approvals.request.decide` would, once per person and version, and answers in the card's thread; anyone else is told that nothing was decided. *Ask for changes* asks them to reply in the thread. The apps stay apart: without Nexus the two triggers do not run (`needs`).

**Not done**: images are not sent to the chat; a decision made in Axiom or on the review page is not announced in the outside thread; two people pressing at the same instant on a request that any one approver settles may both be told their verdict counted, though only the first settled it.

Tested by `TestPostsShown` (`features/social/nodes`), `TestPostsPerNetwork`, `TestAskedDocsPage` and `TestCardImages` (`features/approvals/public`), and forge's crm `TestApprovalsKeepPosts` and `TestApprovalsInChat`.

## Changed in forge 099-019: decisions read back

After *Approve all*, or one *Approve* or *Ask for changes*, the review page is shown again only once the guest's own decisions can be read (`readBack`, at most 3 s): a decision is committed before the records' projection shows it, so the page could list what was just decided under *Waiting for you* until it was reloaded. A request that refused its decision still waits, as before. Tested by `public` `TestDecisionsReadBack`, whose decisions become readable 400 ms after they are committed.

## Changed in forge 099-125: *To approve* in My day

`approvals.myDay` is the application's section of *My day* ([Apps.md](Apps.md#changed-in-forge-099-125-which-applications-are-in-my-day)): requests that wait for the person's own decision, with when they are wanted.
