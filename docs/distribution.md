# Release and package distribution

Releases use GoReleaser (`.goreleaser.yaml`) and are created when a `v*.*.*` tag is pushed. GoReleaser builds Linux, macOS, and Windows archives for amd64 and arm64, plus Linux `deb`, `rpm`, `apk`, and Arch Linux packages. The package files and SHA-256 checksums are attached to the GitHub release.

## Package manager integrations

The GoReleaser configuration includes the applicable package manager integrations below. Automated publishing to external registries remains disabled where credentials or registry approval are still needed. The v0.1.1 Homebrew cask and Scoop manifest are in their public repositories.

| Ecosystem | GoReleaser integration | Current setup | Needed to publish |
| --- | --- | --- | --- |
| Homebrew | Cask | v0.1.1 is published in the public [lexwebb/homebrew-tap](https://github.com/lexwebb/homebrew-tap); future releases are configured to update it | Updates publish automatically from the next tagged release. |
| Scoop | Bucket manifest | v0.1.1 is published in the public [lexwebb/scoop-bucket](https://github.com/lexwebb/scoop-bucket); future releases are configured to update it | Updates publish automatically from the next tagged release. |
| WinGet | Manifest pull request | Configured to create a version branch in [lexwebb/winget-pkgs](https://github.com/lexwebb/winget-pkgs) and propose it to Microsoft's `master` branch | GoReleaser will open a draft PR on the next tagged release; Microsoft must review and merge each PR. |
| Nix | NUR package | Package is in [lexwebb/nur-packages](https://github.com/lexwebb/nur-packages); registration is proposed in [NUR PR #1326](https://github.com/nix-community/NUR/pull/1326) | GoReleaser will update the package repo on the next tagged release. NUR maintainers still need to merge the registration PR. |
| Arch Linux | AUR binary package | AUR package metadata configured | Register `hub5-bin` on AUR, add an AUR SSH deploy key as the `AUR_PRIVATE_KEY` Actions secret, and enable `aurs[].skip_upload`. |
| Chocolatey | Chocolatey package | Built on Windows by a separate GoReleaser config and attached to GitHub Releases; store publishing is off | Reserve the package name, add the Chocolatey API key as `CHOCOLATEY_API_KEY`, and set `chocolateys[].skip_publish` to `false` in `.goreleaser-chocolatey.yaml`. |
| Snap Store | Snap | Snap artifact is built by tagged releases; store publishing is off | Reserve the `hub5` snap name, configure Snapcraft store credentials, and set `snapcrafts[].publish` to `true`. |

The `nfpms` section creates `.deb`, `.rpm`, `.apk`, and Arch packages. They are attached to GitHub Releases; hosting signed apt/yum repositories would require a separate repository service and signing-key setup.

GoReleaser also supports some destinations that are not enabled here:

- **npm** publishing is a GoReleaser Pro feature and would add a JavaScript package wrapper around this native Go CLI.
- **Krew** is for Kubernetes plugins; `hub5` is not a Kubernetes plugin.
- **Flatpak** targets desktop application distribution and is a poor fit for this terminal-only CLI.
- Cloudsmith, Gemfury, HTTP upload, Artifactory, and similar destinations are artifact/package hosting services. They can be added if we choose a specific repository and format there.

## Required Actions secrets

The release workflow uses the automatically provided `GITHUB_TOKEN` only for this repository's GitHub Release. Cross-repository publishing uses `PACKAGE_GITHUB_TOKEN`, a fine-grained token scoped only to the public tap, bucket, WinGet fork, and NUR package repositories, with Contents and Pull requests write permissions. The current token is saved in Proton Pass and expires 14 January 2027; rotate it in Proton Pass and update the Actions secret before expiry. Other registries need their own credentials listed above.

GoReleaser's Homebrew cask support is the current method for distributing prebuilt binaries; the legacy Homebrew formula publisher has been deprecated. Unsigned macOS binaries can trigger Gatekeeper. The project currently does not pay for Apple signing and notarization, so users may need to assess the downloaded binary themselves; the release does not disable macOS quarantine.
