# Virgin Hub 5 Management API

An unofficial, local-network management API for the Virgin Media Hub 5 (Sagemcom F3896LG). This repository is the starting point for documenting and building tooling around the Hub 5 admin API.

## Current status

The [`openapi/openapi.json`](openapi/openapi.json) spec was extracted from the Hub 5 admin UI JavaScript bundle. It lists 82 paths and 119 operations. Request bodies and selected responses are inferred from how the UI constructs requests and reads responses; they have not all been verified against authenticated API traffic.

The public Go package and `hub5` CLI support authenticated reads for system info, IPv4 DHCP settings, connected devices, and arbitrary GET paths. The CLI also has a guarded DHCP update command. Read operations have been confirmed against firmware `LG-RDK_13.7.3-2509.5`; the DHCP update has not been sent to a Hub.

The initial bundle came from firmware `LG-RDK_13.7.3-2509.5`. The API is undocumented, firmware-specific, and may change. No write requests were sent while preparing this spec.

## API basics

- Default local base URL: `https://192.168.0.1/rest/v1`
- Authentication: bearer token from `POST /user/login`
- The Hub allows one admin session at a time. Close or log out of the admin UI before using another authenticated client.
- The Hub uses a self-signed certificate. Clients should handle trust explicitly and avoid sending credentials over an untrusted network.
- The Go client uses HTTP/1.1 because this firmware emitted malformed HTTP/2 frames after otherwise successful responses.

Use this only with a Hub you own or are authorized to manage. Do not commit passwords, session tokens, device serials, or MAC addresses.

## Build

Requires Go 1.26 or newer.

```sh
go build -o dist/hub5 ./cmd/hub5
```

GitHub Actions builds Linux, macOS, and Windows archives for amd64 and arm64 on pushes to `main` and pull requests. To publish a release, push a semantic version tag such as `v0.2.0`; Actions builds the same archives, attaches SHA-256 checksums, and creates GitHub release notes from commits and merged pull requests since the previous release. The CLI's `--version` output uses the tag version.

## Use

```sh
./dist/hub5 --help
./dist/hub5 info
./dist/hub5 dhcp
./dist/hub5 devices
./dist/hub5 devices --all
./dist/hub5 get /network/ipv4/info
./dist/hub5 endpoints
```

`hub5 get PATH` and `hub5 set METHOD PATH` use the embedded OpenAPI document to match the operation and validate path/query parameters and JSON request bodies. Each operation has an `x-risk` label (`read-only`, `normal`, `disruptive`, or `destructive`); `set` uses that label to decide which confirmation flag is required. It previews validation without sending a request; add `--apply` to send a normal write, `--confirm-disruption` for disruptive changes, or `--confirm-destructive` for destructive changes. Run `hub5 endpoints` to list operations and risk labels.

Generic `set` refuses IPv4 DHCP writes and directs users to `dhcp set`, which also checks the proposed pool against the Hub's current allowed and blocked ranges.

```sh
./dist/hub5 set PUT /network/dns --body-file dns.json
./dist/hub5 set PUT /network/dns --body-file dns.json --apply --confirm-disruption
```

Use `--body-file` for sensitive values so JSON does not end up in shell history or process listings.

Most request and response schemas were inferred from the Hub's UI bundle and are not exhaustively verified. Validation therefore reflects the current spec and can be incomplete or overly strict if the inferred schema differs from the firmware.

`dhcp set` is dry-run by default. It reads the current settings, preserves unspecified fields, validates the proposed pool, and prints a change preview:

```sh
./dist/hub5 dhcp set --lease-seconds 43200
```

To send a lease-only update, add `--apply`. Changing the pool, subnet mask, or DHCP server state can briefly interrupt connectivity and may delete port-forward, port-filter, DMZ, and DHCP reservation rules; those changes require both `--apply` and `--confirm-disruption`:

```sh
./dist/hub5 dhcp set --start-address 192.168.0.20 --end-address 192.168.0.200
./dist/hub5 dhcp set --start-address 192.168.0.20 --end-address 192.168.0.200 --apply --confirm-disruption
```

The command does not reboot the Hub. Check `hub5 dhcp` after applying a change.

The CLI prompts for the Hub admin password without echoing it. For scripting, set `HUB5_PASSWORD`; do not put the password directly in command-line arguments. The Hub certificate is self-signed, so either provide a trusted PEM certificate with `--ca-cert` / `HUB5_CA_CERT`, or explicitly opt out of TLS verification with `--insecure` / `HUB5_INSECURE=1` on a trusted LAN.

The default URL is `https://192.168.0.1/rest/v1`; override it with `--url` or `HUB5_URL`.

## Development

```sh
go build ./cmd/hub5
```

The API is unofficial, firmware-specific, and may change. The DHCP command provides extra live range validation; other writes use the request validation and risk labels in the OpenAPI spec.
