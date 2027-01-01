# Secrets scripts

Scripts that keep the server's secrets in HashiCorp Vault (`documentation/Secrets.md`). They talk to Vault's HTTP API with `curl` and `jq`, as the operator. Values and tokens never go on a command line: values are read from stdin, and the token is passed to `curl` through a file descriptor.

Every script that talks to Vault needs `VAULT_ADDR` and your own `VAULT_TOKEN` (not the server's), and `jq`. `FOUNDATION_VAULT_MOUNT` (default `foundation`) and `FOUNDATION_VAULT_ROLE` (default `foundation`) choose the KV mount and AppRole when they differ from the defaults.

## Scripts

### `lib.sh` (sourced, not run)

Shared by every script here: the mount and role names, `need_vault` (checks the environment and `jq`), `vault_api METHOD PATH [JSON]` (prints the response body; returns 4 on a 404), and the walk over secret names used by `list.sh`.

### `init.sh`

Prepares Vault for the server. Safe to run again. It enables the KV v2 mount, writes the `foundation-server` policy (read the bootstrap bundle `server/*`; read and write `config/*` and the other server secrets, and the deployment's NATS keys under `nats/*`), enables AppRole with single-use SecretIDs, and creates `server/db-key` unless it exists. It prints the role ID for `serve --vault-role-id`. The policy is `<role>-server`, so a second server with its own `FOUNDATION_VAULT_MOUNT` and `FOUNDATION_VAULT_ROLE` can use the same Vault (`FOUNDATION_VAULT_POLICY` names another policy).

```sh
export VAULT_ADDR=http://127.0.0.1:8200 VAULT_TOKEN=<your token>
scripts/secrets/init.sh
```

### `list.sh`

Lists secrets with their versions, update times and writers. Never values.

```sh
scripts/secrets/list.sh          # every secret
scripts/secrets/list.sh server/  # the bootstrap bundle only
```

### `set.sh <name>`

Writes one secret, read from stdin (typed without echo at a terminal). The name must be `server/<name>` or `config/<scope>/...`. `server/db-key` is refused: use `rotate-db-key.sh`. Setting a `config/` value directly is for the Secrets editor or Settings, which keep the setting aware of it.

```sh
scripts/secrets/set.sh server/gemini-api-key < key.txt
pass show gemini | scripts/secrets/set.sh server/gemini-api-key
```

### `delete.sh <name>`

Deletes a secret's current version after a `y/N` prompt. Vault keeps earlier versions, so `vault kv undelete` restores it. Refuses `server/db-key`, which the server cannot start without.

```sh
scripts/secrets/delete.sh server/old-api-key
```

### `unseal.sh [server-url]`

Unseals a server started with `--vault-addr`. It makes a single-use SecretID wrapped for 120 seconds, posts the wrapping token and the role ID to the server's `/api/v1/bootstrap/unseal`, and waits. The default server is `http://localhost:8080`. It refuses unless the server is `sealed` or `degraded`.

```sh
scripts/secrets/unseal.sh                    # http://localhost:8080
scripts/secrets/unseal.sh https://axiom.example
```

### `rotate-db-key.sh [options]`

Rotates the database key: a new `server/db-key` version, with the JWT signing key and any still-sealed secret setting re-sealed under it, by `cli secrets rekey`. Stop the server first and start it again afterwards. Arguments are passed to the command, such as `--data-dir`. Needs `out/cli` (`scripts/build.sh`).

```sh
scripts/secrets/rotate-db-key.sh --data-dir ~/.foundation
```

### `vault-dev.sh [stop]`

Starts a development Vault in Docker on `:8200`: in memory, unsealed, with the known root token `dev-root-token`. Its data is lost when it stops. Prints nothing secret beyond the dev token. `stop` removes the container.

```sh
scripts/secrets/vault-dev.sh        # start, or say it is running
scripts/secrets/vault-dev.sh stop   # remove it
```

Development only: never point it at real secrets.
