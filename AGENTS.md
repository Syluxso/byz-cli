## byz-cli

Operator CLI for a Byzantine install. Read README.md first.

- `cmd/byz` is the main package so the binary is named `byz`.
- `internal/cli` wires the cobra commands. A command that reaches an install
  calls `target` (pick and print the profile) before any HTTP, then
  `operator` (that profile's own token, issuer and expiry checked).
- `internal/api` is the HTTP client. It knows no hostnames; every base URL
  comes from the profile.
- `internal/config` is `~/.byz/config.yaml` and `~/.byz/credentials.json`.

Rules:

- No profile means exit 1 and no HTTP call. Never add a default profile.
  `byz env` is the one exception: it edits a local env file (`internal/envfile`)
  on the host it runs on and makes no network call.
- Tokens are looked up by profile name only. Never by host.
- An operator token is sent only when `iss` is the profile issuer, `exp` is
  present and still in the future, and `client_id` is the profile login
  client (`byz-admin`). Pay service tokens are checked for `iss` and `exp` only.
- Profile URLs are https. http is only for localhost and 127.0.0.1. The
  issuer host must be the IAM host. A redirect that would carry a token onto
  another host or scheme is refused.
- Secrets come from a file or stdin, never a flag value, and are never printed.
  `byz env` takes a new value from `--stdin` only, never `KEY=VALUE`.
- No delete, remove, or destroy command. Create and update only.
- The dev profile refuses a live Stripe key. Any other profile needs `--yes`.
- No database access. Admin APIs only.

Tests: `go test ./...`. `internal/cli/fake_test.go` is a fake install (IAM,
notifications, pay on one server) that records every request.

Tracked on the Byzantine Gears board as BYZ-38.
