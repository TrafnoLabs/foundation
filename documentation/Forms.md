# Forms

The Forms library app (forge iteration 45, `forge/documentation/plans/045-Forms.md`). Foundation holds the `forms` library app: its entity types, roles, the definition model and check, the commands that publish and submit a form, its queries and tools. Forge seeds it into every tenant and holds the Forms app's pages (45c, 45d) and the public page (45b).

## Built in forge 45a: the form model

`features/forms` (package `forms`) is the model and the runtime pieces; `features/forms/app` (`formsapp`, app id `forms`) is the library app, laid out as CRM's (`files/app.json`, `files/entities`, `files/graphs`, embedded as `formsapp.Files` and seeded by Forge's starter). `features/wiring/forms.go` wires it.

- **Entity types** (owner `app:forms`):
  - *Form* (`formsForm`): `title`, `description`, `entity` (the primary target type), `match` (a field to update a record on instead of making one), `pages` (`[{id, title}]`), `theme`, `confirmation`, `audience` (`internal`, the default, or `public`), `spam`, `notify`, and what publishing sets: `token`, `published` (the frozen definition), `publishedBy`, `publishedAt`.
  - *Form field* (`formsField`): `form`, `page`, `rank`, `kind` (a record field type, or the layout kinds `heading`, `paragraph`, `pageBreak` and `hidden`), `label`, `help`, `required`, `validation` (`{min, max, pattern}`), `options`, `condition`, `target` (`{record: "primary"|<target id>, field}`), `default`, `fromQuery`. Fields are records of their own, so two people edit two fields at once; a field's record id is what answers are keyed by.
  - *Extra target* (`formsTarget`): `form`, `targetId`, `entity`, `match`, `link` (a relation field set to the primary record). One submission can make a contact and a task linked to it.
  - *Submission* (`formsSubmission`, a large table): `form`, `answers` (kept answers by field id), `records` (`[{entity, id}]`), `submitter`, `source`, `at`.
- **Roles**: *Form editor* (the installer's: every action on forms, fields and targets; reads and deletes submissions) and *Responses reader*.
- **Conditions** (`Condition.go`): `{all|any: [{field, op, value}]}`, `op` one of `eq`, `ne`, `in`, `gt`, `lt`, `empty`, `notEmpty`. Go is authoritative at submit; `frontend/common/src/forms/conditions.ts` evaluates the same rules in the browser, and both pass the cases in `features/forms/testdata/conditions.json`. Change both together, adding a case.
- **The check** (`forms.Check(def, types)`): targets exist and their fields are writable (not computed) and of a kind the field may fill, required target fields are covered, conditions name earlier fields only, hidden fields have a `fromQuery` or a default. Problems have paths such as `fields.<id>.target.field`.
- **Preparing answers** (`forms.Prepare`): drops answers to fields hidden by their conditions, fills hidden fields from the link's query or their default (never from the answers), validates, and maps the rest onto values per target through `records.CheckValue`.
- **Commands** (Go, on the form record): `form.publish` (checks the definition, checks that the publisher may create and update every target type, freezes the definition into `published`, records `publishedBy`, makes the 128-bit `token` the first time), `form.unpublish`, `form.rotateToken`.
- **`form.submit {form, answers, query?, source?}`** (a `ClassSelf` action on `tenant/form:submit`, so the submitter needs no record grants). It reads the form as the forms service, refuses an unpublished one (`form_unpublished`) and, for an `internal` form, anyone but a signed-in non-guest member. It checks the frozen definition again, prepares the answers, then writes **as the form's publisher**, confined to the definition's targets: the primary record upserted on `match`, each extra target with its `link`, and the submission written by the forms service principal, all one atomic batch through `data.Batch` (`records/data/Batch.go`: `NewBatch(d, deps).As(p)`, `Write`, `Upsert`, each later write reading the earlier ones). A publisher who can no longer write the targets makes the submission refused with `form_problem` until someone who may publishes it again. The records' `_createdBy` is the submitter, who sent the command.
- **`form.create`** (installed as `forms.form.create`, the graph `cmd-forms-form-create`): makes a form with its fields in order and its extra targets in one commit. Fields are given with a `key`; a field's record id becomes `<form>-<key>`, conditions name keys and are rewritten to those ids, and ranks are written evenly.
- **Queries**: `forms.definition {form}` (`DefinitionView`: `form`, `fields` in page and rank order, `targets`, `problems`, including `publisher_lost_access`), run again on any change to forms, fields or targets through `data.RerunKeys` (a result that is an object of keys, each sent whole when it changes); `forms.submissions {form, limit?, cursor?}`, `records.find` over the form's submissions, newest first. `forms.View` is the same view for Go.
- **Tools** (manifest tools, function graphs): `forms.list {search?}`, `forms.responses {form, since?, limit?}` (answers by field label), `forms.create` (an unpublished form, through `forms.form.create`). `form.publish` is a command tool.
- **Tests**: `go test ./features/forms/...` (conditions, the check, preparing, submit and publish over embedded NATS, the view); Forge's `starter/crm` `TestFormIntoCRM` makes a form with `forms.create`, publishes it as a Sales manager, submits as a member who holds no CRM grant, reads it back with the tools, and checks that revoking the manager's role shows `publisher_lost_access` and refuses submissions.

## Built in forge 45b-1: public form links

`features/forms/public` serves a published form whose `audience` is `public` at **`/f/<token>`**, outside `/api/v1`: no session is read or set. A feature adds such routes through `wiring.Feature.Routes`, which `serve` calls with `wiring.RoutesAll` on the root router.

- **Tokens** name their tenant: `f<tenant>_<32 hex digits>` (128 random bits, `forms.NewToken`, `forms.TenantOfToken`). The form is found by its `by_token` index as the forms service. An unknown token, an unpublished form or an `internal` form is a 404 page.
- **The page** is `templates/form.html`, drawn by `html/template`. It works without JavaScript and is dark and light by `prefers-color-scheme`.
  - Every input has a label. Required fields are marked and carry `aria-required`. Errors are listed in an error summary (`role="alert"`, focused, each linking to its field), and each field also shows its own message with `aria-invalid`.
  - Field kinds map to inputs: numbers, dates, checkboxes, select, checkboxes for several choices, and textarea for long text. Layout fields (`heading`, `paragraph`) are drawn as text, and hidden fields are not drawn at all.
  - `static/page.js` shows a field only while its condition holds. Its rules are `static/conditions.js`, the plain-script copy of the conditions. `frontend/common`'s `conditions.test.ts` tests it against the shared table, so change all three together.
  - The page sends a strict CSP and `no-store`.
- **Submitting** (`POST /f/<token>`, at most 256 KiB): answers are read by kind (a checkbox is true or false, a `number` a number, several choices a list) and sent as `form.submit` by the **submitter principal** `features.SubmitterPrincipal(tenant, form)` (kind `submitter`, `submitter:<form>`).
  - `authz.Check` allows it `form.submit` on `authz.SubmitResource` and nothing else, with or without a policy. `form.submit` refuses it for any other form, and for any form that is not public.
  - Hidden fields come from the link's query string. A refusal re-draws the page (422) with the answers kept. Success shows the form's `confirmation.message` and then goes to its `confirmation.redirect`, if any (*Built in forge 45g*).
- **Spam**: each page carries a stamp, the render time and a nonce signed with the tenant's key (KV `forms_keys_<tenant>`, made once and shared by every process).
  - A submission is thanked and dropped when the honeypot field `website` is filled, the stamp is forged, it comes sooner than 3 s or later than 6 h after the render, or the nonce was used before (KV `forms_nonces_<tenant>`, created once, with a TTL).
  - A person may be that fast when the link filled the form in, so `static/page.js` holds a page sent within the 3 s and sends it when they are over (`data-wait`, from `MinFill`).
  - Rate limits are token buckets by compare-and-set in KV `forms_rates_<tenant>`: 5 a minute per visitor per form, and 50 a second per form. Past them the visitor gets 429 with `Retry-After`.
  - A visitor is their address hashed with the tenant, which is also what the submission's `source.ipHash` keeps.
- **Tests**: `go test ./features/forms/public` (httptest over the real routes):
  - a visitor's answers become a contact, the hidden field coming from the link;
  - a replayed page, the honeypot, a fast or forged stamp, and the rate limit;
  - not-found links;
  - the submitter principal refused for another form, an internal form and `record.create`.

## Built in forge 45b-2a: files, steps and embedding

- **Files**: a field of kind `file` targets a `file` field and is drawn as a file input. The form is then sent as `multipart/form-data`, which works without JavaScript.
  - What a field takes is its `validation.accept` (content types such as `application/pdf` or `image/*`, or extensions such as `.docx`). Without it the field takes `public.Accepted`: PDF, PNG, JPEG, GIF, WebP, plain text, CSV and Office documents, never HTML, SVG or scripts.
  - A file's type is read from its bytes (`http.DetectContentType`), and from the extension only where the bytes are a zip or text. `validation.maxMB` lowers the 10 MiB limit (`Limits.MaxFile`). A submission carries at most 5 files (`Limits.MaxFiles`).
  - Files are checked only after the spam checks pass. A file is kept in `FILES_<tenant>` through `records/files.Store.PutForForm`: as uploaded by the form's publisher, whose submission writes it, and marked for that form (`FormOf`). `form.submit` refuses a file answer not uploaded for its form (`forms.FormFiles`), so a file id alone never lets anyone set another of the publisher's files.
  - The visitor gets a **reference signed for the form** (`<json>.<mac>`, the page key). A page drawn again after a problem carries it in a hidden input, with *Attached: name (size)*, so the file is not sent twice.
  - `POST /f/<token>/upload` (`field`, `_stamp` (the page's stamp, not used up), `file`) takes one file before the submission and answers `{ref, name, size, sizeText}`. It is rate limited per visitor at 20 a minute. The page's script uses it as soon as a file is chosen and sends the reference in the file's place, so the CSP allows `connect-src 'self'`.
  - Reading a PDF's text into a text field (`mime.ChildPDF`) is not built: Foundation has no PDF reader, and a `file` field only fills a `file` field.
- **Steps**: a form with more than one page with fields draws each as a `section` with *Step n of m* and the page's title. The script shows one step at a time with *Back* and *Next*, moves focus to the step's heading, and opens the step holding the first problem. Without the script every step shows.
- **Embedding**: `GET /f/<token>/embed.js` puts the form in an `iframe` where its `script` tag is, passing the host page's query string (for hidden `fromQuery` fields). The form's page posts `{type: 'axiom-form-height', height}` to its parent, and the script sizes the frame from messages of that frame and origin only.
- **Tests**: `go test ./features/forms/public` adds:
  - `TestUploads`: steps and the file input drawn; HTML posing as a PDF and an oversized file refused at their field; a file kept across a refused page by its reference; a forged reference ignored; the contact gets the file; and another form's submission refused that file.
  - `TestUploadEndpoint`: the reference, a missing stamp and a field without files.
  - `TestEmbed`.

## Built in forge 45b-2b: the challenge, Turnstile and branding

- **The challenge (proof-of-work)**: the render stamp is now `<ms>.<nonce>.<difficulty>.<mac>`. While a form's bucket for everyone is above half its burst, pages carry no challenge and the form works without JavaScript. Below it (an attack) each page carries a difficulty, from `public.PowBase` (12 bits) rising to `PowMax` (18) as the bucket empties (`difficultyFor`, read by peeking the bucket without taking a token).
  - The page's script finds `n` with `sha256(<stamp> ":" n)` starting with that many zero bits (`crypto.subtle`, in batches from page load) and sends it as `_pow`. Sending waits until it is solved: 18 bits take about 2.5 s in headless Chromium.
  - The server checks it with `public.Solves`. A page whose stamp has a difficulty and no solution is refused with 422 and drawn again (with a new stamp). With the form's bucket dry, a solved page still gets in, so people keep getting through while bots pay for every page. The per-visitor limit always holds.
  - The stamp is used once, so a solution is too.
- **Turnstile**: the tenant's own Cloudflare Turnstile key, in the new `forms` settings section (`public.Settings`, tenant scope, Settings › Applications › Forms; the secret key a `secret` field). With both keys set, every public form of the tenant asks Turnstile beside the built-in checks, unless the form's `spam.captcha` is `false`.
  - The page adds the widget and its script, and the CSP lets `challenges.cloudflare.com` into `script-src`, `connect-src` and `frame-src`.
  - A submission without a good token is asked again (422). The token is checked against siteverify (`public.TurnstileVerify`, `Deps.TurnstileURL` in tests). When Cloudflare cannot be asked (an error, a 5xx, or the tenant's secret being invalid), the built-in checks decide.
- **Branding**: the `forms` section's `name` and `logo` head every public page. A logo is an https address (its host let into `img-src`) or a `data:image/…` URL of at most 64 KB, never SVG.
  - The form's `theme` sets custom properties on the page: `accent` (with black or white text on it, whichever contrasts more), `background` and `text` (only together), `font` (`system`, `serif`, `rounded`, `mono`) and `radius` (0 to 24 px). Anything else is ignored, so a theme never reaches the page as CSS of its own.
  - `spam.ratePerMinute` replaces the per-visitor limit for one form.
- **Settings for features**: `wiring.Env.Config` is the `config.Reader`. Forms reads the section as the tenant's service principal.
- **Accessibility**: a field's error is named in its `aria-describedby` as well as `aria-errormessage`. axe-core (WCAG 2.1 AA and best practice) finds no violations on the plain page, the error summary, a branded page under a challenge, or a page with steps, in light and dark. `FORMS_PAGES_DIR=<dir> go test -run TestWritePages ./features/forms/public` writes those pages for a check like this.
- **Tests**: `go test ./features/forms/public` adds:
  - `TestChallenge`: no challenge until the bucket runs low, then the hardest; unsolved is refused and a borrowed solution fails, while a solved page gets in; a challenged page sent after the refill is asked again.
  - `TestTurnstile`: the widget and CSP; a missing or bad token refused; good, or Cloudflare down, taken; `captcha: false`.
  - `TestBranding`: the header, the theme's properties and refused values, `img-src`, a dark accent, an SVG logo dropped.
  - `TestTwoProcesses`: two servers over one JetStream. One visitor is held to 3 a minute across both. 1 000 visitors spread over both within a minute are all taken, each page drawn by one server and sent to the other.

## Built in forge 45c: the Form view

- **`forms.fill`** (`forms.ContributeFill`, `Fill.go`) is the live query the in-app Form view draws from. It never fails: what keeps a form from being filled in is its view's `problem`, so one query serves both modes, and a prefab never gets a `ui.error` for it.
  - With `form`: the published definition (`published`), read as the forms service (`features.ServicePrincipalFor(tenant, "forms")`), as `form.submit` reads it, so any signed-in member may fill in an internal form with no grant on the forms app's records. A guest is refused an internal form, as at submit. With `draft`, the form's current fields, for its editors' preview (needs `record.read` on `formsForm`).
  - Hidden fields and page breaks are left out. Each field carries its `editor`, the records field its input is drawn as: its kind's type, merged with the target field's relation, scale, currency, options, items and sub-fields (the form's own options win).
  - With `entity` and no form: a new record of that type (`record.create`, checked with `authz`), titled `New <name>`. Its fillable fields are those not hidden, computed, `rank`, `principal` or `connection`, or the ones `fields` names, in that order (unknown names and repeats dropped).
  - It runs again when the form or its fields change (`data.RerunKeys` on `formsForm`, plus `formsField` with `draft`).
- **`form.fill`** (category Forms) is the primitive that draws the view: props `view`, `values` (answers to start from), `page`, `submitLabel`, `problems` (field id → message, or the refused command's problems), `error`, `done`, `hideTitle`, `disabled`; events `submit {answers}` and `again`. Its renderer is `frontend/common/src/ui/renderers/forms/FormFill.tsx`, over `FieldInput`. Its logic is `src/forms/fill.ts` (`shown`, `steps`, `missing`, `initial`, `problemsOf`, `stepOf`), tested by `fill.test.ts`. A condition reads only the answers kept above it, as `forms.Prepare` does, and only shown answers are sent.
  - Steps: a form with pages walks them with Back and Next, checking each step's required fields. Send checks all of them and opens the step of the first one missing. A refusal opens the step of the first field it names.
  - Done shows the form's confirmation message and *Fill in again*.
  - A question for a file sends it with `POST /api/v1/forms/files` (*Changed in forge 60e-4*).
- Forge's starter prefab *Form view* (`formView`) wraps it with the query and the handler graphs that send `form.submit` or `record.create`.
- **Tests**: `go test ./features/forms -run TestFill` (published, member, guest, draft with an enum's options, unpublished, entity mode with a relation, named fields, unknown type, nothing chosen); `yarn test` in `frontend/common` (`fill.test.ts`).

## Built in forge 45e-2: the share link
- **`forms.share {form}`** (`Share.go`, `ContributeShare`) is what a form's Share dialog shows, kept current (it reruns on the form's changes, so *Replace link* updates it): `published`, `public` (its audience), `token`, `link` (the public address and `/f/<token>`, `forms.LinkPath`, which the public pages' `Path` is), `script` (the `embed.js` tag), `iframe` (a lazy, borderless `<iframe>` titled with the form's title), `qr` (the link's QR code as a `data:` URL of an SVG) and `qrSvg`, `base`, and `problem`: an internal form has no link to share, a form never published has no token yet, a server with no public address gives the bare path and says where to set one, and an unpublished form keeps its link with a warning.
- **The public address** is the forms section's new `publicUrl` (*Public address*, per tenant, for a tenant's own forms domain), else the connector hooks' `publicBaseUrl`, else `serve --public-url` (`$FOUNDATION_PUBLIC_URL`); `wiring/forms.go`'s `formsBase` reads them as the tenant's service.
- QR codes are drawn by `features/ui/qrcode` (`SVG`, `DataURL`), shared with the *QR code* node (`ServerUI.md` › *Built in forge 45e-2*).
- Test: `TestShare` (internal, public, no address, replaced link, unpublished); `TestSVG` in `ui/qrcode`.

## Built in forge 45g: go to another page after the confirmation
- A form's **`confirmation`** is `{message, redirect, site, seconds}` (`Confirmation.go`, `ConfirmationOf`), read from the form as it is now, not from its published definition. `Next()` is where it goes, or nothing:
  - `redirect` is an https address, one without a scheme (taken as https) or a path on this site. `http:`, `javascript:`, `//host`, a `\` or a user in the address is never followed.
  - `site` is the name shown, else the host without `www.`; `seconds` is 5 when left out, 0 to 60.
  - `CheckConfirmation`'s problems (`confirmation.redirect`, `confirmation.seconds`) are among `forms.definition`'s, and `form.publish` refuses them.
- **The public page** draws *Redirecting to <site> in <n> seconds. Click here to go there now.* under the message. `page.js` counts down and replaces the page, so Back returns to the form; without scripts a refresh in a `noscript` does it. It never answers with a 303: Chrome applies `form-action 'self'` to where a post's redirect leads, so one to another site was refused.
- **Embedded**, the page asks its parent to go (`{type: 'axiom-form-redirect', url}`), and `embed.js` moves the whole page, to https or the form's own site only. In a bare `iframe` the frame then tries to move the page itself; where the browser refuses, the link (`target="_top"`) stays.
- **In the app**, `forms.fill` gives `next {url, site, seconds}` and `draft`, and `form.fill` shows *Continue to <site>* (a new tab), or in a preview what the public page does (`nextText`); it never leaves the workbench by itself.
- Tests: `TestConfirmation`, `TestRedirect`, `TestEmbed`; `fill.test.ts`.

## Built in forge 45h: the button's text and going back to the published form
- A form's **`submitText`** (at most 40 characters) is what the button that sends it says, *Send* when empty: on the public page's last step, and in `form.fill`, where it wins over the component's `submitLabel` (`forms.fill` gives it as `submitText`). Like the confirmation it is read from the form as it is now, so a change shows without publishing again.
- `CheckSettings` checks it with the confirmation: a longer one is a problem (`submitText`, `too_long`) in `forms.definition`, and `form.publish` refuses it.
- **`form.revert`** drops a form's unpublished changes in one commit: its title, record type, match, pages, fields and their order, and extra targets become what `form.publish` last froze (`Revert.go`). A published field's id is its record's, so removed fields come back under their own ids, and conditions and answers still fit. What takes effect without publishing stays. With `definition` the form becomes that one instead, so a page can undo a revert. An unpublished form is refused (`form_unpublished`).
- `forms.definition` gives `changed`: whether a published form differs from what it serves (`Same`, which ignores the targets' order).
- Tests: `TestRevert`; `TestSubmitText` in `features/forms` and in `features/forms/public`.

## Changed in forge 82g-3: a theme's look

`formsForm` keeps `themeFrom`, where its look was copied from (`Themes.md` › *Themes on public pages*). A form's background and text count only together, as before.

## Changed in forge 88k-1: a link fills in what is asked
A question the visitor sees may have a `fromQuery` too, not only a hidden one: on the public page it starts with the link's value (`?email=ana@example.com`), at most 500 characters, and the visitor can change it. What counts is what they send, checked as any answer is. A file question never takes one. Test: `TestLinkStartsFields` in `features/forms/public`.

## Changed in forge 88k-8: a form remembers the campaign of its link

A public form opened with `utm_source`, `utm_medium`, `utm_campaign`, `utm_term` or `utm_content` in its address keeps them with the submission as `source.utm` (each on one line, at most 100 characters), without a hidden field and without a cookie. Go to market takes the contact's campaign from it (`GTM.md` › *Built in forge 88k-8*).

## Built in forge 60d-1: forms for types only their app writes
Built 2026-12-31. A form could only fill types whose records may be written directly. A type that only its app's commands write (`access.commands`) can now say that forms may fill it:

`access.intake {fields, asked, name, email}`: the fields a form may fill, those worth asking a person (the rest are for hidden questions), and which hold the name and the address of whoever answers. Without `access.commands` it is refused.

- **`form.submit` writes no such record.** It keeps on the submission `taken {entity, id, fields, body}`: the values, and every answer that fills no field as Markdown (one alone as it was typed; several, each under its question). Files go in `files`. `records` names the record under its new id. The owning app makes the record from that, in a trigger on the submission, with its own command and that id.
- **Checked when publishing**: `intake_field` (a field a form cannot fill), `intake_match` (each answer makes a new one), `intake_says_nothing` (nothing asks for the message or the title), and for a public form `intake_nobody` (neither the name nor the address is asked).
- **Checked when submitting**: the publisher may still make such records, the address looks like one, and the text is at most 90 KB. A signed-in member who gives no name is named from their account.
- `forms.definition` gives `intake`, for a palette.
- Code: `forms/Intake.go`, `records.Intake`. Test: `TestIntake`.

## Built in forge 60d-3: the forms a member may fill in
Built 2026-12-31. A published form for signed-in members could only be opened by somebody who knew its id.

- **Query `forms.open`** (live, members, no guests): `{forms: [{id, title, description, entity}]}`, by title: the published forms whose audience is internal and that are not `unlisted`. It is read as the forms service, as `forms.fill` is, so a member needs no role on Forms.
- **`formsForm.unlisted`** (yes/no): left out of `forms.open`, and still filled in by whoever has its link. It takes effect without publishing.
- *Share* of such a form says where members find it instead of asking to make it public.
- Code: `forms/Open.go`. Test: `TestOpen`.

## Changed in forge 60e-4: files inside the app
**`POST /api/v1/forms/files`** (`public/member.go`, client `services/Forms.ts`) takes `form`, `field` and `file` as a multipart body from somebody signed in, and answers `{file}`, the reference `form.submit` takes in the answer, for that form alone. The form must be published and theirs to fill in: any form of their tenant for a member, a public one for a guest; else 404. The file is checked and kept as a visitor's is (`keep`): the question's kinds and size, 10 MB at most, read from its first bytes. One person sends at most four times a visitor's submissions a minute. A file input takes `upload` when a file is kept some other way than for a record. Test: `TestMemberFiles`.

## Built in forge 60k-3: something to read while a form is filled in
`Deps.Offer(tenant, entity)` of the public pages may name an address of the same origin and one field of the type a form makes. The page then sends what is written in its long fields and that one there, 700 ms after the last key, and lists the `{articles: [{title, summary, link}]}` that come back above *Send*. The deployment gives one for forms that make support tickets alone ([Support.md](Support.md)).
