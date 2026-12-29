# byz-cli

Operator command line for a Byzantine install. It creates orgs, IAM clients,
email senders and pay keys on the install you name, and only there.

Binary name is `byz`. Module `github.com/Syluxso/byz-cli`. The main package is
`cmd/byz`, so `go install` names the binary `byz`:

```bash
go install github.com/Syluxso/byz-cli/cmd/byz@latest
```

From a checkout of this repository:

```bash
go install ./cmd/byz
byz --version
```

Go 1.26 or newer. Run the checks with `go test ./...`.

There is no local cache and no MCP server. Every command calls the install,
and fails if the install is down.

## Profiles

A profile names one install: its IAM, notifications and pay URLs together.

| Profile | IAM | Notifications | Pay |
| --- | --- | --- | --- |
| `dev` | `https://iam.dev.byzantineapp.dev` | `https://notifications.dev.byzantineapp.dev` | `https://api.dev.byzantineapp.dev/pay` |
| `prod` | `https://iam.byzantineapp.dev` | `https://notifications.byzantineapp.dev` | `https://api.byzantineapp.dev/pay` |

byz picks the profile from `--profile`, then `BYZ_PROFILE`, then the current
profile set by `byz profile use <name>`. With none of those it exits 1 before
making any call. There is no fallback to prod.

Every command that reaches an install prints the profile and its IAM host on
its first line:

```text
$ byz --profile dev whoami
profile dev (--profile)  iam https://iam.dev.byzantineapp.dev
  iam            https://iam.dev.byzantineapp.dev
  notifications  https://notifications.dev.byzantineapp.dev
  pay            https://api.dev.byzantineapp.dev/pay
  login client   byz-admin
token          good: you@example.com, org ..., until 2026-12-29 09:00
```

`~/.byz/config.yaml` holds `current` and may change a built-in profile's
fields or add a profile:

```yaml
current: dev
profiles:
  local:
    iam: http://localhost:8082
    notifications: http://localhost:8081
    pay: http://localhost:8231
    loginClient: byz-admin     # default byz-admin, the admin console's client
    issuer: http://localhost:8082  # default: the iam URL
```

`BYZ_HOME` moves `~/.byz`.

## Login and tokens

```bash
byz --profile dev login --email you@example.com        # password prompted
```

`byz login` signs in to the profile's IAM through its login client and saves
the token in `~/.byz/credentials.json` (mode 600) under the profile's name.
One token per profile. A token is looked up by profile name only, and byz
refuses to send it unless its `iss` is the profile's issuer, it has an `exp`
still in the future, and (for operator commands) its `client_id` is that
profile's login client, `byz-admin`. A pay service token is checked for `iss`
and `exp` only: its `client_id` is the org's confidential client. A dev token
is never attached to a prod request. Profile URLs are `https`, except `http`
on localhost. The issuer's host must be the IAM host.

`byz logout` forgets the profile's token.

## Commands

```text
byz profile list | use <name>
byz login [--email] [--password-stdin] | logout | whoami

byz org list | show <id|slug> | create --name [--slug]
byz tenant list --org <id|slug>
byz user password --org <id|slug> --user <uuid>
                  [--password-file F | --password-stdin]        (prompted when neither)

byz client list   --org <id|slug>
byz client show   --org <id|slug> <client-id>
byz client create --org <id|slug> --client-id --name [--type confidential|public]
                  [--tenant] [--app-base-url] [--secret-file F [--force]]
byz client update --org <id|slug> <client-id> --app-base-url URL
byz client rotate-secret --org <id|slug> <client-id> --secret-file F [--force]

byz email sender set  --org <id|slug> --provider mailersend|sendgrid --from-email [--from-name]
                      [--brand-name] (--key-file F | --key-stdin)
byz email sender show --org <id|slug>

byz pay config set  --client-id --secret-file F (--secret-key-file F | --secret-key-stdin)
                    [--mode test|live] [--yes] [--publishable-key pk_...] [--webhook-secret-file F] [--tenant]
byz pay config list --client-id --secret-file F

byz env [KEY | path] [-s service] [--dir D] [--file F] [--stdin]
```

There is no command that deletes an org, a client, a tenant, or a user.
Create and update only. `email sender set`, `pay config set`, and `byz env`
overwrite the current value; that is an update. `byz env` keeps the previous
file as `<file>.bak`, which is a full copy.

Secrets never come from a flag value and are never printed:

- IAM returns a confidential client's secret once. `client create` writes it to
  `--secret-file` (a new file, mode 600) and prints only the path.
  `client show` cannot print it: IAM does not return it again.
- `user password` takes the new password from a prompt, a file or stdin.
  There is no user-create command: the deployed IAM has no such route.
- `client rotate-secret` writes the new secret to a new `--secret-file`
  (mode 600) and prints only the path.
- `email sender set` reads the provider key from a file or stdin. The read-back
  shows `keyHint`, `fromEmail` and `fromName` only.
- `pay config set` reads the Stripe secret key from a file or stdin. The
  read-back shows `secretKeyHint` only.

### Env files on the host: byz env

`byz env` runs on the box a service runs on and edits that service's env
file directly. It needs no profile and makes no network call.

```text
byz env                    list the keys the file sets (names only)
byz env KEY                print KEY's value
byz env KEY --stdin        set KEY to stdin's first line
byz env path               print the env file's full path
```

A value is never `KEY=VALUE` on the command line. That would put it in shell
history. `--stdin` reads the first line.

The file is `--file`, else the service's file under `--dir` (default
`/opt/services`, or `$BYZ_SERVICES_DIR`): `<dir>/<service>/<service>.env`, then
`<dir>/<service>/.env`. The service is `--service`/`-s`, else `$BYZ_SERVICE`,
else the folder you are in when it is under `<dir>`:

```bash
cd /opt/services/byz-pay
sudo byz env PORT                 # 8231
printf '%s\n' test | sudo byz env PAY_DEFAULT_MODE --stdin
sudo byz env -s iam path          # /opt/services/iam/iam.env or /opt/services/iam/.env
```

A set rewrites only that key's line (a new key is appended), keeps the old file
as `<file>.bak`, swaps the new file in with a rename, and keeps the file's mode
and owner. Values are quoted so `start.sh` (`set -a; . file`) reads back exactly
what was set. The service reads its env only at start, so byz prints the
`supervisorctl restart` to run. Env files are root-only: run byz with `sudo`.

byz does not create an env file. A Spring Boot service is covered when its
start script sources an env file the same way. If its settings live in the
supervisor config instead, point `--file` at a sourced file or move them into one.

### Why pay takes a client, not your login

byz-pay accepts provider keys only from a service (`client_credentials`) token
and saves them under that token's org. An operator token is refused. So
`byz pay config` signs in as the org's confidential client through the
profile's IAM, using the `--secret-file` that `client create` wrote, then calls
the profile's pay URL.

The dev profile refuses a live Stripe key (`--mode live`, or a secret that
starts with `sk_live_` or `rk_live_`) before any pay call. Any other profile
saves a live key only when `--yes` is passed.

```bash
byz --profile dev client create --org swell --client-id swell-api --name "Swell API" --secret-file ./swell-api.secret
byz --profile dev pay config set --client-id swell-api --secret-file ./swell-api.secret \
    --secret-key-file ./stripe-test.key --publishable-key pk_test_...
```

## The APIs it calls

| Command | Call |
| --- | --- |
| `login` | IAM `POST /api/v1/login` |
| `whoami` | IAM `GET /api/v1/admin/iam/ping` |
| `org` | IAM `GET`/`POST /api/v1/admin/iam/orgs` |
| `tenant list` | IAM `GET /api/v1/admin/iam/orgs/{orgId}/tenants` |
| `user password` | IAM `POST /api/v1/admin/iam/orgs/{orgId}/users/{userId}/password` |
| `client` | IAM `GET`/`POST /api/v1/admin/iam/orgs/{orgId}/clients`, `PATCH .../clients/{id}`, `POST .../clients/{id}/rotate-secret` |
| `email sender` | notifications `GET`/`POST /api/v1/admin/email-config` |
| `pay config` | IAM `POST /api/v1/oauth/token`, then pay `GET`/`POST /api/v1/provider-configs` |

byz never opens a database.

## Not here yet

- The first operator on a fresh IAM. That stays a one-time local bootstrap.
  Every install still needs a public `byz-admin` client before `byz login` works.
- IAM itself does not yet reject an admin call whose token was issued to some
  other client. byz refuses to send such a token. The server should too.
  After it, `byz login` and IAM's operator create endpoint cover the rest.
- `notifications.dev.byzantineapp.dev` has no DNS record or certificate yet, so
  `email` commands on the dev profile fail until it does.

Tracked on the Byzantine board as BYZ-38.
