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
- Secrets come from a file or stdin, never a flag value, and are never printed.
- No database access. Admin APIs only.

Tests: `go test ./...`. `internal/cli/fake_test.go` is a fake install (IAM,
notifications, pay on one server) that records every request.

Tracked on the Byzantine Gears board as BYZ-38.
