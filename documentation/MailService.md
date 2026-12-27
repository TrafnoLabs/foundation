# Mail service

Mail on Axiom's own servers, per domain and tenant (forge 23k-3): a super administrator says which tenant may send from a domain Axiom looks after ([Domains.md](Domains.md)), the tenant's mail administrators make mailboxes there, and people use them without typing a server, port or password. Where the deployment has a mail server of its own, a domain also receives, and phones and mail programs read and send through it (forge 23h). The pages and the connection type `mail.axiom` are Forge's.

## Contents
- [Services that send](#services-that-send)
- [A domain's mail service](#a-domains-mail-service)
- [Preparing a domain](#preparing-a-domain)
- [Who may do what](#who-may-do-what)
- [Sending a message](#sending-a-message)
- [Receiving](#receiving)
- [The mail server](#the-mail-server)
- [Phones and mail programs](#phones-and-mail-programs)
- [What is read](#what-is-read)
- [Trying it and tests](#trying-it-and-tests)

## Services that send
`mail.hosting@1` (`features/mailhosting`) is the one contract for a service that sends mail for domains: `domain.ensure`, `domain.get`, `domain.verify`, `domain.send`, `domain.stop`, `sender.ensure`, `sender.remove` and `check`. It prepares sending; the mail itself goes out over SMTP. Every operation can be repeated. A type gives a `mailhosting.Backend` and passes `mailhosting/contracttest`.

| Type | What |
|---|---|
| `mail.azure` (`mailhosting/azure`) | Azure Communication Services through Azure Resource Manager (`features/azure/arm`): the email service's domains, their checks, their link to the communication service, and each address that may send (Azure sends only as registered ones, at most 100 a domain) |
| `hosttest.mail` (`mailhosting/hosttest`) | The Mail hosting test server, in memory. `hosttest.control@1` and the live call `hosttest.call` have it accept or refuse a check, refuse an address, or fail |

## A domain's mail service
`infraMailService` is an entity type of the `infrastructure` library app, in the root tenant; its id is the domain's (`example_com`). Only `features/mailservice` writes one. It holds the tenant, whether it sends, the limits, the state, **the mailboxes** and the addresses registered at the sending service.

One record holds all of it on purpose: a domain has one tenant, an address one mailbox and a limit one count, and each is settled by the record's expected sequence, whichever process asks.

A mailbox has an id made with it and never used again. A connection names that id, so whoever is given a former address later does not get the former person's mailbox.

The section `mail.service` (app scope) holds what the sending service lets the whole deployment send (100 an hour, 30 a minute), how much of the hour is kept for the deployment's own mail (20), and what a service has when nothing else is said: 10 mailboxes, 1,024 MB each, 30 messages an hour.

## Preparing a domain
A check (`mailservice.Check`, the job graph `mail-service-check`) goes as far as it can: adds the domain to the sending service, has the domain hold the records that prove it (`domains.SetNeeds`, as `mail`), asks for each check, turns sending on, and registers the mailboxes' addresses. It writes the state (`new`, `preparing`, `ready`, `problem`, `off`) with the reason in `note`, and asks for the next: each minute while something moves, every 5 minutes while it waits for somebody, hourly after two days or while something is wrong, daily once ready. `mailservice.Start` looks hourly for one that was lost.

- **DMARC** is added (`p=none`) only where the domain has none.
- **An address the service refuses** is written down with why (`refused`) and tried again; the others send.
- **What fails** at the service becomes the state, not a failed run.

## Who may do what
- **`mailService.assign` on `app`** (class `admin`, a super administrator): `mailService.enable`, `change`, `check`, `remove`, `show`.
- **`connection.manage` on the tenant's `mail` connectors** (the *Mail administrator* role, tenant administrators): `mailbox.create`, `change`, `remove`, `list`, in their own tenant's domains only.

Each is a tool and a live call; the nodes *Change mail service* and *Change mailbox* do the same for a page's button, as the person who pressed it.

*Remove* is refused while there are mailboxes. It stops the sending and takes back the records mail needed, except for the domain the deployment's own mail is sent from. Turning sending off holds for the very next message and removes nothing.

## Sending a message
`mail.axiom` (Forge) asks two things for each message:
1. **`mailservice.Sender(tenant, mailbox, from)`**: that the service and the mailbox are on and the address is the mailbox's own. It reads the record each time.
2. **`mailservice.Take(service, people)`**: a share of the hour. Counts are kept per minute in the root tenant's JetStream and changed by compare-and-set, so several processes stay within one limit. Each **recipient** counts as one, as the sending service counts and bills them. Past the tenant's hour, or the deployment's less its reserve, the answer is `*Busy` with when to ask again. `CountOwn` counts the deployment's own mail and never makes it wait.

**A letter to a group** (forge 7r-4) asks with `mailservice.TakeLater` instead: it takes at most two thirds of the tenant's hour and of the deployment's, so ordinary mail sent meanwhile still goes at once, and waits for the next hour when its part is used. One message to more people than that part may go when the hour is empty. The adapter tells such a message by its `Precedence: bulk` header.

**How many people one message may go to** (forge 7r-5): `mailservice.Most(ctx, deps, domain's service)` gives two numbers, recipients of an ordinary message and of one that may wait, each what the server would take from a tenant that has sent nothing this hour. `mail.service` gives them for each domain as `most` and `mostLater` (24 and 20 with the limits a deployment starts with), so a page can say before sending that a message has too many people, and Mail splits a letter to a group into copies that go.

The deployment's own connection (`identity.mail`, reached through `wiring.Env.MailRelay`) then sends. A tenant never holds its password, which could send as every domain.

What is sent is counted as usage of the tenant's with no price (feature `mail`): `send` with its bytes, `received` for each message that arrived, and `mailboxes` once a day with how many are on ([Usage.md](Usage.md)).

## Receiving
Built in forge 23h-1. A super administrator turns it on per domain (`mailService.change {receiving: true}`), which is refused until

1. the deployment has a mail server: its public name and address are `host` and `address` in the `mail.service` section (`cli infra mail-server`, forge 23h-5);
2. a backup was brought back once and worked (`infraBackupSettings.drilledAt`), since mail that is lost cannot be made again. `force: true` skips this one.

The next checks then give the domain its MX record (`domains.SetNeeds`, as `mail-in`; the mail server's own address record as `mail-host`). Every domain's MX names the **one** host, so there is one certificate and one name to type into a phone. Turned off, the MX record goes and sending stays.

- **Where mail is kept**: `features/mailstore`, one account per mailbox under the mailbox's id, in the tenant's own JetStream. Mail in Axiom, IMAP and POP3 are three ways to the same folders.
- **Unknown addresses** are refused while the sending server still waits, or go to one mailbox (`mailbox.unknown`, `catchAll`).
- **Storage**: a mailbox over its domain's `storageMB` takes nothing more: the sender is told to try again later, and a program cannot file into it.
- **Once**: a message that comes again within three days is stored once for each mailbox, known by the hash of what was sent.
- **Clearing out**: a removed mailbox's mail is cleared after 30 days, and a message's text once no folder holds it, by a daily job (`Store.Sweep` marks first and removes a day later, so nothing being filed is lost).

## The mail server
`axiomd mail` (`features/mailfront`, forge 23h-2) is what the internet reaches, in a container of its own. It keeps nothing: it speaks to Axiom only over NATS (`mailfront/wire`), in the control account on `ctl.mail.>`, as a user that may do nothing else (`cli nats user --account CTL --mail`). `mailservice.Front` is Axiom's side, in every `serve` that has a part in the control plane.

| Service | Port | What |
|---|---|---|
| `smtp` | 25 | Mail from other mail servers, STARTTLS offered. It offers no sign-in, and there is no way from it to a session that sends: **it is never a relay** |
| `submission`, `submissions` | 587, 465 | People's programs send, after signing in over TLS |
| `imaps`, `pop3s` | 993, 995 | People's programs read |

A session is a stream of bytes over NATS, each piece answered once it was taken in, so one that breaks off is noticed at both ends. When Axiom does not answer, senders are told *try again later*, and nothing is accepted that is not stored.

**Port 25 checks each message** and writes what it found into an `Authentication-Results` header (one a stranger wrote under our name is removed):
- SPF, DKIM and DMARC. A message its domain's DMARC policy of `quarantine` or `reject` disowns goes to *Junk* with the reason in `X-Axiom-Junk`; so does one with no readable author or two, one whose domain has no policy but whose SPF forbids the server, and one from an address on the DNS blocklist when one is named (`--blocklist`). Nothing is refused for these, since forwarded mail often fails them. What cannot be looked up now counts for nothing either way.
- Limits: 25 MB and 100 people a message; 1,000 connections, 30 from one address, 500 messages an hour from one; 10 addresses that are not here end a connection's guessing; 5 minutes of silence end it; 50 servers passed is a loop.

Behind the port forwarder it reads whom a connection is for from the PROXY header (`--proxy-from`), which those addresses must send. Its certificate is read again when the file changes. Forge's deploy makes its container (`forge/documentation/Deployment.md` › *Receiving mail*); *Monitoring* lists it as *Mail server* when there is one.

## Phones and mail programs
A **device password** opens one mailbox for reading and sending. Axiom makes it (120 random bits), shows it once and keeps only its SHA-256. `mailbox.addPassword` is a live call and never a tool, so no model sees one. A personal mailbox's are made by its person alone, a shared one's by the mail administrators; either may remove them, which signs the device out within 15 seconds, as turning the mailbox off does.

A page shows them with the `mail.devices` component (forge 23h-4), bound to a mailbox of the `mail.service` query. It asks for the password itself, with `live.call` and its `secret` set, whose answer DevTools' Live tab does not record, and shows it once beside the server names and ports to type.

- **Lockouts**: 10 wrong passwords for a mailbox from one address, or 50 from an address, lock it out for 15 minutes; counted in JetStream, so a restart forgets none.
- **IMAP** is Axiom's own IMAP server (Forge's `imapstore`), **POP3** `mailstore/pop3store`: the INBOX as it was at sign-in, a deletion moving to *Trash* on `QUIT`.
- **Sending** goes the same way as from Axiom (`Sender`, `Take`, the deployment's connection; Forge's `axiom.Submit`): every address in From and Sender must be the mailbox's. Bcc is taken out, a missing date or id added. The program files its own copy in *Sent*. When the service takes a message for some people only, word of the others comes to the INBOX.

## What is read
- **`mail.service`** (a live query for any member): the caller's tenant's domains, their state, and their own mailboxes; every mailbox, shared ones too, for a mail administrator. A tenant cannot read the record itself.
- **`mail.tenants`**: tenants to choose from, for who may turn mail on.

## Trying it and tests
`go test ./features/mailhosting/... ./features/mailservice ./features/mailfront/... ./features/mailstore/...`. By hand: the root tenant with a `dnstest.zones` and a `hosttest.mail` connection, and Forge's `forge mailservice`, `forge mailbox` and `forge hosttest`.

Not yet run against real Azure, nor received a message from the internet.
