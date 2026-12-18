# Changelog

All notable changes to this project will be documented in this file.

The format is based on [Keep a Changelog](https://keepachangelog.com/en/1.0.0/),
and this project adheres to [Semantic Versioning](https://semver.org/spec/v2.0.0.html).

## Unreleased

### Changed

- `sfreleaser release detect` now edits the release comment an earlier run posted on a pull request that no longer releases anything, saying merging will not release anything, instead of leaving the stale announcement. It needs `GITHUB_TOKEN` (or `GH_TOKEN`) and leaves the comment untouched without it.

### Fixed

- Fix `sfreleaser release detect` releasing an older version when the pull request branch is behind a newer release: a version found in any section of the base changelog, not only the first, is no longer released.
- Show the `gh api` error output when creating the release tag fails, instead of only `exit status 1`.

## v0.21.0

### Added

- Add `sfreleaser release package [<version>]`, which builds what `release` would attach to a GitHub release (native builder binaries, archives, `.deb` packages with `deb: true`, `checksums.txt`) and stops there: no changelog, GitHub, tag, Git state check nor Homebrew. It is meant for projects that are packaged but never released, and takes the build flags and `release:` config of `release` (`deb*`, `cgo-disabled`, `zig-path`, `checksums-disabled`, `pre-build-hooks`). `--platform linux/amd64` selects the platforms (all by default) and `--output-dir <dir>` copies the `.deb`s, archives, checksums and binaries (`<dir>/<os>-<arch>/<binary>`) to a known directory, printing an `ARTIFACT <path>` line per file and removing the older `.deb` of the same package and architecture.
- Add the `release.platforms` config value (a list like `[linux/amd64]`, `os/arch`, `os-arch` or a bare `os`) restricting the platforms a native-builder project builds for, honored by `build`, `release package` and `release` so the archives, `.deb` and checksums only cover them. Without `--platform`, `build` and `release package` build all of them, `--all` is these platforms, and `--platform` narrows within them, a platform outside failing with an error.
- Without a `<version>`, `release package` uses the Debian-valid `0.0.0~<commit UTC time>.<short hash>` (`.dirty` appended for a dirty working tree), which keeps development builds in commit order.
- A `.deb` of `release package` infers nothing from GitHub: no `gh repo view` and no default GitHub homepage. The description falls back on the README then the binary name, the license on the LICENSE file.

### Deprecated

- Deprecate `sfreleaser build` in favor of `sfreleaser release package`, which builds the same artifacts of a Go application and also packages them, the Debian packages included, without any GitHub requirement. `build` still works and only prints a deprecation warning, it is the only command building Rust and Substreams projects and goreleaser-docker builds for now.

## v0.20.4

### Fixed

- Fix `Unable to create build directory ... not a directory` on GitHub Actions: the build directory is now `$RUNNER_TEMP/sfreleaser-build/<project>`, `$RUNNER_TEMP/sfreleaser` being the `sfreleaser` binary installed by the `streamingfast/actions/sfreleaser/detect` action.

## v0.20.3

### Changed

- The build directory (Goreleaser configuration, release notes, token env file, binaries, Goreleaser `dist`) is now outside of the project, so the Git dirty check no longer fails on a non-ignored `build/` (or `dist/`): `$RUNNER_TEMP/sfreleaser/<project>` on GitHub Actions, else `<user cache dir>/sfreleaser/build/<project>-<hash>`. Its path is printed on every run, and `{{ .buildDir }}` in hooks and extra assets is now this absolute path. Override it with the global `--build-dir` flag (config at `global.build-dir`), `--build-dir build` restoring the previous location.
- The token env file `.env.release` is written readable only by the user.

## v0.20.2

### Changed

- A release pull request comment, and the `preview_comment` output of `release detect`, now marks a pre-release version with `(🧪 pre-release)` after it in its heading, so a wrong pre-release flag is caught before merging. `release prepare` also says it when creating the draft.

### Fixed

- Fix versions with a release line prefix or a Firehose suffix, like `reth-v2.11.0-fh3.1-2`, being drafted as pre-releases. A version is now a pre-release only when its suffix has a pre-release identifier (`alpha`, `beta`, `rc`, `pre`, `preview`, `dev`, `nightly`, `snapshot` or `test`, optionally followed by digits), like `v1.2.0-rc.1` or `reth-v3.0.0-beta.1-fh3.1`.
- Fix release notes breaking lines in the middle of sentences on GitHub. GitHub renders every line break of a release body or a comment, so the soft-wrapped lines of each changelog paragraph and list item are now joined into one line. Code blocks, tables, headings, block quotes and HTML are kept as is.

## v0.20.1

- The release pull request comment of a tag only release (`chain` variant without `kind: application`) says the merge will only tag the version, that nothing is built, released on GitHub nor published, and that the tag, not the release, is being checked. The `preview_comment` output of `release detect` says the same.

## v0.20.0

- Add `kind` (`global.kind`, `--kind`), `application` or `library`, as the main project key. `variant: application` and `variant: library` still work but are deprecated with a warning, they equal `kind: application` and `kind: library`. A `substreams` or `chain` variant without kind is a `library`. `sfreleaser init` now writes `kind`, and `variant` only for `substreams` and `chain`.
- A `chain` variant project with `kind: application` gets a full GitHub release: `release prepare` creates the draft from the changelog (marked as pre-release for a pre-release version, no artifact built) and `release publish` publishes it, the binaries being uploaded by the repository's own workflows. Without kind, or with `kind: library`, it is still tag only. A `substreams` variant with `kind: application` is rejected for now.

- The `.deb` smoke test (`deb-smoke-test: true`) skips, with a warning, a package whose architecture the Docker host cannot run, like arm64 on an amd64 GitHub Actions runner, instead of failing with `exec format error`. The package is still built and released, only its install is not tested.

## v0.19.4

- The pull request comment of `release prepare` tells to wait for the workflow run, linked, before merging until the release is fully drafted, checks of the Homebrew pull request included, and tells not to merge when drafting fails. The `preview_comment` output of `release detect` carries the same wait notice.

## v0.19.3

- `release prepare` with the native builder renders the Homebrew formula from the archives it just built instead of downloading them back from the draft release.

## v0.19.2

- Fix `.deb` packaging failing with `requires go >= 1.27.4 (running go 1.24.13; GOTOOLCHAIN=local)` when the project released uses an older Go than nfpm: nfpm is now embedded in sfreleaser instead of being run from `PATH` or through `go run`, so it no longer depends on the Go version of the project nor on an `nfpm` install.

## v0.19.1

- `release --publish-now` and `release publish` refuse to continue when more than one GitHub release exists for the version, as when a local release ran while the CI release workflow was drafting the same version, listing the releases to delete instead of failing to publish.

- A failing silent command, like publishing the release with `gh release edit`, now prints the command and its output instead of exiting without any message.

## v0.19.0

- The native builder downloads zig from the [Zig community mirrors](https://ziglang.org/download/community-mirrors.txt) first, in random order, with a `?source=sfreleaser` query parameter, and from ziglang.org only as last resort. The mirror list falls back to an embedded copy when it cannot be fetched. Every download is verified with the zig minisign public key besides the pinned checksum, a mirror serving a bad signature is skipped. The single 10 minutes deadline is replaced by a 15 seconds connect timeout and a 60 seconds stall timeout per attempt, each attempt being logged, so a ziglang.org outage no longer fails the build. At most 5 mirrors are tried before ziglang.org and the whole download gives up after 3 minutes.

- Build sfreleaser with Go 1.26 (was 1.24), required by the `go-minisign` dependency.

- Add native `.deb` packaging with [nfpm](https://nfpm.goreleaser.com): `deb: true` under `release` in `.sfreleaser` (or `--deb`) builds one `<binary>_<version>_<arch>.deb` per Linux binary of the native builder, attaches them to the release and lists them in `checksums.txt`. The nfpm configuration is generated: the binary is installed at `/usr/bin/<binary>`, every file under `packaging/deb/rootfs/` at the same path in the package, and `preinstall.sh`, `postinstall.sh`, `preremove.sh` and `postremove.sh` of `packaging/deb/` are the maintainer scripts (`deb-dir` changes the directory). The package description defaults to the first paragraph of the README, the license to the one detected in the LICENSE file and the homepage to the GitHub repository URL, only a description or license still unknown is read from the GitHub repository, and the maintainer defaults to the git identity, `deb-description`, `deb-license`, `deb-homepage` and `deb-maintainer` override them, `deb-depends` and `deb-recommends` list dependencies. `deb-config` uses a handwritten nfpm configuration instead, rendered with the `PKG_VERSION` (without its `v`), `PKG_ARCH` and `PKG_BINARY` environment variables. `nfpm` is used from `PATH`, otherwise a pinned version is run through `go run`. `deb-smoke-test: true` also installs every package in a clean Debian container (requires Docker) before releasing. Requires a Go application built with the native builder, without `no-binaries`.

## v0.18.2

- `release prepare` checks that the release commit is prepared for the crates before building: each crate's Cargo.toml has the release version and a committed `Cargo.lock` is up to date. Problems are listed under a "⚠️ Preparation" section of the pull request comment and fail the job. `release` and `build` fail on the same problems.

- On a GitHub Actions pull request, `release prepare` commits what the pre-build hooks changed and pushes it, with the commits the hooks made, to the pull request branch. A pre-release script bumping versions now does it from CI instead of only on the machine of whoever releases.

## v0.18.1

- sfreleaser now releases itself from CI: a pull request adding a version to the changelog drafts the release, merging it publishes the release and merges the Homebrew formula pull request.

- The native builder is now the default for Go projects. Set `builder: goreleaser-docker` under `release` in `.sfreleaser` (or pass `--builder=goreleaser-docker`) to keep building in the `goreleaser-cross` image, as a project whose cgo code needs more of the macOS SDK must.

## v0.18.0

- Stable release of [`v0.17.1-rc.9`](https://github.com/streamingfast/sfreleaser/releases/tag/v0.17.1-rc.9), its entries and those of the previous release candidates below cover everything since `v0.17.0`.

- `release detect` no longer writes the `variant` output added in `v0.17.1-rc.9`, a workflow decides on its own whether to start a build.

## v0.17.1-rc.9

### Changed

- The release of the new `chain` variant, for a Firehose-enabled chain repository whose own workflows build the release, is only its tag: `release prepare` checks the changelog and that the tag does not exist yet, `release publish` creates the tag on the merge commit, and `sfreleaser release` creates it on `HEAD` once confirmed. A library publishing no crates nor Substreams package gets a GitHub release again.

- `release detect` also writes the GitHub Actions output `variant`, the project's variant in lowercase, so a workflow can skip building a `chain` release.

## v0.17.1-rc.8

### Fixed

- `release prepare` of a release that is only its tag no longer fails in GitHub Actions when the tag does not exist yet.

## v0.17.1-rc.7

### Added

- `release prepare` and `release publish` of a library publishing no crates nor Substreams package only make its tag: `prepare` checks the changelog and that the tag does not exist yet and comments on the pull request, `publish` creates the tag on the merge commit. The repository's own workflows make the release from the tag, a tag created with the GitHub Actions token does not trigger them, the workflow starts them.

### Changed

- Versions can be prefixed with the release line they belong to, like `reth-v2.9.0-fh3.1`.

- `release detect` keeps the lowercase prefix naming the release line of a changelog header like `## reth-v2.9.0-fh3.1`, for a repository releasing several lines from different branches, instead of reading it as `v2.9.0-fh3.1`.

## v0.17.1-rc.6

### Added

- `tools crates setup-trusted-publisher` adds the repository's release workflow (`publish-release.yml` by default) as a crates.io Trusted Publisher of its crates, `--trusted-publishing-only` also refuses API tokens for them from then on.

### Changed

- `release prepare` no longer requires a crates.io token in CI, `cargo publish --dry-run` does not need one. `release publish` still does.

- `release publish` accepts a crates.io Trusted Publishing token (from `rust-lang/crates-io-auth-action`) in `CARGO_REGISTRY_TOKEN`, crates.io checks it when publishing.

## v0.17.1-rc.5

### Added

- `release prepare` comments on the GitHub Actions pull request it runs for: the release notes before building, then what publishing does (crates, Homebrew pull request and draft release, with their links).

- `release publish` run for a merged pull request moves the draft release to the merge commit before publishing it, so the tag is on the base branch.

- `release prepare` verifies the configured Rust crates before creating the draft: their `Cargo.toml` version must be the release version, `cargo publish --dry-run` must pass and no crate version may already be on the registry. `build <version>` runs the same checks.

- `release prepare` and `release publish` check that the crates.io token is still valid (not revoked nor expired) before anything is published. The token comes from `CARGO_REGISTRY_TOKEN` or Cargo's credentials file. Whether a scoped token can publish the configured crates is only known when publishing.

## v0.17.1-rc.4

### Changed

- `release detect` writes an empty `is_release_pr` output instead of `false` when nothing is released, so a workflow can condition on `steps.<id>.outputs.is_release_pr` directly.

- The PTY is disabled by default when the `CI` environment variable is true, `SFRELEASER_DISABLE_PTY` is no longer needed in CI and still takes precedence when set.

## v0.17.1-rc.3

### Added

- Added `is_release_pr` and `preview_comment` GitHub Actions outputs to `release detect`, next to `version`, so a workflow can condition on `steps.<id>.outputs.is_release_pr == 'true'` and post the release notes of the detected version in a collapsible block.

## v0.17.1-rc.2

### Added

- Added global `--non-interactive` flag (config at `global.non-interactive`) for unattended runs, enabled automatically when the `CI` environment variable is true: nothing is ever prompted, every question is answered "no" and the `<version>` argument of `release` becomes required, so a release stays in draft mode unless `--publish-now` is used.

- Added global `--yes` flag (config at `global.yes`) to answer "yes" to every confirmation without asking, for `release` that deletes an existing draft release, pulls a stale checkout and publishes the release; a published release is never deleted.

- Added `HOMEBREW_TAP_TOKEN` environment variable support: when set, the Homebrew tap is updated with that token instead of the release one, so CI can create the release with its own repository token and use a separate token for the tap.

- Added `release --cgo-disabled` (config at `release.cgo-disabled`, also honored by `build`) to build statically linked binaries with `CGO_ENABLED=0` instead of linking them dynamically against the `goreleaser-cross` image's libc.

- Added `release --checksums-disabled` (config at `release.checksums-disabled`) to stop attaching `checksums.txt` to the release.

- Added `--builder=native` (config at `release.builder`) to `build` and `release`, which builds Go applications with `go build` and zig as the cgo cross-compiler instead of Goreleaser in the `goreleaser-cross` Docker image, so no Docker is needed. zig is downloaded and cached on first use (or taken from `PATH`, or `--zig-path`, config at `release.zig-path`), and the macOS SDK stubs darwin binaries need are embedded. `release` packages the same archives and `checksums.txt` Goreleaser did, creates the draft release with `gh` and updates the Homebrew formula on the same branch and file as Goreleaser; the formula commit is authored by the release token's account instead of `goreleaser`, and the pull request body credits sfreleaser. Darwin binaries need macOS 11 or later, linux ones glibc 2.17. The embedded macOS SDK only has the stubs Go itself links and the `mach/mach_vm.h` header `prometheus/client_golang` needs, so cgo code using other Apple headers or frameworks needs `goreleaser-docker`. `goreleaser-docker` stays the default.

- Added `release detect`, which prints the version to release: the first versioned section of the changelog, unless it was already there at `--before` or its tag exists. It fails when that version is not the first section. In GitHub Actions it needs no arguments: `--before` comes from the event and the `version` output is written to `GITHUB_OUTPUT`.

- The `release` section of `.sfreleaser` now also applies to the `release` subcommands.

- Added `release publish [<version>]`, which waits for the checks of the Homebrew pull request, opening it if needed, publishes a release still in draft (crates or Substreams package first) and merges the pull request. It is safe to run again, and the version defaults to the tag of a GitHub Actions `release` event.

- Added `release prepare <version>`, everything that can fail before a release goes public: it checks the tokens, builds, creates the draft release, opens the pull request updating the Homebrew formula and waits for its checks. It publishes and merges nothing.

### Fixed

- Fixed the missing GitHub token error printing `%!q(MISSING)` instead of the global config file path.

### Changed

- `release` now checks that the token updating the Homebrew formula, `HOMEBREW_TAP_TOKEN` when set, can read the tap before building anything, so a missing or wrong token fails the release before it exists instead of after.

- Releases of a version with a pre-release suffix (e.g. `v1.4.0-rc.1`) are now marked as pre-release on GitHub, whether created by Goreleaser or with `gh`.

- Only Go applications building binaries go through Goreleaser now. Every other project (Go libraries, Rust crates, Substreams packages, JavaScript) creates its draft GitHub release directly with `gh`, so releasing them no longer requires Docker nor pulls the `goreleaser-cross` image.

## v0.17.0

### Added

- Added `brew-pull-request` (config at `release.brew-pull-request`, flag `--brew-pull-request`) to have Goreleaser open a pull request on the tap instead of committing the formula straight to its default branch. Needed for taps whose default branch is protected, where the direct commit fails with `409 Could not update file: Changes must be made through a pull request` after the release itself has already been published.

### Changed

- Bumped to `Golang` `1.27`, this will pull `goreleaser/goreleaser-cross:v1.27` so expect some delays before your build starts.

### Fixed

- Fixed GitHub token validation rejecting valid tokens, most notably the GitHub Actions `GITHUB_TOKEN` (`ghs_` prefix) when running on CI. All GitHub token prefixes (`ghp_`, `gho_`, `ghu_`, `ghs_`, `ghr_`, `github_pat_`) are now accepted and token length is no longer enforced as GitHub may change it.

## v0.16.0

### Fixed

- Fixed `sfreleaser release` and `sfreleaser build` hanging on an editor (and possibly on a GPG passphrase prompt) when `tag.gpgsign` is enabled in your Git configuration. The temporary tag created for Goreleaser is now always created unsigned, which also makes those commands usable from non-interactive environments. The tag published on GitHub is unaffected, it is created server-side by the release itself.

- Fixed your terminal being left in a broken state, typing back escape sequences like `^[[2;2R`, when a command run by `sfreleaser` interacts with the terminal. Commands running in a PTY now receive your keystrokes and your terminal's real dimensions, and your terminal is restored when they complete.

## v0.15.0

### Added

- Add support for `javascript` language (aliases: `js`, `typescript`, `ts`) for library-only releases without special build steps.

- Mount the host user's global Git excludes file (resolved from `core.excludesFile` or `$XDG_CONFIG_HOME/git/ignore`) into the `goreleaser-cross` container and configure Git inside the container to honor it, so dirty-tree detection and archive contents match what the user sees on the host.

- Add `release.rust-cargo-publish-mode` config value (`inferred` by default, `sequential` to opt out) controlling how Rust crates are published.

- Add support for `sfreleaser build` on Rust `library` and `application` projects. When `release.rust-crates` is configured, the build runs `cargo publish --dry-run` on the crates so packaging problems are caught before an actual release. A warning is printed for the `application` variant to make it clear that binaries are not built by `sfreleaser` for Rust projects.

### Changed

- Bumped to `Golang` `1.26`, this will pull `goreleaser/goreleaser-cross:v1.26` so expect some delays before your build starts.

- **The ordering of `release.rust-crates` is now irrelevant.** All crates are published through a single `cargo publish -p <crate> -p <crate> ...` invocation, which lets Cargo order them by dependency itself and wait for each of them to be available on the registry before publishing the crates depending on it. This requires `Cargo` `1.90` or later; if yours is older, `sfreleaser` now fails early with an actionable message, and you can set `release.rust-cargo-publish-mode: sequential` to keep the previous one-crate-at-a-time behavior (in which case the list must stay strictly ordered by dependency).

- `cargo` presence and version are now verified at the very beginning of `sfreleaser release`, instead of failing once the GitHub release has already been created.

### Fixed

- Fixed the "here are the commands to publish your crates manually" message not being printed when declining to publish a Rust release whose variant is not `library`, even though those crates do get published when accepting.

## v0.13.1

- Check if changelog is populated with correct update before release.

## v0.13.0

- Bumped to `Golang` `1.25`, this will pull `goreleaser/goreleaser-cross:v1.25` so expect some delays before your build starts.

- Fixed some generated Goreleaser config files to work with latest `goreleaser` releases.

## v0.12.4

- Improved git remote resolution: automatically uses matching remote based on owner when available, falls back to `--git-remote` flag or default `origin` when none or multiple remotes match. Uses local git config for fast lookup without server queries.
- Added `--repository` flag as alternative to `--owner`/`--project` pair; accepts formats like `owner/project`, `github.com/owner/project`, or `https://github.com/owner/project`.
- Fixed `gh` commands to always pass `--repo <owner>/<project>` flag to ensure correct repository context.

## v0.12.3

- Renamed `sfreleaser install` to `sfreleaser init`; `install` command still works with deprecation warning.
- Added support for Rust application variant during `init` with `no-binaries: true` automatically set.
- Fixed deprecated `archives.format` usage by switching to `archives.formats` (list format).

## v0.12.2

- Added `release.no-binaries` config option to skip binary builds when releasing application variants (useful when binaries are built through other means; cannot be used with library variant).

## v0.12.1

- Improved `sfreleaser changelog extract-section` to read for a github repository file directly.

- Improved `sfreleaser changelog extract-section` to accept `--github-output=changelog:$GITHUB_OUTPUT`

## v0.12.0

- Added `sfreleaser changelog extract-section` to be usable in GitHub CI for easy external release management.

- Removed deprecation warnings from Goreleaser for `snapshot` and `archives`.

- Some fixes for Substreams publishing.

## v0.11.1

- Fixed `--teamSlug` flag to use new version `--team-slug` when doing `substreams registry publish`.

## v0.11.0

- Initial release for supporting Substreams variant under language Rust.

  Requires latest Substreams CLI for correctly publish packages to the registry.

## v0.10.1

- Fixed `sfreleaser build` not using correct latest `goreleaser/goreleaser-cross:v1.24` image.

## v0.10.0

- Bumped to `Golang` `1.24`, this will pull `goreleaser/goreleaser-cross:v1.24` so expect some delays before your build starts.

## v0.9.1

- Fixed `--allow-dirty` not working with latest `goreleaser` version that we use by default.

- Fixed `brew-tap-repo` to properly handle the format `<owner>/<name>` as well as just `<name>` in which case owner is the global value.

## v0.9.0

- Bumped to `Golang` `1.23`, this will pull `goreleaser/goreleaser-cross:v1.23` so expect some delays before your build starts.

## v0.8.0

- Ensure `sfreleaser` works with Goreleaser 2.x

  > [!IMPORTANT]
  > You will need to use an up to date version of `goreleaser/goreleaser-cross:v1.22` or later for `sfreleaser` to work properly. If you have an error of the form `⨯ release failed after 0s error=only configurations files on  version: 1  are supported, yours is  version: 2 , please update your configuration`, update your image to latest version using `docker pull --platform linux/arm64 goreleaser/goreleaser-cross:v1.22` and ensure you `.sfreleaser` does use it properly.

- Fixed wrong error when a project was never release.

- Fixed CHANGELOG release version extraction to accept dots too.

- Fixed when LICENSE and README are not present or spelled a bit differently.

- Added support to override the Git remote used for commands with `sfreleaser --git-remote=sf ...`.

- Bumped to `Golang` `1.22`, this will pull `goreleaser/goreleaser-cross:v1.22` so expect some delays before your build starts.

## v0.7.2

- Enforce `--platform <platform>` when calling `docker run` to ensure the fastest image for the current's user machine is used.

- Now printing exact image used when performing the release.

## v0.7.1

- Bumped to `Golang` `1.21`, this will pull `goreleaser/goreleaser-cross:v1.21` so expect some delays before your build starts.

## v0.7.0

### Deprecation

The `release.upload-substreams-spkg` has been deprecated in favor of using `pre-build-hooks` and `upload-extra-assets` instead, the replacement code is converting `release.upload-substreams-spkg` using this new system internally.

Change

```yaml
release:
  upload-substreams-spkg: substreams.yaml
```

By

```yaml
release:
  pre-build-hooks:
    [
      'substreams pack -o "{{ .buildDir }}/{{ .global.Project }}-{{ .release.Version }}.spkg" substreams.yaml"',
    ]
  upload-extra-assets:
    ["{{ .buildDir }}/{{ .global.Project }}-{{ .release.Version }}.spkg"]
```

### Added

- If changelog list `Next` as the header, default prompted version is the next patch version.

- Extracted version from CHANGELOG is now much more selective.

- Prevent release if changelog extracted version and latest tag version are the same.

- Added `global.sfreleaser-min-version` configuration value to force users to upgrade to a new version of `sfreleaser`.

## v0.6.0

- Added `sfreleaser build` to build artifacts, `sfreleaser build --help` for all the juicy details of the new command.

- Bumped to `Golang` `1.20.5`, this will pull `goreleaser/goreleaser-cross:v1.20.5` so expect some delays before your build starts.`

  > **Note** `docker pull goreleaser/goreleaser-cross:v1.20.5` to "boostrap" this step.

- The platform `linux/arm64` is now built by default.

- When version is prompted in release, default value is now extracted from release notes' header.

- Speed up build by mounting local `go env GOCACHE` into the Docker container that build artifacts (only if language == `golang`).

## v0.5.5

- Validate that received `<version>` argument in `sfreleaser release <version>` actually follows our convention.

## v0.5.4

- Added a way to disable usage of PTY to call commands (define environment variable `SFRELEASER_DISABLE_PTY=true`).

## v0.5.3

### Fixed

- Fixed an issue when the github token has some leading or trailing spaces, like a new line.

## v0.5.2

### Changed

- Improved `sfreleaser release` to print some troubleshooting idea using `sfreleaser doctor`.

## v0.5.1

### Added

- Added support for `brew-tap-repo` to set the Brew tap repository where to push the binary (config at `release.brew-tap-repo`).

## v0.5.0

### Added

- Removed the need to have `.goreleaser.yaml` file in the repository (file is now generated on the fly).

- Added support for disabling Brew tap release (enabled by default).

- Added support for specifying `owner` (defaults to `streamingfast`).

- Added support for specifying `license` (defaults to `Apache-2.0`).

## v0.4.2

- Added support for resolving files relative to `.sfreleaser` location.

- Added support for specifying a non-default changelog file.

## v0.4.1

- Added checks that `docker` CLI exists and also that `docker info` works properly.

## v0.4.0

- Added full `CGO` support when building Go application/library, `.goreleaser.yaml` file now has `C_INCLUDE_PATH` and `LIBRARY_PATH` sets correctly so it's possible to build Go that depends on C libraries.

- Added config/flag value `goreleaser-docker-image` so it's possible to override `goreleaser` Docker image used.

## v0.3.0

- Added support for releasing Rust library project.

  This newly added support will publish Rust crates of a library. The crates to publish must be
  specified in the configuration file via the path `releaser.rust-crates` where the value is a list
  of crates name:

  ```yaml
  global: ...
  release:
    rust-crates:
      - crate1
      - crate2
  ```

  Order is important as it will be respected when doing the commands. A GitHub release will be produced just
  like for Golang.

  The crates publishing happen only if release is published right now. Otherwise, if the command complete
  and release is not published yet, commands to publish the crates manually is printed.
