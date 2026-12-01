package main

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"

	"github.com/spf13/cobra"
	"github.com/spf13/viper"
	"github.com/streamingfast/cli"
	"github.com/streamingfast/cli/sflags"
	"go.uber.org/zap"
	"go.uber.org/zap/zapcore"
)

type GlobalModel struct {
	Owner    string
	Project  string
	Binary   string
	Language Language

	// Kind is resolved from the configured kind and variant by [resolveKindVariant], unset
	// when neither is set.
	Kind    Kind
	License string
	Variant Variant

	// The root of the project as provided by the user, never modified,
	// most usage should use `WorkingDirectory` instead which is computed
	// from this value when set.
	Root string

	// ConfigRoot is the absolute path to the directory containing the ".sfreleaser"
	// file. It is computed from [WorkingDirectory] (which itself can be overriden by [Root]).
	//
	// The [Root]/[WorkingDirectory] could be different then [ConfigRoot] if the user
	// executes in a subdirectory of the project and the ".sfreleaser" file is in the
	// root of the project.
	ConfigRoot string

	GitRemote string

	// NonInteractive when set to true never prompts the user, every question is answered
	// "no" unless [Yes] is set. Meant for unattended runs like CI.
	NonInteractive bool

	// Yes when set to true answers "yes" to every confirmation without asking.
	Yes bool

	// WorkingDirectory is the absolute path to directory all command should use
	// when execution and is computed based on other configuration values found
	// in this model.
	//
	// The value is first initialized to `os.Getwd()`, if `Root` is set, [WorkingDirectory]
	// is set to `cli.AbsolutePath(Root)`.
	WorkingDirectory string

	// BuildDirectory is the absolute path to the directory generated files and binaries are
	// written to, outside of the project by default, see [resolveBuildDirectory].
	BuildDirectory string
}

func (g *GlobalModel) MarshalLogObject(encoder zapcore.ObjectEncoder) error {
	encoder.AddString("owner", g.Owner)
	encoder.AddString("project", g.Project)
	encoder.AddString("binary", g.Binary)
	encoder.AddString("language", g.Language.String())
	encoder.AddString("license", g.License)
	encoder.AddString("variant", g.Variant.String())
	encoder.AddString("kind", g.Kind.String())
	encoder.AddString("config_root", g.ConfigRoot)
	encoder.AddString("working_directory", g.WorkingDirectory)
	encoder.AddString("build_directory", g.BuildDirectory)
	encoder.AddString("git_remote", g.GitRemote)

	return nil
}

// parseRepository parses a repository string in various formats and returns owner and project.
// Accepted formats:
//   - owner/project
//   - github.com/owner/project
//   - https://github.com/owner/project
//   - https://github.com/owner/project.git
func parseRepository(repository string) (owner, project string) {
	// Remove common prefixes
	repository = strings.TrimPrefix(repository, "https://github.com/")
	repository = strings.TrimPrefix(repository, "http://github.com/")
	repository = strings.TrimPrefix(repository, "github.com/")

	// Remove .git suffix if present
	repository = strings.TrimSuffix(repository, ".git")

	// Split by / to get owner and project
	parts := strings.Split(repository, "/")

	if len(parts) < 2 {
		cli.Quit("Invalid repository format %q, expected format: <owner>/<project> (e.g., streamingfast/firehose-core)", repository)
	}

	if len(parts) > 2 {
		cli.Quit("Invalid repository format %q, expected format: <owner>/<project>, got too many path segments", repository)
	}

	owner = strings.TrimSpace(parts[0])
	project = strings.TrimSpace(parts[1])

	if owner == "" || project == "" {
		cli.Quit("Invalid repository format %q, both owner and project must be non-empty", repository)
	}

	return owner, project
}

func mustGetGlobal(cmd *cobra.Command) *GlobalModel {
	// Check for conflicting flags
	repository, repositoryProvided := sflags.MustGetStringProvided(cmd, "repository")
	owner, ownerProvided := sflags.MustGetStringProvided(cmd, "owner")
	project, projectProvided := sflags.MustGetStringProvided(cmd, "project")

	if repositoryProvided && (ownerProvided || projectProvided) {
		cli.Quit("Cannot use --repository flag together with --owner or --project flags")
	}

	// Parse repository if provided
	if repositoryProvided {
		owner, project = parseRepository(repository)
	}

	global := &GlobalModel{
		Owner:     owner,
		Project:   project,
		Binary:    sflags.MustGetString(cmd, "binary"),
		Language:  mustGetLanguage(cmd),
		License:   sflags.MustGetString(cmd, "license"),
		Root:      sflags.MustGetString(cmd, "root"),
		GitRemote: sflags.MustGetString(cmd, "git-remote"),
		Yes:       sflags.MustGetBool(cmd, "yes"),
	}

	global.Kind, global.Variant = mustGetKindVariant(cmd)

	nonInteractive, nonInteractiveProvided := sflags.MustGetBoolProvided(cmd, "non-interactive")
	global.NonInteractive = nonInteractive || (!nonInteractiveProvided && isCI())

	global.WorkingDirectory = cli.WorkingDirectory()
	if global.Root != "" {
		global.WorkingDirectory = cli.AbsolutePath(global.Root)
	}

	if global.Project == "" {
		global.Project = filepath.Base(global.WorkingDirectory)
	}

	if global.Binary == "" {
		global.Binary = global.Project
	}

	global.ConfigRoot = findSfreleaserDir(global.WorkingDirectory)
	global.BuildDirectory = mustResolveBuildDirectory(sflags.MustGetString(cmd, "build-dir"), global.WorkingDirectory, global.Project)

	return global
}

func (g *GlobalModel) ResolveFile(in string) string {
	if filepath.IsAbs(in) {
		return in
	}

	return filepath.Join(g.ConfigRoot, in)
}

func (g *GlobalModel) ensureValidForBuild() {
	g.ensureValidForRelease()

	if g.Language != LanguageGolang && g.Language != LanguageRust {
		cli.Quit(`'sfreleaser build' only works for Go and Rust projects at the moment, sorry!`)
	}
}

func (g *GlobalModel) ensureValidForRelease() {
	var errors []string
	if g.Language == LanguageUnset {
		errors = append(errors, `You must specify for which language you are building via flag ("--language"), config file ("global.language" in ".sfreleaser" file) or environment variable ("SFRELEASER_GLOBAL_LANGUAGE")`)
	}

	if g.Variant == VariantUnset {
		errors = append(errors, `You must specify for which variant you are building for via flag ("--variant"), config file ("global.variant" in ".sfreleaser" file) or environment variable ("SFRELEASER_GLOBAL_VARIANT")`)
	}

	if len(errors) != 0 {
		cli.Quit("%s", strings.Join(errors, "\n"))
	}
}

func (m *ReleaseModel) ensureValidForRelease(global *GlobalModel) {
	errors := m.validateForRelease(global)
	if len(errors) != 0 {
		cli.Quit("%s", strings.Join(errors, "\n"))
	}
}

func (m *ReleaseModel) validateForRelease(global *GlobalModel) []string {
	var errors []string

	if global.NonInteractive && m.Version == "" {
		errors = append(errors, `The <version> argument is required when "--non-interactive" is used (e.g. 'sfreleaser release v1.2.3 --non-interactive')`)
	}

	if m.NoBinaries && global.Variant == VariantLibrary {
		errors = append(errors, `The "noBinaries" flag cannot be used with library variant as libraries already skip binary builds by default`)
	}

	if m.Deb {
		switch {
		case !usesGoreleaser(global, m) || m.Builder != BuilderNative:
			errors = append(errors, `The "deb" flag requires a Go application built with the native builder, without "no-binaries"`)
		case m.DebConfig == "":
			// Generated
		default:
			if _, err := os.Stat(global.ResolveFile(m.DebConfig)); err != nil {
				errors = append(errors, fmt.Sprintf(`The "deb-config" file %q cannot be read: %s`, m.DebConfig, err))
			}
		}
	}

	if m.Rust != nil {
		if err := validateRustCratesPublishMode(m.Rust.CratesPublishMode); err != nil {
			errors = append(errors, fmt.Sprintf(`The "rust-cargo-publish-mode" config value is invalid: %s`, err))
		}
	}

	return errors
}

type BuildModel struct {
	Version string

	All       bool
	Platforms []string

	// CgoDisabled builds the binaries with CGO_ENABLED=0, statically linked.
	CgoDisabled bool

	Builder Builder
	// ZigPath overrides the zig binary of the native builder.
	ZigPath string
}

func (m *BuildModel) populate(cmd *cobra.Command, global *GlobalModel) {
	m.All = sflags.MustGetBool(cmd, "all")
	m.Platforms = sflags.MustGetStringArray(cmd, "platform")
	m.CgoDisabled = sflags.MustGetBool(cmd, "cgo-disabled") || viper.GetBool("release.cgo-disabled")
	m.Builder = mustGetBuilder(cmd, global)
	m.ZigPath = zigPathValue(cmd, global)

	for i, platform := range m.Platforms {
		m.Platforms[i] = strings.Replace(strings.ToLower(platform), "/", "-", 1)
	}
}

type ReleaseModel struct {
	Version string

	// The relative path (aginst the root of the project) to the file containing
	// the README of the project. The file for now is inferred when populating the
	// model by trying to find the files "README.md" and "README" in the root of the
	// project (only root folder is explored, not recursive).
	ReadmeRelativePath *string

	// The relative path (aginst the root of the project) to the file containing
	// the LICENSE of the project. The file for now is inferred when populating the
	// model by trying to find the files "LICENSE.md" and "LICENSE" in the root of the
	// project (only root folder is explored, not recursive).
	LicenseRelativePath *string

	// NoBinaries when set to true will completely skip building binaries during release.
	// This is useful for making releases without providing final binaries on the GitHub release,
	// such as for library-only releases or when binaries are built through other means.
	// Note: This flag cannot be used with library variant as libraries already skip binary builds.
	NoBinaries bool

	// CgoDisabled builds the binaries with CGO_ENABLED=0, statically linked, instead of
	// dynamically linked against the libc of the goreleaser-cross image.
	CgoDisabled bool

	// ChecksumsDisabled skips the 'checksums.txt' release asset.
	ChecksumsDisabled bool

	// Deb builds a Debian package per Linux binary with nfpm and attaches them to the release.
	// Requires the native builder.
	Deb bool
	// DebConfig is a nfpm configuration file to use as is, the configuration is generated when
	// empty, from the packaging directory DebDir and the Deb* values below.
	DebConfig      string
	DebDir         string
	DebMaintainer  string
	DebDescription string
	DebLicense     string
	DebHomepage    string
	DebDepends     []string
	DebRecommends  []string
	// DebSmokeTest installs every Debian package in a container once built.
	DebSmokeTest bool

	// Builder builds the binaries of a Go application.
	Builder Builder
	// ZigPath overrides the zig binary of the native builder.
	ZigPath string

	// Local is set by 'release package', whose artifacts are never released on GitHub: nothing
	// is inferred from the GitHub repository.
	Local bool

	Brew *BrewReleaseModel

	// Rust is populated only if config if of type Rust
	Rust *RustReleaseModel

	// Substreams is populated only if variant is Substreams
	Substreams *SubstreamsReleaseModel
}

var tapRepoOwnerPrefix = regexp.MustCompile(`^[^/]+/`)

// tapRepository splits the 'brew-tap-repo' value, '<name>' or '<owner>/<name>', the owner
// defaulting to the project's.
func tapRepository(global *GlobalModel, tapRepo string) (owner string, name string) {
	if tapRepoOwnerPrefix.MatchString(tapRepo) {
		owner = strings.TrimSuffix(tapRepoOwnerPrefix.FindString(tapRepo), "/")
		return owner, strings.TrimPrefix(tapRepo, owner+"/")
	}

	return global.Owner, tapRepo
}

// populateArtifacts reads what 'release' and 'release package' share, the flags of
// [artifactFlags] and the README and LICENSE files.
func (m *ReleaseModel) populateArtifacts(cmd *cobra.Command, global *GlobalModel) {
	m.ReadmeRelativePath = findFile(global.WorkingDirectory, orMatcher(
		caseInsensitiveMatcher("README.md"),
		caseInsensitiveMatcher("README"),
	))

	m.LicenseRelativePath = findFile(global.WorkingDirectory, orMatcher(
		caseInsensitiveMatcher("LICENSE.md"),
		caseInsensitiveMatcher("LICENSE"),
	))

	m.CgoDisabled = sflags.MustGetBool(cmd, "cgo-disabled")
	m.ChecksumsDisabled = sflags.MustGetBool(cmd, "checksums-disabled")
	m.Deb = sflags.MustGetBool(cmd, "deb")
	m.DebConfig = sflags.MustGetString(cmd, "deb-config")
	m.DebDir = sflags.MustGetString(cmd, "deb-dir")
	m.DebMaintainer = sflags.MustGetString(cmd, "deb-maintainer")
	m.DebDescription = sflags.MustGetString(cmd, "deb-description")
	m.DebLicense = sflags.MustGetString(cmd, "deb-license")
	m.DebHomepage = sflags.MustGetString(cmd, "deb-homepage")
	m.DebDepends = sflags.MustGetStringArray(cmd, "deb-depends")
	m.DebRecommends = sflags.MustGetStringArray(cmd, "deb-recommends")
	m.DebSmokeTest = sflags.MustGetBool(cmd, "deb-smoke-test")
	m.Builder = mustGetBuilder(cmd, global)
	m.ZigPath = zigPathValue(cmd, global)
}

func (m *ReleaseModel) populate(cmd *cobra.Command, global *GlobalModel) {
	m.populateArtifacts(cmd, global)
	m.NoBinaries = sflags.MustGetBool(cmd, "no-binaries")

	tapRepoOwner, tapRepoName := tapRepository(global, sflags.MustGetString(cmd, "brew-tap-repo"))

	m.Brew = &BrewReleaseModel{
		Disabled:     sflags.MustGetBool(cmd, "brew-disabled"),
		PullRequest:  sflags.MustGetBool(cmd, "brew-pull-request"),
		TapRepoOwner: tapRepoOwner,
		TapRepoName:  tapRepoName,
		HasTapToken:  homebrewTapToken() != "",
	}

	switch global.Language {
	case LanguageGolang:
		// Nothing

	case LanguageRust:
		if global.Variant == VariantSubstreams {
			m.Substreams = &SubstreamsReleaseModel{}
			m.Substreams.RegistryURL = sflags.MustGetString(cmd, "substreams-registry-url")
			m.Substreams.TeamSlug = sflags.MustGetString(cmd, "substreams-publish-team-slug")
		} else {
			m.Rust = &RustReleaseModel{}
			m.Rust.CargoPublishArgs = unquotedFlatten(sflags.MustGetString(cmd, "rust-cargo-publish-args"))
			m.Rust.Crates = sflags.MustGetStringArray(cmd, "rust-crates")
			m.Rust.CratesPublishMode = sflags.MustGetString(cmd, "rust-cargo-publish-mode")
		}

	case LanguageJavaScript:
		// Nothing special for JavaScript, it's a library-only language for now

	default:
		cli.Quit("unhandled language %q", global.Language)
	}
}

func findFile(root string, matcher func(in string) bool) *string {
	entries, err := os.ReadDir(root)
	if err != nil {
		zlog.Warn("unable to walk config root directory", zap.String("root", root), zap.Error(err))
		return nil
	}

	for _, entry := range entries {
		if matcher(entry.Name()) {
			name := entry.Name()
			return &name
		}
	}

	return nil
}

func orMatcher(matchers ...func(string) bool) func(string) bool {
	return func(in string) bool {
		return slices.ContainsFunc(matchers, func(matcher func(string) bool) bool {
			return matcher(in)
		})
	}
}

func caseInsensitiveMatcher(in string) func(string) bool {
	return func(name string) bool {
		return strings.EqualFold(name, in)
	}
}

type RustReleaseModel struct {
	CargoPublishArgs []string
	Crates           []string

	// CratesPublishMode is the raw 'rust-cargo-publish-mode' config value, one of
	// [RustCratesPublishModeInferred] or [RustCratesPublishModeSequential].
	CratesPublishMode string

	// SinglePublishInvocation is resolved out of [RustReleaseModel.CratesPublishMode] by
	// [resolveRustCratesSinglePublishInvocation]. When true, every crate is published through
	// a single 'cargo publish' invocation and Cargo orders them by dependency itself.
	SinglePublishInvocation bool
}

type SubstreamsReleaseModel struct {
	RegistryURL string
	TeamSlug    string
}

type GitHubReleaseModel struct {
	AllowDirty           bool
	EnvFilePath          string
	GoreleaserConfigPath string
	GoreleaserImageID    string
	ReleaseNotesPath     string
}

type BrewReleaseModel struct {
	Disabled bool
	// Deferred leaves the formula to 'release prepare', which updates it once the draft exists.
	Deferred bool
	// Archives are the archives the native builder packaged and attached to the draft, the
	// deferred formula is rendered from them instead of downloading them back from the release.
	Archives     []nativeArchive
	PullRequest  bool
	TapRepoOwner string
	TapRepoName  string

	// HasTapToken is true when the HOMEBREW_TAP_TOKEN environment variable is set, the tap is
	// then updated with that token instead of the one used for the release.
	HasTapToken bool
}

// zigPathValue is the 'zig-path' flag as given, else the 'release.zig-path' config value, whose
// relative path is resolved against the directory of the '.sfreleaser' file. A bare name, looked
// up on PATH, and a path starting with '~' are kept as is.
func zigPathValue(cmd *cobra.Command, global *GlobalModel) string {
	if flag := cmd.Flags().Lookup("zig-path"); flag != nil && flag.Changed {
		return flag.Value.String()
	}

	value := viper.GetString("release.zig-path")
	if value == "" || filepath.IsAbs(value) || strings.HasPrefix(value, "~") || !strings.ContainsRune(value, filepath.Separator) {
		return value
	}

	return global.ResolveFile(value)
}
