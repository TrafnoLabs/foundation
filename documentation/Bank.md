# Bank accounts

Reading a person's own bank accounts (`backend/features/bank`, forge 83b): one contract, `bank.accounts@1`, whichever service reaches the bank, so that a budget (or anything after it) reads every bank the same way.

## Built in forge 83b-1

Built 2026-12-28.

### The contract

**It only reads.** No operation moves money and none gives an account's whole number; `contracttest.CheckType` refuses a type that has more contracts than this one, or gives more than the last four digits.

| Operation | What it gives |
|---|---|
| `check` | whether the sign-in still holds |
| `accounts.list` | the bank's name, and each account's id, name, kind, last digits, currency, balance, what can be spent, and when the bank said so |
| `transactions.sync {cursor?}` | `added`, `changed` and `removed` since the cursor, the next `cursor`, `more` while another page follows, `preparing` while the service still fetches what came before the sign-in |

- Money in is above zero, money out below, and what is owed on a card or a loan is a balance below zero, whatever way round the service has it. Amounts are exact decimals as text.
- **A pending line that settles** comes as a new line whose `settles` names the pending one: a reader keeps one record for both. One that is dropped is in `removed`.
- An unknown cursor is `invalid`: read again from the beginning. A bank that wants its person again is `auth`, and nothing kept is lost by it.

### The types

- **Plaid** (`bank.plaid`, `bank/plaid`): the tenant's own `clientId` and `secret`, sent in headers. The person signs in on Plaid's hosted page (`Connectors.md` › *Built in forge 83b-1*), so no bank password reaches Axiom and none of Plaid's script runs in it. Only the product *Transactions* is asked for, with two years (`plaid.History`, the most there is) of what came before. Signing in again renews the same sign-in, since each new one counts at Plaid. Balances are the ones Plaid holds, refreshed about once a day; asking the bank for newer ones costs money and is not done. Tests run against `plaid/plaidsim`.
- **The Bank test server** (`banktest.bank`, `bank/banktest`): a pretend bank in memory, scripted by `banktest.control@1` (post, change, settle, drop, ask to sign in again, fail, prepare, forget) and the `banktest.call` live call, which Forge's `forge banktest` drives. Connections that name the same `bank` share it. It forgets everything when its process ends.

A new type passes `contracttest.Run`, and is wired in `wiring/bank.go`.

### Who keeps what it gives

The Budget library app (`Budget.md` › *Built in forge 83b-1*). Whatever else keeps a bank's lines does the same three things: shows them only to people who sign in with a second step (`principal.secondStep()`, `RBAC.md`), keeps them closed to AI unless the person opens them, and erases them for good when asked (*Erase deleted records*, `Records.md`).
