# Virgin Hub 5 Management API

An unofficial Go client and CLI for the local management API on the Virgin Media Hub 5 (Sagemcom F3896LG). The API is undocumented and may change with firmware updates.

## Project status

The [OpenAPI document](openapi/openapi.json) describes 82 paths and 119 operations extracted or inferred from the Hub's admin UI bundle. The Go client and CLI use the embedded spec to discover operations and validate request methods, parameters, and JSON bodies. Most schemas are inferred from UI code and have not been verified against live authenticated responses.

Read commands and the DHCP settings response have been confirmed against firmware `LG-RDK_13.7.3-2509.5`. IPv4 DHCP writes have a dry-run preview and additional live range checks; no DHCP write has been sent to a Hub.

## Build and install

Build locally with Go 1.26 or newer:

```sh
go build -o dist/hub5 ./cmd/hub5
```

Tagged [GitHub releases](https://github.com/lexwebb/virgin-hub-5-management-api/releases) include Linux, macOS, and Windows archives for amd64 and arm64, Linux packages, SHA-256 checksums, and generated release notes. Package-manager setup for Homebrew, Scoop, WinGet, Nix, AUR, Chocolatey, and Snap is tracked in the [distribution guide](docs/distribution.md). See the [CLI guide](docs/cli.md) for download and install instructions.

### Install from a package manager

macOS with the public [Homebrew tap](https://github.com/lexwebb/homebrew-tap):

```sh
brew tap lexwebb/tap
brew install --cask hub5
```

Windows with the public [Scoop bucket](https://github.com/lexwebb/scoop-bucket):

```powershell
scoop bucket add hub5 https://github.com/lexwebb/scoop-bucket
scoop install hub5
```

Linux with Nix flakes from the public [NUR package repository](https://github.com/lexwebb/nur-packages):

```sh
nix profile install github:lexwebb/nur-packages#hub5
```

On Windows, install through WinGet after Microsoft's first manifest review is merged:

```powershell
winget install --id lexwebb.hub5 --exact
```

Linux packages for Debian, Fedora/RHEL, Alpine, and Arch Linux, plus a Snap package, are attached to the [GitHub Releases](https://github.com/lexwebb/virgin-hub-5-management-api/releases) page. Windows and macOS archives are available there too. See the [distribution guide](docs/distribution.md) for the current status of other registries.

## Quick start

```sh
./dist/hub5 --help
./dist/hub5 info
./dist/hub5 dhcp
./dist/hub5 devices
./dist/hub5 endpoints
./dist/hub5 get /network/ipv4/info
```

The CLI prompts for the Hub admin password without echoing it. For automation, set `HUB5_PASSWORD` through a secure environment mechanism; never put it in command-line arguments. The Hub uses a self-signed TLS certificate. Set `--ca-cert` / `HUB5_CA_CERT` to verify it, or use `--insecure` / `HUB5_INSECURE=1` only on a trusted LAN.

The default API URL is `https://192.168.0.1/rest/v1`. Override it with `--url` or `HUB5_URL`. The Hub allows one admin session at a time, so close or log out of the admin UI before running an authenticated command.

## API and safety notes

- Use this project only with a Hub you own or are authorized to manage.
- Generic `set` validates requests using the embedded OpenAPI schema and defaults to validation-only. Sending a request requires `--apply` and, depending on its `x-risk` label, an additional confirmation flag.
- Use `dhcp set` for IPv4 DHCP changes. It preserves unspecified settings and checks the pool against the Hub's current allowed and blocked ranges.
- Request and response schemas are incomplete or inferred; passing validation does not guarantee that the Hub will accept a request or that the result matches expectations.
- The client uses HTTP/1.1 because the tested firmware emitted malformed HTTP/2 frames after successful responses.
- Do not commit passwords, session tokens, device serials, or MAC addresses.

## Development

```sh
gofmt -w client.go internal/cli/*.go openapi/*.go cmd/hub5/*.go
golangci-lint run ./...
go build ./...
```

The original project code is licensed under [MIT](LICENSE). See [NOTICE.md](NOTICE.md) for the scope of that license and third-party ownership notices, and [AGENTS.md](AGENTS.md) for contributor guidance.
