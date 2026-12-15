# Virgin Hub 5 Management API

An unofficial, local-network management API for the Virgin Media Hub 5 (Sagemcom F3896LG). This repository is the starting point for documenting and building tooling around the Hub 5 admin API.

## Current status

The [`openapi/openapi.json`](openapi/openapi.json) spec was extracted from the Hub 5 admin UI JavaScript bundle. It lists 82 paths and 119 operations. Request bodies and selected responses are inferred from how the UI constructs requests and reads responses; they have not all been verified against authenticated API traffic.

The public Go package and `hub5` CLI currently support authenticated read-only requests for system info, IPv4 DHCP settings, connected devices, and arbitrary GET paths. The read commands have been confirmed against firmware `LG-RDK_13.7.3-2509.5`. The CLI logs in for each command and logs out afterward to release the Hub's single admin session.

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

## Use

```sh
./dist/hub5 --help
./dist/hub5 info
./dist/hub5 dhcp
./dist/hub5 devices
./dist/hub5 devices --all
./dist/hub5 get /network/ipv4/info
```

The CLI prompts for the Hub admin password without echoing it. For scripting, set `HUB5_PASSWORD`; do not put the password directly in command-line arguments. The Hub certificate is self-signed, so either provide a trusted PEM certificate with `--ca-cert` / `HUB5_CA_CERT`, or explicitly opt out of TLS verification with `--insecure` / `HUB5_INSECURE=1` on a trusted LAN.

The default URL is `https://192.168.0.1/rest/v1`; override it with `--url` or `HUB5_URL`.

## Development

```sh
go build ./cmd/hub5
```

The API is unofficial, firmware-specific, and may change. No configuration write commands are implemented yet.
