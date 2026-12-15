# CLI usage

The `hub5` CLI manages a Hub through its local HTTPS REST API. Examples use `hub5` to mean the binary is on your `PATH`; otherwise use `./dist/hub5`. Run commands from a trusted network with the Hub's administrator password. The Hub allows one administrator session at a time; log out of its web UI first.

## Build

```sh
go build -o dist/hub5 ./cmd/hub5
```

Tagged releases publish archives for Linux, macOS, and Windows on amd64 and arm64. Download the matching archive from the GitHub Releases page, verify it with `checksums.txt`, then extract the `hub5` executable. Linux `.deb`, `.rpm`, `.apk`, and Arch Linux packages are also attached. Homebrew, Scoop, WinGet, NUR, AUR, Chocolatey, and Snapcraft release integrations are configured but await their registry credentials and account setup. See the [distribution status and setup](distribution.md).

## Authentication and connection options

Interactive commands prompt for the Hub password without echoing it. For automation, supply `HUB5_PASSWORD` through a secrets manager or other secure environment mechanism. Avoid shell history and process arguments for passwords and sensitive request bodies.

Global flags apply to all commands:

| Flag | Environment variable | Purpose |
| --- | --- | --- |
| `--url URL` | `HUB5_URL` | API base URL; defaults to `https://192.168.0.1/rest/v1`. |
| `--ca-cert FILE` | `HUB5_CA_CERT` | PEM certificate to trust for the Hub. |
| `--insecure` | `HUB5_INSECURE=1` | Skip TLS certificate verification. Use only on a trusted LAN. |

Example:

```sh
./dist/hub5 --url https://192.168.0.1/rest/v1 --insecure info
```

## Read commands

```sh
hub5 info                         # Hub model and firmware
hub5 dhcp                         # IPv4 DHCP settings
hub5 devices                      # Connected devices
hub5 devices --all                # Include known, disconnected devices
hub5 get /network/ipv4/info       # Any documented GET operation
hub5 get '/network/hosts?connectedOnly=true'
hub5 endpoints                    # Methods, paths, summaries, and risk labels
```

`get` checks the method, path, query parameters, and any path parameters against `openapi/openapi.json` before making an authenticated request. Replace template segments such as `{ruleId}` with the identifier used by your Hub.

## Generic writes

`set` supports documented `POST`, `PUT`, `PATCH`, and `DELETE` operations. It validates the operation and JSON body locally, then prints a dry-run result. No password prompt or Hub request occurs during validation-only runs.

Use `--body-file` for JSON bodies, especially when they contain passwords or other secrets:

```sh
hub5 set PUT /network/dns --body-file dns.json
```

Add `--apply` to send a normal write. The OpenAPI operation's `x-risk` label controls extra confirmation:

| Risk label | Meaning | Required flags to send |
| --- | --- | --- |
| `read-only` | Does not modify Hub state. | Not accepted by `set`. |
| `normal` | A write not marked disruptive or destructive. | `--apply` |
| `disruptive` | Could interrupt connectivity or access. | `--apply --confirm-disruption` |
| `destructive` | Deletes or resets state or credentials. | `--apply --confirm-destructive` |

For example, changing DNS is marked disruptive:

```sh
hub5 set PUT /network/dns --body-file dns.json
hub5 set PUT /network/dns --body-file dns.json --apply --confirm-disruption
```

IPv4 DHCP writes are intentionally blocked in generic `set`; use `dhcp set` for its additional live pool checks. The operation list and risk labels are maintained in `openapi/openapi.json`.

## IPv4 DHCP

`dhcp set` reads the current DHCP configuration, preserves fields not supplied, checks the proposed lease pool against the Hub's allowed and blocked ranges, and previews the fields that would change:

```sh
hub5 dhcp set --lease-seconds 43200
hub5 dhcp set --start-address 192.168.0.20 --end-address 192.168.0.200
```

The command is dry-run by default. A lease-time-only change requires `--apply`. A pool, subnet mask, or server-state change also requires `--confirm-disruption` because it can briefly interrupt connectivity and may delete port-forward, port-filter, DMZ, and DHCP reservation rules:

```sh
hub5 dhcp set --lease-seconds 43200 --apply
hub5 dhcp set --start-address 192.168.0.20 --end-address 192.168.0.200 --apply --confirm-disruption
hub5 dhcp set --disable                 # preview
hub5 dhcp set --disable --apply --confirm-disruption
```

The DHCP command does not reboot the Hub. Check `hub5 dhcp` after applying a change.

## Validation limits

The OpenAPI inventory and many schemas were inferred from the Hub's UI bundle. Local validation catches undocumented operations and request shapes that differ from the current spec, but the Hub's actual behavior may differ. A request that passes validation is not guaranteed to be accepted. Review the request body and required confirmations before applying any write.
