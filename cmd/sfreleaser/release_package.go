package main

import (
	"fmt"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"github.com/spf13/cobra"
	"github.com/spf13/pflag"
	"github.com/streamingfast/cli"
	. "github.com/streamingfast/cli"
	"github.com/streamingfast/cli/sflags"
)

var ReleasePackageCmd = Command(releasePackage,
	"package [<version>]",
	"Build the release artifacts (binaries, archives, Debian packages, checksums) locally, without releasing anything",
	Flags(func(flags *pflag.FlagSet) {
		artifactFlags(flags)
		flags.StringArrayP("platform", "P", nil, "Package only those platforms (repeat --platform <value> for multiple platforms), defined as 'os/arch' (e.g. 'linux/amd64', dash separator also accepted), the platforms of the project when unset ('release.platforms' config value, all of them by default), they must be within them")
		flags.String("output-dir", "", "Copy the final artifacts to this directory, relative to the working directory when not absolute, and print an 'ARTIFACT <path>' line for each of them")
	}),
	Description(`
		Builds the artifacts 'sfreleaser release' would attach to a GitHub release, with the native
		builder, and stops there: no changelog, no GitHub, no tag, no Git state check, no Homebrew.
		It is meant for projects that are never released, only packaged (a Debian package
		installed by a provisioning tool for example).

		Takes the flags and config of 'sfreleaser release' that build artifacts, so 'deb: true'
		(under the 'release' config section) also produces the '.deb' packages.

		The <version> is optional, 'v1.2.3' for example. Without it, the version is
		'0.0.0~<commit UTC time>.<short commit hash>' ('.dirty' is appended when the working tree
		is dirty), a valid Debian version which sorts before any released one and, between two
		commits, in commit order.

		Artifacts are written to the build directory, --output-dir copies them elsewhere:

			<output dir>/<binary>_<version>_<arch>.deb
			<output dir>/<project>_<os>_<arch>.tar.gz
			<output dir>/checksums.txt
			<output dir>/<os>-<arch>/<binary>

		The '.deb' of an earlier version in the output directory is removed.
	`),
	ExamplePrefixed("sfreleaser release package", `
		# Everything, for every platform, version derived from Git
		# Only the Debian package for Linux amd64, to a known location
		--platform linux/amd64 --output-dir dist v0.1.0
	`),
	releaseExecute(releasePackage),
	OnCommandError(onReleaseError),
)

func releasePackage(cmd *cobra.Command, args []string) error {
	global := mustGetGlobal(cmd)
	release := &ReleaseModel{Local: true}
	if len(args) > 0 {
		release.Version = args[0]
		cli.NoError(validVersion(release.Version), "invalid version")
	}

	release.populateArtifacts(cmd, global)
	preBuildHooks := sflags.MustGetStringArray(cmd, "pre-build-hooks")

	global.ensureValidForRelease()
	cli.Ensure(global.Language == LanguageGolang && global.Variant == VariantApplication, "'sfreleaser release package' only packages Go applications, use 'kind: application' with the 'golang' language")
	cli.Ensure(release.Builder == BuilderNative, "'sfreleaser release package' requires the native builder, not %q", release.Builder.String())

	cli.NoError(os.Chdir(global.WorkingDirectory), "Unable to change directory to %q", global.WorkingDirectory)
	ensureCommandExist("go", "The Go toolchain (https://go.dev/dl/) is required by the native builder.")

	platforms := sflags.MustGetStringArray(cmd, "platform")
	// No platform means the project's, which are all of them unless 'release.platforms' is set.
	targets, err := resolveNativeTargets(configuredPlatforms(), len(platforms) == 0, platforms, runtime.GOOS, runtime.GOARCH)
	if err != nil {
		return err
	}

	if release.Deb && !hasLinuxTarget(targets) {
		return fmt.Errorf("the %q config value builds a package per Linux binary but no Linux platform is selected, add '--platform linux/amd64' for example", "deb")
	}

	// The output directory is written by every run, it must not make the next version dirty.
	outputDir := sflags.MustGetString(cmd, "output-dir")
	if outputDir != "" {
		var err error
		outputDir, err = filepath.Abs(outputDir)
		cli.NoError(err, "Unable to resolve the output directory")
	}

	if release.Version == "" {
		release.Version = debDevVersion(gitCommitInfo(outputDir))
		fmt.Printf("No version given, using %q\n", release.Version)
	}

	release.ensureValidForRelease(global)

	fmt.Printf("Packaging %q ...\n", release.Version)

	buildDirectory := global.BuildDirectory
	prepareBuildDirectory(global)

	if len(preBuildHooks) > 0 {
		fmt.Println()
		fmt.Printf("Executing %d pre-build hook(s)\n", len(preBuildHooks))
		executeHooks(preBuildHooks, buildDirectory, global, release)
	}

	artifacts := buildNativeReleaseArtifacts(global, release, targets, filepath.Join(buildDirectory, "dist"))

	fmt.Println()
	if outputDir != "" {
		copied, err := copyArtifacts(outputDir, global, artifacts)
		cli.NoError(err, "Unable to copy the artifacts to %q", outputDir)

		for _, file := range copied {
			fmt.Printf("ARTIFACT %s\n", file)
		}
	} else {
		for _, file := range artifacts.files(global) {
			fmt.Printf("ARTIFACT %s\n", file.Path)
		}
	}

	return nil
}

func hasLinuxTarget(targets []nativeTarget) bool {
	for _, target := range targets {
		if target.GOOS == "linux" {
			return true
		}
	}

	return false
}

// artifactFile is a file produced by the native builder and where it lands in an output
// directory, relative to it.
type artifactFile struct {
	Path     string
	Relative string
	Mode     os.FileMode
}

// files lists every file of the artifacts: packages, archives, checksums and binaries.
func (a nativeReleaseArtifacts) files(global *GlobalModel) (files []artifactFile) {
	for _, pkg := range a.Packages {
		files = append(files, artifactFile{Path: pkg.Path, Relative: pkg.Name})
	}

	for _, archive := range a.Archives {
		files = append(files, artifactFile{Path: archive.Path, Relative: archive.Name})
	}

	if a.Checksums != "" {
		files = append(files, artifactFile{Path: a.Checksums, Relative: filepath.Base(a.Checksums)})
	}

	for _, target := range nativeTargets {
		if binary, found := a.Binaries[target.ID]; found {
			files = append(files, artifactFile{Path: binary, Relative: filepath.Join(target.ID, global.Binary), Mode: 0o755})
		}
	}

	return files
}

// copyArtifacts copies the artifacts to outputDir, after removing the Debian packages of the
// same name and architecture it holds, and returns the paths written.
func copyArtifacts(outputDir string, global *GlobalModel, artifacts nativeReleaseArtifacts) ([]string, error) {
	if err := os.MkdirAll(outputDir, 0o755); err != nil {
		return nil, err
	}

	for _, pkg := range artifacts.Packages {
		stale, err := filepath.Glob(filepath.Join(outputDir, fmt.Sprintf("%s_*_%s.deb", global.Binary, debArch(pkg.Target))))
		if err != nil {
			return nil, err
		}

		for _, file := range stale {
			if err := os.Remove(file); err != nil {
				return nil, err
			}
		}
	}

	var copied []string
	for _, file := range artifacts.files(global) {
		destination := filepath.Join(outputDir, file.Relative)
		if err := copyFile(file.Path, destination, file.Mode); err != nil {
			return nil, err
		}

		copied = append(copied, destination)
	}

	return copied, nil
}

// copyFile copies source to destination with the given permissions, the source's when zero.
func copyFile(source, destination string, mode os.FileMode) error {
	in, err := os.Open(source)
	if err != nil {
		return err
	}
	defer in.Close()

	if mode == 0 {
		info, err := in.Stat()
		if err != nil {
			return err
		}
		mode = info.Mode().Perm()
	}

	if err := os.MkdirAll(filepath.Dir(destination), 0o755); err != nil {
		return err
	}

	out, err := os.OpenFile(destination, os.O_WRONLY|os.O_CREATE|os.O_TRUNC, mode)
	if err != nil {
		return err
	}

	if _, err := io.Copy(out, in); err != nil {
		out.Close()
		return err
	}

	return out.Close()
}

// gitCommit is what identifies the commit a development version is derived from.
type gitCommit struct {
	Time     time.Time
	ShortSHA string
	Dirty    bool
}

// gitCommitInfo reads HEAD, falling back to the current time and no hash outside of a Git
// repository. Changes under ignoredDir, when it is in the working directory, do not make it
// dirty.
func gitCommitInfo(ignoredDir string) gitCommit {
	commit := gitCommit{Time: time.Now().UTC(), ShortSHA: "nogit"}
	if _, _, err := maybeResultOf("git rev-parse --git-dir"); err != nil {
		return commit
	}

	if sha, _, err := maybeResultOf("git rev-parse --short=8 HEAD"); err == nil && strings.TrimSpace(sha) != "" {
		commit.ShortSHA = strings.TrimSpace(sha)
		commit.Time = nativeArchiveModTime()
	}

	status := []string{"git status --porcelain"}
	if workingDirectory, err := os.Getwd(); err == nil && ignoredDir != "" {
		if relative, err := filepath.Rel(workingDirectory, ignoredDir); err == nil && relative != "." && relative != ".." && !strings.HasPrefix(relative, ".."+string(filepath.Separator)) {
			status = append(status, "--", ".", "':(exclude)"+filepath.ToSlash(relative)+"'")
		}
	}

	output, _, err := maybeResultOf(status...)
	commit.Dirty = err == nil && strings.TrimSpace(output) != ""
	return commit
}

// debDevVersion is the version of a package built without one: '0.0.0~<UTC time>.<short hash>',
// followed by '.dirty' for a dirty working tree. A Debian version, it sorts before any released
// version and in commit order between two commits, as the hash alone would not.
func debDevVersion(commit gitCommit) string {
	version := fmt.Sprintf("0.0.0~%s.%s", commit.Time.UTC().Format("20060102150405"), commit.ShortSHA)
	if commit.Dirty {
		version += ".dirty"
	}

	return version
}
