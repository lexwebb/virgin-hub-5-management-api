# Repository guidance

## Project layout

- `client.go` is the public Go client.
- `cmd/hub5` and `internal/cli` contain the CLI.
- `openapi/openapi.json` is the endpoint and risk-label source of truth; `openapi/catalog.go` embeds and validates it.
- `docs/cli.md` is the full CLI reference. Keep the README as a concise project overview.

## Endpoint and risk changes

- Keep generic CLI discovery and request validation spec-driven. Avoid one-off endpoint wrappers where the OpenAPI catalog describes the operation.
- Every OpenAPI operation must have an `x-risk` value: `read-only`, `normal`, `disruptive`, or `destructive`. Review the effect of every write before choosing a label.
- Keep IPv4 DHCP writes on the specialized `dhcp set` path; generic writes must not bypass its live pool validation and disruption confirmation.
- When command behavior or flags change, update `docs/cli.md` and the README summary.
- Most schemas are inferred. Mark uncertainty accurately and do not describe an operation as live-verified unless it was verified against a Hub.

## Credentials and live Hub access

- Never add passwords, session tokens, MAC addresses, serial numbers, or private network details to tracked files, examples, or logs.
- Do not send a configuration write to a live Hub unless the user explicitly requests that exact operation and values. Local validation and dry runs are safe.
- Use `--body-file` for sensitive request bodies; do not recommend passwords in command-line arguments.

## Build and release

- Format changed Go files and run `golangci-lint run ./...` and `go build ./...` before completing code changes.
- Release tags use semantic versions beginning with `v` (for example `v0.2.0`). GitHub Actions builds the six supported OS/architecture targets and creates release notes and checksums.
- Keep release and package-manager documentation in sync with the workflows and taps actually configured.
