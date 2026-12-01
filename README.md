## StreamingFast `sfreleaser`

> **Note** This tool is meant for StreamingFast usage and is not a generic release tool. If you like it, feel free to use it but your are not our main target.

This is a tool we use internally at StreamingFast to automate release process in a standardize way. The tool can support different language and variant. Currently supported project types:

- Language: `Golang`, Variant: `Application`
- Language: `Golang`, Variant: `Library`
- Language: `Rust`, Variant: `Library`
- Variant: `Chain`, any language: the release is only its tag, the repository's own workflows build from it. With `kind: application` (`global.kind`, `--kind`), it is a full GitHub release instead, see below

The `sfreleaser` usually simply wraps instructions for other tools, mainly:

- [goreleaser](https://goreleaser.com/)
- [gh](https://github.com/cli/cli#github-cli)
- [docker](https://docker.com)

The `sfreleaser release` usually builds the necessary artifacts, configures `goreleaser`, uploads extra artifacts if necessary and performs the release on GitHub in draft mode. You have then the possibility to review it and publish it.

### Chain variant

A `variant: chain` project is released by its own workflows, so by default (or with `kind: library`) `sfreleaser release` only checks the changelog and creates the tag. With `kind: application`, the release is a full GitHub release without any artifact built by `sfreleaser`: `release prepare` creates the draft release (notes from the changelog, marked as pre-release for a pre-release version) and `release publish` publishes it on the merge commit. The binaries are then uploaded by the repository's own workflow, once the release is published:

```yaml
global:
  kind: application
  variant: chain
```

`kind` (`application` or `library`) is the main project key; `variant: application` and `variant: library` are deprecated spellings of it. `variant` is only needed for `substreams` (a library) and `chain`. A `substreams` or `chain` variant without `kind` is a library, so existing configurations are unchanged.

### Running in CI

`sfreleaser` runs with the global `--non-interactive` flag automatically when the `CI` environment variable is true (set by GitHub Actions and most CI providers): the `<version>` argument is then required and every question is answered "no", leaving the release in draft mode. Add `--yes` to answer "yes" to every question instead, which deletes an existing draft for the same version, pulls a stale checkout and publishes the release right away (a published release is never deleted):

```bash
sfreleaser release v1.2.3 --non-interactive
```

The build directory `sfreleaser` writes its generated files to (Goreleaser configuration, release notes, token env file, binaries) is outside of the project so the dirty check never trips on it: `$RUNNER_TEMP/sfreleaser-build/<project>` on GitHub Actions, else `<user cache dir>/sfreleaser/build/<project>-<hash>`, one per checkout. The path is printed on every run. The global `--build-dir` flag (config at `global.build-dir`) overrides it, relative to the working directory when not absolute; `--build-dir build` brings back the previous in-project `build/` directory, which must then be ignored by Git.

The GitHub Actions `GITHUB_TOKEN` can only write to its own repository, not to the Homebrew tap. Set `HOMEBREW_TAP_TOKEN` to a token that can write to the tap; it is then used only for the tap. Like `GITHUB_TOKEN`, it is written to `.env.release` in the build directory, readable only by the user.

### Native builder

`--builder=native` (config at `release.builder`, honored by `release package` and `release`, and by the deprecated `build`), the default for Go projects since `v0.18.1`, builds the binaries of a Go application with `go build` directly, without Docker nor the `goreleaser-cross` image. Cgo code is cross-compiled with [zig](https://ziglang.org): the pinned zig version is used from `PATH` when it is the one installed, otherwise it is downloaded once to the sfreleaser cache directory (`--zig-path`, config at `release.zig-path`, points to another binary). The macOS SDK stubs darwin binaries link against are embedded in `sfreleaser`, and written to the same cache directory. With `cgo-disabled`, zig is not needed at all.

The binaries are written to `dist/<os>-<arch>/<binary>` in the build directory. Linux binaries require glibc 2.17 or later, darwin ones macOS 11 or later. The build does not see the host's C flags, include and library paths, `go env -w` settings nor `go.work`, as with Goreleaser's container.

The embedded macOS SDK only covers what Go itself links (`libSystem`, `libresolv`, `libobjc`, `CoreFoundation` and `Security`) and the `mach/mach_vm.h` header `prometheus/client_golang` includes. A project whose cgo code includes other Apple headers (`<CoreFoundation/CoreFoundation.h>`, ...) or links other frameworks (`IOKit`, `Foundation`, ...) for darwin must keep `--builder=goreleaser-docker`, whose image has the full SDK. Likewise, cgo dependencies found through `pkg-config` are not available. Linux binaries link LLVM's unwinder, which prebuilt Rust libraries such as `wasmtime-go`'s need.

On `release`, the binaries are packaged as Goreleaser did (`<project>_<os>_<arch>.tar.gz` holding the binary, README and LICENSE, plus `checksums.txt` unless `checksums-disabled`), attached to the draft release created with `gh`, and the Homebrew formula is rendered and committed to the tap (or opened as a pull request with `brew-pull-request`) unless `brew-disabled`.

#### Packaging without releasing

`sfreleaser build` is deprecated in favor of `sfreleaser release package`.

`sfreleaser release package [<version>]` builds the artifacts of `release` (binaries, archives, `.deb` packages with `deb: true`, `checksums.txt`) and stops before anything else: no changelog, GitHub, tag, Git state check nor Homebrew. It is meant for a project that is packaged but never released, for example a Debian package copied to hosts and installed by a provisioning tool. It requires the native builder, reads the `release:` config section like `release` (`deb*`, `cgo-disabled`, ...) and has its own `--platform linux/amd64` (all by default) and `--output-dir`:

```yaml
global:
  language: golang
  kind: application
  binary: sfopctl
release:
  deb: true
  cgo-disabled: true
  platforms: [linux/amd64]
```

```bash
sfreleaser release package --root monitor --platform linux/amd64 --output-dir dist v0.1.0
```

`--output-dir` (relative to the working directory) receives `<binary>_<version>_<arch>.deb`, the archives, `checksums.txt` and `<os>-<arch>/<binary>`, and an `ARTIFACT <path>` line is printed for each file; the `.deb` of an older version in it is removed. Without a version, the version is `0.0.0~<commit UTC time>.<short hash>` (with `.dirty` for a dirty working tree), a valid Debian version that sorts in commit order. The `.deb` metadata is never read from GitHub: description from the README (else the binary name), license from the LICENSE file, homepage only when configured.

`release.platforms` declares once the platforms the project builds for, `release: { platforms: [linux/amd64] }` for a project only ever deployed on Linux amd64. It applies to `release package`, `release` and the deprecated `build` (native builder): with it, they build exactly those platforms without `--platform` (and `build --all`) and the `.deb` is only produced for them. `--platform` narrows within them and a platform outside fails with an error. Unset, all platforms are built as before.

The project may live in a subdirectory of a Go module (`--root <dir>`, or run in it): its own `go.mod` or the parent's both work, the binary being `<dir>/cmd/<binary>`. The `.sfreleaser` file is read from that directory, not searched in the parents, and `binary` must be set as it defaults to the directory name.

#### Debian packages

With `deb: true` under `release` (`--deb`), `release` also builds a `.deb` package per Linux binary with [nfpm](https://nfpm.goreleaser.com), named `<binary>_<version>_<arch>.deb`, and attaches them to the draft release next to the archives, with their checksums in `checksums.txt`. The nfpm configuration is generated by convention:

- the binary is installed at `/usr/bin/<binary>`
- every file under `packaging/deb/rootfs/` is installed at the same path from the root of the system (`rootfs/lib/systemd/system/app@.service` at `/lib/systemd/system/app@.service`), keeping its permissions
- `packaging/deb/preinstall.sh`, `postinstall.sh`, `preremove.sh` and `postremove.sh`, when present, are the maintainer scripts
- `deb-dir` changes `packaging/deb`, which does not need to exist

```yaml
release:
  deb: true
  deb-depends: [docker-ce]
  deb-recommends: [apache2-utils]
```

Everything else is inferred, in order from the configuration, the repository files and GitHub: the description from the first paragraph of the README (when a short plain-text one), the license (SPDX id) from the LICENSE file when it is a common one, the homepage from the GitHub repository URL, and the maintainer from the git `user.name` and `user.email`, the CI identity when released from CI. Only a description or license still unknown is read from the GitHub repository (`gh repo view`), the description finally falling back to the binary name. `deb-description`, `deb-license`, `deb-homepage` and `deb-maintainer` (`Name <email>`) override them. To keep full control, `deb-config: nfpm.yaml` uses your own nfpm configuration as is instead, rendered with `PKG_VERSION` (the release version without its `v`), `PKG_ARCH` (`amd64` or `arm64`) and `PKG_BINARY` (the path of the binary built for that architecture, for a `contents` source `src: ${PKG_BINARY}` with `expand: true`, nfpm expanding `contents` paths only when asked). The generated configurations are left in `dist/` of the build directory.

nfpm is embedded in sfreleaser, so neither an `nfpm` install nor a given Go version is needed. With `deb-smoke-test: true`, every package is also installed in a clean Debian container of its architecture (Docker required), failing the release if it does not install. A package whose architecture the Docker host cannot run (arm64 on an amd64 Linux runner without QEMU) is skipped with a warning. Packages require the native builder and binaries, so `no-binaries` cannot be used with them; they are not part of the Homebrew formula.

To refresh the embedded macOS SDK stubs from a newer [osxcross](https://github.com/crazy-max/docker-osxcross) image, run `go generate -run macossdkgen` in `cmd/sfreleaser` (it needs Docker), or `go run ./cmd/sfreleaser/internal/macossdkgen -image <image> -out cmd/sfreleaser/macos_sdk` for another image.

### Development Version

The `sfreleaser` binary uses a build injected value for the `version` which is later used to compare against `sfreleaser-min-version` check in the config file.

If you build locally, either you the `devel/sfreleaser` script which inject it or `go install -ldflags "-X main.version=0.7.1" ./cmd/sfreleaser` where `0.7.1` should be set to the version you want to "simulate".
