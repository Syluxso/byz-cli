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
refuses to send it unless its `iss` is the profile's issuer and it has not
expired. A dev token is never attached to a prod request.

`byz logout` forgets the profile's token.

## Commands

```text
byz profile list | use <name>
byz login [--email] [--password-stdin] | logout | whoami

byz org list | show <id|slug> | create --name [--slug]
byz tenant list --org <id|slug>
byz user create --org <id|slug> [--tenant <id|slug>] --email [--name]
                [--password-file F | --password-stdin]          (prompted when neither)

byz client list   --org <id|slug>
byz client show   --org <id|slug> <client-id>
byz client create --org <id|slug> --client-id --name [--type confidential|public]
                  [--tenant] [--app-base-url] [--secret-file F [--force]]
byz client update --org <id|slug> <client-id> --app-base-url URL

byz email sender set  --org <id|slug> --provider mailersend|sendgrid --from-email [--from-name]
                      [--brand-name] (--key-file F | --key-stdin)
byz email sender show --org <id|slug>

byz pay config set  --client-id --secret-file F (--secret-key-file F | --secret-key-stdin)
                    [--mode test|live] [--publishable-key pk_...] [--webhook-secret-file F] [--tenant]
byz pay config list --client-id --secret-file F
```

Secrets never come from a flag value and are never printed:

- IAM returns a confidential client's secret once. `client create` writes it to
  `--secret-file` (a new file, mode 600) and prints only the path.
  `client show` cannot print it: IAM does not return it again.
- `user create` takes the password from a prompt, a file or stdin.
- `email sender set` reads the provider key from a file or stdin. The read-back
  shows `keyHint`, `fromEmail` and `fromName` only.
- `pay config set` reads the Stripe secret key from a file or stdin. The
  read-back shows `secretKeyHint` only.

### Why pay takes a client, not your login

byz-pay accepts provider keys only from a service (`client_credentials`) token
and saves them under that token's org. An operator token is refused. So
`byz pay config` signs in as the org's confidential client through the
profile's IAM, using the `--secret-file` that `client create` wrote, then calls
the profile's pay URL:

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
| `user create` | IAM `POST /api/v1/admin/iam/orgs/{orgId}/users` (needs byz-iam `feat/admin-org-user`) |
| `client` | IAM `GET`/`POST /api/v1/admin/iam/orgs/{orgId}/clients`, `PATCH .../clients/{id}` |
| `email sender` | notifications `GET`/`POST /api/v1/admin/email-config` |
| `pay config` | IAM `POST /api/v1/oauth/token`, then pay `GET`/`POST /api/v1/provider-configs` |

byz never opens a database.

## Not here yet

- Rotating a client secret. IAM has `POST .../clients/{id}/rotate-secret`; a
  `byz client rotate-secret` that writes to a new `--secret-file` is the next
  command to add.
- The first operator on a fresh IAM. That stays a one-time local bootstrap.
  After it, `byz login` and IAM's operator create endpoint cover the rest.
- `notifications.dev.byzantineapp.dev` has no DNS record or certificate yet, so
  `email` commands on the dev profile fail until it does.

Tracked on the Byzantine board as BYZ-38.
